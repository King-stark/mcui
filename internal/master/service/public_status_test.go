package service

import (
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestPublicStatusAllowlist(t *testing.T) {
	db, _ := openTestDB(t)
	if err := db.Create(&[]model.Node{{ID: 1, Name: "one", CPUPercent: 30, MemUsed: 1, MemTotal: 2, LastSeenAt: time.Now().UnixMilli()}, {ID: 2, Name: "two"}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Node{}).Where("id=2").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	stats := NewStatsService(db)
	cfg, err := stats.StatusSettings()
	if err != nil || cfg.Enabled {
		t.Fatal("not private by default", err)
	}
	cfg.Nodes = []StatusEntry{{1, "First"}, {2, "Other"}}
	cfg.Enabled = true
	cfg.Memory = true
	check := func(online bool) PublicStatusRow {
		t.Helper()
		rows, err := stats.PublicStatusRows(cfg, func(uint) bool { return online })
		if err != nil || len(rows) != 1 || rows[0].Alias != "First" || rows[0].Online != online {
			t.Fatal(rows, err)
		}
		return rows[0]
	}
	if row := check(true); row.CPU != nil || row.Disk != nil || row.Memory == nil || *row.Memory != 50 {
		t.Fatal("optional fields", row)
	}
	if row := check(false); row.Memory != nil {
		t.Fatal("offline metrics")
	}
	if err := db.Model(&model.Node{}).Where("id=1").Update("last_seen_at", time.Now().Add(-2*time.Minute).UnixMilli()).Error; err != nil {
		t.Fatal(err)
	}
	if row := check(true); row.Memory != nil {
		t.Fatal("stale metrics after reconnect")
	}
	cfg.Nodes[1].Alias = " first "
	if stats.SetStatusSettings(cfg) == nil {
		t.Fatal("duplicate aliases accepted")
	}
}
