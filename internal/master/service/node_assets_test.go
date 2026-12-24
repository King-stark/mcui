package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestMonthlyHostUsage(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	prev := model.Node{UsageMonth: "2027-01", UsageBaseline: true, NetUpTotal: 100, NetDownTotal: 300, MonthUp: 8, MonthDown: 9, Uptime: 200}
	for _, tc := range []struct {
		name             string
		now              time.Time
		up, down, uptime uint64
		wantUp, wantDown int64
		baseline         bool
	}{
		{"same", now, 115, 312, 300, 23, 21, true},
		{"month", now.AddDate(0, 1, 0), 115, 312, 300, 0, 0, true},
		{"rollback", now, 95, 312, 300, 8, 21, true},
		{"reboot", now, 115, 312, 5, 8, 9, true},
		{"no sample", now, 0, 0, 300, 8, 9, false},
	} {
		updates := map[string]any{}
		updateMonthlyUsage(updates, prev, proto.SystemMetrics{NetUpTotal: tc.up, NetDownTotal: tc.down, Uptime: tc.uptime}, tc.now)
		if updates["month_up"] != tc.wantUp || updates["month_down"] != tc.wantDown || updates["usage_baseline"] != tc.baseline {
			t.Errorf("%s: %+v", tc.name, updates)
		}
	}
}

func TestNodeAssetsReportAndRestore(t *testing.T) {
	db, dir := openTestDB(t)
	n := model.Node{Name: "sample"}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewNodeService(db, nil, nil)
	for _, bad := range []NodeAsset{{CostCents: -1}, {RemindDays: 91}, {RenewalDate: "2026-02-30"}, {Cycle: "random"}, {Direction: "bad"}, {MonthlyBytes: -1}, {Currency: "dollar"}, {Tags: []string{"  "}}} {
		if svc.SaveNodeAsset(n.ID, bad) == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	config := NodeAsset{Region: " Asia ", Provider: "example provider", Currency: "cny", CostCents: 1234, Tags: []string{" blue ", "BLUE"}, Cycle: "monthly", MonthlyBytes: 100, Direction: "upload"}
	if err := svc.SaveNodeAsset(n.ID, config); err != nil {
		t.Fatal(err)
	}
	for _, up := range []uint64{1000, 1080} {
		if _, err := svc.HandleAgentReport(n.ID, proto.AgentReport{System: proto.SystemMetrics{NetUpTotal: up, NetDownTotal: 2 * up}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func() {
		t.Helper()
		assets, err := svc.NodeAssets(time.Now())
		if err != nil || len(assets) != 1 {
			t.Fatal(err, assets)
		}
		a := assets[0]
		if a.Used != 80 || a.Download != 160 || a.CostCents != 1234 || a.Currency != "CNY" || a.Region != "Asia" || len(a.Tags) != 1 {
			t.Fatalf("unexpected asset %+v", a)
		}
		node, err := svc.GetNode(n.ID)
		if err != nil {
			t.Fatal(err)
		}
		buf, _ := json.Marshal(node)
		if strings.Contains(string(buf), "example provider") {
			t.Fatal("asset exposed to monitor")
		}
		next, _ := assetView(*node, time.Now().UTC().AddDate(0, 1, 0))
		if next.Used != 0 {
			t.Fatal("offline node did not reset")
		}
	}
	check()
	b := NewBackupService(db, dir)
	data, _, err := b.ExportSnapshot(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteNode(n.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = b.RestoreSnapshot(context.Background(), data, ""); err != nil {
		t.Fatal(err)
	}
	check()
}

type assetRoundTrip func(*http.Request) (*http.Response, error)

func (f assetRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAssetAlertsAndThresholds(t *testing.T) {
	db, _ := openTestDB(t)
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	n := model.Node{Name: "example", UsageMonth: "2026-12", MonthUp: 75, MonthDown: 5}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewNodeService(db, nil, nil).SaveNodeAsset(n.ID, NodeAsset{RenewalDate: "2026-12-31", RemindDays: 7, MonthlyBytes: 100}); err != nil {
		t.Fatal(err)
	}
	stats := NewStatsService(db)
	tasks, err := stats.OverviewTasks(now, func(uint) bool { return true }, 0)
	if err != nil || len(tasks) != 2 || tasks[0].Kind != "nodeQuota" || tasks[1].Kind != "nodeRenewal" || tasks[0].Urgent || tasks[1].Urgent {
		t.Fatal(tasks, err)
	}
	ns := NewNotifyService(db)
	cfg := NotificationSettings{WebhookEnabled: true, WebhookURL: "https://example.org/events"}
	if _, err := ns.UpdateSettings(cfg); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	ns.httpClient.Transport = assetRoundTrip(func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Event string `json:"event"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		seen[payload.Event]++
		code := 200
		if payload.Event == "node_quota" && seen[payload.Event] == 1 {
			code = 503
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	sweep := func(at time.Time) {
		t.Helper()
		if err := ns.checkAssetAlerts(context.Background(), at); err != nil {
			t.Fatal(err)
		}
	}
	sweep(now)
	if len(seen) != 0 {
		t.Fatal("sent without opt-in")
	}
	cfg.OnNodeQuota = true
	cfg.OnNodeRenewal = true
	if _, err := ns.UpdateSettings(cfg); err != nil {
		t.Fatal(err)
	}
	sweep(now)
	sweep(now)
	sweep(now)
	if seen["node_quota"] != 2 || seen["node_renewal"] != 1 {
		t.Fatal("retry or deduplication failed", seen)
	}
	if err := db.Model(&n).Update("month_up", 100).Error; err != nil {
		t.Fatal(err)
	}
	sweep(now.AddDate(0, 0, 7))
	sweep(now.AddDate(0, 0, 7))
	if seen["node_quota"] != 3 || seen["node_renewal"] != 2 {
		t.Fatal("missing escalation", seen)
	}
	// Changing the accounting direction must not reuse the previous direction's marker.
	if err := NewNodeService(db, nil, nil).SaveNodeAsset(n.ID, NodeAsset{MonthlyBytes: 100, Direction: "upload"}); err != nil {
		t.Fatal(err)
	}
	sweep(now.AddDate(0, 0, 7))
	sweep(now.AddDate(0, 0, 7))
	if seen["node_quota"] != 4 {
		t.Fatal("direction change was not accounted for", seen)
	}
}
