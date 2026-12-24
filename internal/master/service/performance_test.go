package service

import (
	"context"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestPerformanceHistory(t *testing.T) {
	db, dir := openTestDB(t)
	stats := NewStatsService(db)
	now := time.Date(2026, 1, 1, 5, 30, 0, 0, time.UTC)
	node := model.Node{Name: "one", MemUsed: 1, MemTotal: 4, NetDownRate: 200, NetUpRate: 75}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		minutes int
		cpu     int
		online  bool
		delay   int
	}{
		{-65, 0, true, 0}, {-61, 30, true, 0}, {-10, 90, true, 0}, {-5, 10, false, 0}, {0, 99, true, 91},
	} {
		at := now.Add(time.Duration(sample.minutes) * time.Minute)
		values := map[string]any{"cpu_percent": sample.cpu, "last_seen_at": at.Add(-time.Duration(sample.delay) * time.Second).UnixMilli()}
		if sample.cpu == 90 {
			values["mem_total"] = 0
		}
		if err := db.Model(&node).Updates(values).Error; err != nil {
			t.Fatal(err)
		}
		if err := stats.RecordUptimeSample(at, map[uint]bool{node.ID: sample.online}); err != nil {
			t.Fatal(err)
		}
	}
	history, err := stats.Performance(node.ID, "24h", now)
	if err != nil {
		t.Fatal(err)
	}
	prior, last := history.Series[22], history.Series[23]
	if history.RetentionDays != 90 || history.Series[21].CPU != nil || prior.Samples != 2 || *prior.CPU != 15 || *prior.Memory != 25 || last.Memory != nil || last.Disk != nil || *last.Download != 200 || *last.Upload != 75 {
		t.Fatal("invalid aggregation", prior, last)
	}
	week, err := stats.Performance(node.ID, "7d", now)
	if err != nil || len(week.Series) != 28 || *week.Series[27].CPU != 40 || *week.Series[27].Memory != 25 {
		t.Fatal("bad weighted averages", err)
	}
	if stats.SetPerformanceRetention(0) == nil || stats.SetPerformanceRetention(366) == nil {
		t.Fatal("accepted invalid retention")
	}
	if err := stats.SetPerformanceRetention(1); err != nil {
		t.Fatal(err)
	}
	backup := NewBackupService(db, dir)
	data, _, err := backup.ExportSnapshot(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := stats.PrunePerformance(now.Add(23 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	count := func(want int64) {
		t.Helper()
		var n int64
		if err := db.Model(&model.NodePerformance{}).Count(&n).Error; err != nil || n != want {
			t.Fatalf("got %d rows, want %d: %v", n, want, err)
		}
	}
	count(1)
	if _, err := backup.RestoreSnapshot(context.Background(), data, ""); err != nil {
		t.Fatal(err)
	}
	count(2)
	if err := NewNodeService(db, nil, nil).DeleteNode(node.ID); err != nil {
		t.Fatal(err)
	}
	count(0)
}
