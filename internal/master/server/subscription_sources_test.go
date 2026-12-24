package server_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/sub"
	"go.yaml.in/yaml/v3"
)

func TestProfileDefaultAndAuthorization(t *testing.T) {
	_, db, _, _, _ := setupPhase3TestServer(t)
	cl := seedProfileClient(t, db)
	ctx := t.Context()
	svc := sub.NewService(db)
	save := func(p *model.SubscriptionProfile) {
		t.Helper()
		if err := svc.SaveProfile(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	check := func(key string, want ...uint) {
		t.Helper()
		b, err := svc.BuildDelivery(key, "raw", false)
		if err != nil {
			t.Fatal(err)
		}
		if len(b.LinkItems) != len(want) {
			t.Fatalf("got %d entries, expected %v", len(b.LinkItems), want)
		}
		for i, id := range want {
			if b.LinkItems[i].InboundID != id {
				t.Fatalf("entry %d: got %d want %d", i, b.LinkItems[i].InboundID, id)
			}
		}
	}
	p := model.SubscriptionProfile{Name: "Direct", ClientID: cl.ID, InboundIDs: []uint{3, 2}, Enabled: true, IsDefault: true}
	save(&p)
	check(cl.SubID, 2)
	check("p/"+p.ShareID, 2)
	if err := svc.DeleteProfile(ctx, p.ID); !errors.Is(err, sub.ErrDefaultProfile) {
		t.Fatalf("deleted a default profile: %v", err)
	}
	p.Enabled = false
	save(&p)
	check(cl.SubID)
	if _, err := svc.BuildDelivery("p/"+p.ShareID, "raw", false); err == nil {
		t.Fatal("disabled share resolved")
	}
	follow := model.SubscriptionProfile{Name: "Follow", ClientID: cl.ID, FollowClient: true, Enabled: true, IsDefault: true}
	save(&follow)
	check(cl.SubID, 1, 2)
	profiles, err := svc.ListProfiles(ctx)
	if err != nil || len(profiles) != 2 || profiles[0].IsDefault || !profiles[1].IsDefault {
		t.Fatalf("default replacement: %v", err)
	}
	if err := db.Where("client_id = ? AND inbound_id = ?", cl.ID, 2).Delete(&model.ClientInbound{}).Error; err != nil {
		t.Fatal(err)
	}
	check(cl.SubID, 1)
	p.Enabled = true
	p.IsDefault = false
	save(&p)
	check("p/" + p.ShareID)
	if _, err := service.NewInboundService(db, nil).DeleteInbound(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if err := service.NewNodeService(db, nil, nil).DeleteNode(2); err != nil {
		t.Fatal(err)
	}
	profiles, err = svc.ListProfiles(ctx)
	if err != nil || len(profiles[0].InboundIDs) != 0 {
		t.Fatalf("direct references not detached: %v", err)
	}
	check("p/" + p.ShareID)
	follow.IsDefault = false
	follow.Options.Prefix = "not-default"
	save(&follow)
	b, err := svc.BuildBySubID(cl.SubID)
	if err != nil || len(b.Links) != 1 || strings.Contains(b.Links[0], "not-default") {
		t.Fatalf("legacy feed not restored: %v", err)
	}
}

func TestProfileMixedSourcesAndRemoteOnly(t *testing.T) {
	_, db, _, _, _ := setupPhase3TestServer(t)
	cl := seedProfileClient(t, db)
	svc := sub.NewService(db)
	ctx := t.Context()
	group := model.SubscriptionGroup{Name: "Group", Region: "JP", InboundIDs: []uint{2, 3}}
	if err := svc.SaveGroup(ctx, &group); err != nil {
		t.Fatal(err)
	}
	remote := model.SubscriptionRemote{Name: "Upstream", URL: "https://example.org/private-source", Count: 2, Entries: []model.RemoteEntry{
		{Name: "Tokyo URI", Protocol: "trojan", Link: "trojan://pass@edge.example:443#Tokyo%20URI"},
		{Name: "Tokyo Clash", Protocol: "trojan", Clash: map[string]any{"name": "Tokyo Clash", "type": "trojan", "server": "edge.example", "port": 443, "password": "pass"}},
	}}
	if err := db.Create(&remote).Error; err != nil {
		t.Fatal(err)
	}
	p := model.SubscriptionProfile{ClientID: cl.ID, Name: "Mixed", GroupIDs: []uint{group.ID}, InboundIDs: []uint{1, 2}, RemoteIDs: []uint{remote.ID}, IsDefault: true, Enabled: true,
		Options: model.SubscriptionOptions{RenameRules: []model.RenameRule{{Pattern: "^Tokyo", Replacement: "JP"}, {Pattern: "^JP", Replacement: "East"}}, ClashOverride: "mixed-port: 9001",
			ClashRouting: &model.ClashRouting{Preset: "acl-lite", RegionGroups: true}}}
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	draft, err := svc.BuildDraft(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(draft.Preview.Rows) != 4 || draft.Preview.Rows[0].Name != "East-demo" || draft.Preview.Rows[1].InboundID != 1 || draft.Preview.Rows[2].Clash != "unsupported" || draft.Preview.Rows[3].Raw != "unsupported" {
		t.Fatalf("unexpected preview %+v", draft.Preview)
	}
	for _, key := range []string{cl.SubID, "p/" + p.ShareID} {
		b, err := svc.BuildDelivery(key, "clash", false)
		if err != nil || len(b.Links) != 3 || b.Links[2] != "trojan://pass@edge.example:443#East%20URI" {
			t.Fatalf("unexpected mixed links: %v", err)
		}
		output := sub.BuildClashYAML(b, nil)
		if !strings.Contains(output, "RULE-SET,ACL-ChinaDomain,DIRECT") || !strings.Contains(output, "Region JP") {
			t.Fatal("profile routing missing from delivery")
		}
		var cfg struct {
			Proxies []struct{ Name string }
			Port    int `yaml:"mixed-port"`
		}
		if yaml.Unmarshal([]byte(output), &cfg) != nil || len(cfg.Proxies) != 3 || cfg.Proxies[2].Name != "East Clash" || cfg.Port != 9001 || strings.Contains(output, "private-source") || output != sub.BuildClashYAML(draft, nil) {
			t.Fatal("Clash preview/delivery mismatch")
		}
	}
	p.GroupIDs, p.InboundIDs = nil, nil
	p.Options.Include = "upstream"
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("client_id = ?", cl.ID).Delete(&model.ClientInbound{}).Error; err != nil {
		t.Fatal(err)
	}
	b, err := svc.BuildPreviewBySubID(cl.SubID, false)
	if err != nil || len(b.Preview.Rows) != 2 || len(b.Links) != 1 || b.RawB64 == "" {
		t.Fatalf("remote-only default missing: %v", err)
	}
	if err := db.Model(&cl).Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	b, err = svc.BuildBySubID(cl.SubID)
	if err != nil || len(b.LinkItems) != 0 {
		t.Fatalf("disabled client received remote entries: %v", err)
	}
}
