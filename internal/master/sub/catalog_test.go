package sub_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"gorm.io/gorm"
)

func catalogFixture(t *testing.T) (*gorm.DB, *sub.Service) {
	t.Helper()
	gdb, err := db.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, row := range []any{
		&model.Inbound{ID: 1, Tag: "one", Port: 443},
		&model.Inbound{ID: 2, Tag: "two", Port: 8443},
		&model.Client{ID: 1, Email: "one", SubID: "old"},
		&model.Client{ID: 2, Email: "two", SubID: "other"},
		&model.SubscriptionTemplate{ID: 1, Name: "Example", Format: "clash"},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return gdb, sub.NewService(gdb)
}

func TestSubscriptionCatalogValidation(t *testing.T) {
	_, svc := catalogFixture(t)
	ctx := t.Context()
	for _, g := range []model.SubscriptionGroup{
		{Name: "  ", InboundIDs: []uint{1}},
		{Name: strings.Repeat("x", 65), InboundIDs: []uint{1}},
		{Name: "bad\nname", InboundIDs: []uint{1}},
		{Name: "region", InboundIDs: []uint{1}, Region: "USA"},
		{Name: "lowercase", InboundIDs: []uint{1}, Region: "us"},
		{Name: "empty"},
		{Name: "zero", InboundIDs: []uint{0}},
		{Name: "missing", InboundIDs: []uint{1, 99}},
		{Name: "duplicate", InboundIDs: []uint{1, 1}},
	} {
		if err := svc.SaveGroup(ctx, &g); err == nil {
			t.Errorf("accepted invalid group %q", g.Name)
		}
	}
	g := model.SubscriptionGroup{Name: " US ", InboundIDs: []uint{2, 1}, Region: "US"}
	if err := svc.SaveGroup(ctx, &g); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveGroup(ctx, &model.SubscriptionGroup{Name: "US", InboundIDs: []uint{2}}); err == nil {
		t.Fatal("accepted duplicate group name")
	}
	groups, err := svc.ListGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].Name != "US" || !slices.Equal(groups[0].InboundIDs, g.InboundIDs) {
		t.Fatalf("unexpected groups: %v, %v", groups, err)
	}
	g.Region, g.InboundIDs = "", []uint{1}
	if err := svc.SaveGroup(ctx, &g); err != nil {
		t.Fatal(err)
	}
	groups, err = svc.ListGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].Region != "" || !slices.Equal(groups[0].InboundIDs, g.InboundIDs) {
		t.Fatalf("group update lost: %v, %v", groups, err)
	}
	valid := model.SubscriptionProfile{Name: "draft", ClientID: 1, GroupIDs: []uint{g.ID}}
	if err := svc.ValidateProfile(&valid); err != nil {
		t.Fatal(err)
	}
	for name, alter := range map[string]func(*model.SubscriptionProfile){
		"blank name":        func(p *model.SubscriptionProfile) { p.Name = " " },
		"name too long":     func(p *model.SubscriptionProfile) { p.Name = strings.Repeat("x", 65) },
		"zero client":       func(p *model.SubscriptionProfile) { p.ClientID = 0 },
		"missing client":    func(p *model.SubscriptionProfile) { p.ClientID = 999 },
		"empty groups":      func(p *model.SubscriptionProfile) { p.GroupIDs = nil },
		"duplicate groups":  func(p *model.SubscriptionProfile) { p.GroupIDs = []uint{g.ID, g.ID} },
		"missing group":     func(p *model.SubscriptionProfile) { p.GroupIDs = []uint{g.ID, 999} },
		"missing template":  func(p *model.SubscriptionProfile) { p.TemplateID = 999 },
		"missing inbound":   func(p *model.SubscriptionProfile) { p.InboundIDs = []uint{999} },
		"duplicate inbound": func(p *model.SubscriptionProfile) { p.InboundIDs = []uint{1, 1} },
		"missing remote":    func(p *model.SubscriptionProfile) { p.RemoteIDs = []uint{999} },
		"invalid options":   func(p *model.SubscriptionProfile) { p.Options.Sort = "invalid" },
	} {
		draft := valid
		alter(&draft)
		if svc.ValidateProfile(&draft) == nil || svc.SaveProfile(ctx, &draft) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestSubscriptionProfileLifecycle(t *testing.T) {
	gdb, svc := catalogFixture(t)
	ctx := t.Context()
	a := model.SubscriptionGroup{Name: "first", InboundIDs: []uint{1}}
	b := model.SubscriptionGroup{Name: "second", InboundIDs: []uint{2}}
	for _, g := range []*model.SubscriptionGroup{&a, &b} {
		if err := svc.SaveGroup(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	p := model.SubscriptionProfile{
		Name: "mobile", ClientID: 1, GroupIDs: []uint{b.ID, a.ID}, Enabled: true,
		Options: model.SubscriptionOptions{Prefix: "example"}, TemplateID: 1,
		Secret: "untrusted", ShareID: "untrusted",
	}
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Secret) != 48 || p.ShareID == "" || p.ShareID != sub.ProfileShareID(p, "old") {
		t.Fatal("expected server-generated secret and share ID")
	}
	raw, err := json.Marshal(p)
	if err != nil || strings.Contains(string(raw), p.Secret) || !strings.Contains(string(raw), `"shareId":"`+p.ShareID+`"`) {
		t.Fatal("profile JSON must include the share ID but not the secret")
	}
	duplicate := p
	duplicate.ID = 0
	if err := svc.SaveProfile(ctx, &duplicate); err == nil {
		t.Fatal("duplicate name for this client was accepted")
	}
	profiles, err := svc.ListProfiles(ctx)
	if err != nil || len(profiles) != 1 || profiles[0].ShareID != p.ShareID || !slices.Equal(profiles[0].GroupIDs, p.GroupIDs) || profiles[0].Options.Prefix != "example" {
		t.Fatalf("unexpected profile list or order: %v", err)
	}
	edit := p
	edit.ClientID = 2
	if err := svc.SaveProfile(ctx, &edit); err == nil {
		t.Fatal("changed profile owner")
	}
	edit = p
	edit.Secret, edit.ShareID = "untrusted", "untrusted"
	edit.Enabled, edit.TemplateID, edit.Options = false, 0, model.SubscriptionOptions{}
	edit.GroupIDs = []uint{a.ID}
	if err := svc.SaveProfile(ctx, &edit); err != nil {
		t.Fatal(err)
	}
	if edit.Secret != p.Secret || edit.ShareID != p.ShareID {
		t.Fatal("edit changed profile credentials")
	}
	if err := svc.DeleteGroup(ctx, a.ID); !errors.Is(err, sub.ErrGroupInUse) {
		t.Fatalf("disabled profile should still protect group: %v", err)
	}
	if err := svc.DeleteGroup(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := gdb.Model(&model.Client{}).Where("id = ?", p.ClientID).Update("sub_id", "rotated").Error; err != nil {
		t.Fatal(err)
	}
	profiles, err = svc.ListProfiles(ctx)
	if err != nil || len(profiles) != 1 || profiles[0].ShareID == p.ShareID || profiles[0].ShareID != sub.ProfileShareID(p, "rotated") {
		t.Fatalf("share ID did not rotate: %v", err)
	}
	if profiles[0].Enabled || profiles[0].TemplateID != 0 || profiles[0].Options.Prefix != "" || !slices.Equal(profiles[0].GroupIDs, edit.GroupIDs) {
		t.Fatal("zero-value profile changes were not persisted")
	}
	if err := gdb.Delete(&model.Client{}, p.ClientID).Error; err != nil {
		t.Fatal(err)
	}
	if profiles, err := svc.ListProfiles(ctx); err != nil || len(profiles) != 0 {
		t.Fatalf("orphaned profile visible: %v", err)
	}
	if err := svc.DeleteProfile(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteGroup(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{svc.SaveGroup(ctx, &a), svc.DeleteGroup(ctx, a.ID), svc.DeleteProfile(ctx, p.ID)} {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("expected not found for deleted resource, got %v", err)
		}
	}
}

func TestProfileShareID(t *testing.T) {
	p := model.SubscriptionProfile{ID: 42, Secret: "key"}
	const want = "42-f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8"
	if sub.ProfileShareID(p, "The quick brown fox jumps over the lazy dog") != want {
		t.Fatal("expected id followed by lowercase hex HMAC-SHA256")
	}
	if sub.ProfileShareID(p, "") != "" || sub.ProfileShareID(model.SubscriptionProfile{ID: 42}, "sub") != "" {
		t.Fatal("generated share ID without a client SubID or profile secret")
	}
}
