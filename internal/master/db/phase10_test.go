package db

import (
	"path/filepath"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestPhase10UpgradePreservesExistingNode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	old, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := old.DB()
	defer sqlDB.Close()
	if err := old.Exec(`DROP TABLE node_performances`).Error; err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"asset_json", "usage_month", "usage_baseline", "month_up", "month_down", "renewal_notice", "quota_notice"} {
		if err := old.Exec("ALTER TABLE nodes DROP COLUMN " + col).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Exec(`INSERT INTO nodes (name,enabled,net_up_total,net_down_total,last_seen_at) VALUES ('legacy',0,123,456,789)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := upgraded.DB()
	defer conn.Close()
	var n model.Node
	if err := upgraded.First(&n, "name = ?", "legacy").Error; err != nil {
		t.Fatal(err)
	}
	if n.Enabled || n.AssetJSON != "" || n.UsageBaseline || n.MonthUp != 0 || n.MonthDown != 0 || n.NetUpTotal != 123 || n.NetDownTotal != 456 || n.LastSeenAt != 789 {
		t.Fatal("node or prior counters changed on upgrade")
	}
	if !upgraded.Migrator().HasTable(&model.NodePerformance{}) {
		t.Fatal("missing history table")
	}
	if err := upgraded.Model(&n).Updates(map[string]any{"usage_month": "2026-12", "asset_json": "{}", "month_up": 1, "renewal_notice": "sent"}).Error; err != nil {
		t.Fatal(err)
	}
}
