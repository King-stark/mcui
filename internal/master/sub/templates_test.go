package sub_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

func TestSubscriptionTemplateRendering(t *testing.T) {
	bundle := &sub.SubscriptionBundle{
		LinkItems:    []sub.ShareLinkItem{{Protocol: proto.ProtocolVLESS, ClashConfig: "- name: node1\n  type: vless"}},
		SingboxItems: []map[string]any{{"tag": "node1", "type": "vless"}},
	}
	render := func(format string, skip map[string]bool) string {
		t.Helper()
		if format == "clash" {
			return sub.BuildClashYAML(bundle, skip)
		}
		b, err := sub.BuildSingboxConfig(bundle, skip)
		if err != nil || !json.Valid(b) {
			t.Fatalf("invalid sing-box JSON: %s (%v)", b, err)
		}
		return string(b)
	}
	for _, format := range []string{"clash", "singbox"} {
		bundle.Template = nil
		original := render(format, nil)
		defaults := sub.DefaultSubscriptionTemplate(format)
		bundle.Template = &defaults
		if render(format, nil) != original {
			t.Fatalf("%s defaults changed output", format)
		}
		custom := model.SubscriptionTemplate{Name: "Home", Format: format, GroupName: "我的代理 A", MixedPort: 8888,
			TestURL: "https://check.example.org/ping", IntervalSeconds: 91}
		bundle.Template = &custom
		want := []string{"mixed-port: 7890", "name: Proxy", "interval: 300", "MATCH,Proxy"}
		changed := []string{"mixed-port: 8888", "name: '我的代理 A'", "interval: 91", "MATCH,我的代理 A"}
		other := "singbox"
		if format == "singbox" {
			other = "clash"
			want = []string{`"listen_port": 2080`, `"tag": "proxy"`, `"interval": "3m"`, `"final": "proxy"`}
			changed = []string{`"listen_port": 8888`, `"tag": "我的代理 A"`, `"interval": "91s"`, `"final": "我的代理 A"`}
		}
		for _, v := range append(want, "https://www.gstatic.com/generate_204") {
			if !strings.Contains(original, v) {
				t.Fatalf("%s default missing %q:\n%s", format, v, original)
			}
		}
		got := render(format, nil)
		preview, err := sub.PreviewTemplate(custom)
		if err != nil || !strings.Contains(preview, "vless.example.com") || !strings.Contains(preview, "trojan.example.com") {
			t.Fatalf("%s sample preview: %s (%v)", format, preview, err)
		}
		for _, v := range append(changed, custom.TestURL) {
			if !strings.Contains(got, v) || !strings.Contains(preview, v) {
				t.Fatalf("%s output or preview missing %q:\n%s\n%s", format, v, got, preview)
			}
		}
		empty := render(format, map[string]bool{"vless": true})
		if strings.Contains(empty, "node1") || strings.Contains(empty, custom.TestURL) || !strings.Contains(empty, custom.GroupName) {
			t.Fatalf("incorrect empty %s profile: %s", format, empty)
		}
		custom.GroupName = "node1"
		if !strings.Contains(render(format, nil), "node1-2") || custom.GroupName != "node1" {
			t.Fatalf("%s did not avoid selector collision without mutating the template", format)
		}
		custom.Format = other
		if render(format, nil) != original {
			t.Fatalf("mismatched template changed %s output", format)
		}
		custom.Format, custom.GroupName = format, "proxy\nrules: []"
		if render(format, nil) != original {
			t.Fatalf("unsafe stored template changed %s output", format)
		}
	}
}

func TestSubscriptionTemplateRejectsUnsafeSettings(t *testing.T) {
	for _, invalid := range []string{
		`{"format":"raw"}`, `{"mixedPort":0}`, `{"mixedPort":65536}`, `{"intervalSeconds":29}`, `{"intervalSeconds":1801}`,
		`{"groupName":""}`, `{"groupName":"DIRECT"}`, `{"groupName":"Auto"}`, `{"groupName":"foo,REJECT"}`,
		`{"groupName":"foo\nbar"}`, `{"groupName":"{{.Name}}"}`, `{"testUrl":"javascript:alert(1)"}`,
		`{"testUrl":"http://check.example.org"}`, `{"testUrl":"https://127.0.0.1"}`, `{"testUrl":"https://foo.local"}`,
		`{"testUrl":"https://user:pass@check.example.org"}`, `{"testUrl":"https://check.example.org/#foo"}`,
		`{"testUrl":"https://check.example.org/\nallow-lan: true"}`,
	} {
		draft := sub.DefaultSubscriptionTemplate("clash")
		if err := json.Unmarshal([]byte(invalid), &draft); err != nil {
			t.Fatal(err)
		}
		if content, err := sub.PreviewTemplate(draft); err == nil || content != "" {
			t.Errorf("accepted invalid template: %s", invalid)
		}
	}
}

func TestSubscriptionTemplateLifecycle(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "templates.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	svc := sub.NewService(gdb)
	ctx := t.Context()
	draft := sub.DefaultSubscriptionTemplate("clash")
	if err := svc.SaveTemplate(ctx, &draft); err == nil {
		t.Fatal("saved unnamed template")
	}
	draft.Name = "Family"
	if err := svc.SaveTemplate(ctx, &draft); err != nil || draft.ID == 0 {
		t.Fatalf("create %v: %v", draft, err)
	}
	profile := model.SubscriptionProfile{Name: "Home", ClientID: 1, TemplateID: draft.ID, GroupIDs: []uint{1}}
	if err := gdb.Create(&profile).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteTemplate(ctx, draft.ID); !errors.Is(err, sub.ErrTemplateInUse) {
		t.Fatalf("delete referenced template: %v", err)
	}
	draft.Format = "singbox"
	if err := svc.SaveTemplate(ctx, &draft); !errors.Is(err, sub.ErrTemplateInUse) {
		t.Fatalf("change referenced format: %v", err)
	}
	draft.Format, draft.MixedPort = "clash", 7897
	if err := svc.SaveTemplate(ctx, &draft); err != nil {
		t.Fatal(err)
	}
	if rows, err := svc.ListTemplates(ctx); err != nil || len(rows) != 1 || rows[0] != draft {
		t.Fatalf("list after update: %v, %v", rows, err)
	}
	if err := gdb.Delete(&profile).Error; err != nil {
		t.Fatal(err)
	}
	draft.Format = "singbox"
	if err := svc.SaveTemplate(ctx, &draft); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteTemplate(ctx, draft.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveTemplate(ctx, &draft); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("update recreated a deleted template: %v", err)
	}
}
