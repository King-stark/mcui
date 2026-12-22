package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

func TestClientTrafficWindows(t *testing.T) {
	gdb, _ := openTestDB(t)
	if !gdb.Migrator().HasIndex(&model.TrafficStat{}, "idx_traffic_entity_time") {
		t.Fatal("missing per-entity traffic index")
	}
	stats := NewStatsService(gdb)
	now := time.Date(2026, 12, 22, 21, 35, 0, 0, time.FixedZone("UTC+8", 8*3600))
	for _, tc := range []struct {
		key       string
		buckets   int
		stepHours int
		start     string
	}{
		{"24h", 24, 1, "2026-12-21 14:00"},
		{"7d", 28, 6, "2026-12-15 18:00"},
		{"30d", 30, 24, "2026-11-23 00:00"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			client := model.Client{Email: tc.key, SubID: tc.key, TotalBytes: 1024, Up: 6, Down: 12}
			if err := gdb.Create(&client).Error; err != nil {
				t.Fatal(err)
			}
			start, err := time.Parse("2006-01-02 15:04", tc.start)
			if err != nil {
				t.Fatal(err)
			}
			record := func(at time.Time, value int64) {
				t.Helper()
				// Neither a node with the same ID nor another client's usage should contribute.
				deltas := map[uint][2]int64{client.ID: {value, value * 2}, client.ID + 100: {500, 500}}
				if err := RecordTraffic(gdb, at.UnixMilli(), client.ID, 100, 100, deltas); err != nil {
					t.Fatal(err)
				}
			}
			record(start.Add(-time.Minute), 999)
			record(start, 1)
			record(start.Add(time.Duration(tc.stepHours)*time.Hour-time.Minute), 2)
			record(now, 3)
			record(now.Add(time.Hour), 999)
			data, err := stats.GetClientTraffic(client.ID, tc.key, now)
			if err != nil {
				t.Fatal(err)
			}
			if data.Range != tc.key || data.StepMs != int64(tc.stepHours)*hourMillis || data.AsOf != now.UnixMilli() || len(data.Series) != tc.buckets {
				t.Fatalf("incorrect time window: %+v", data)
			}
			for i, point := range data.Series {
				want := int64(0)
				if i == 0 || i == tc.buckets-1 {
					want = 3
				}
				if point.Timestamp != start.UnixMilli()+int64(i)*data.StepMs || point.Up != want || point.Down != 2*want {
					t.Fatalf("bucket %d: %+v", i, point)
				}
			}
			if data.TotalUp != 6 || data.TotalDown != 12 || data.UsedBytes != 18 || data.QuotaBytes != 1024 {
				t.Fatalf("wrong totals: %+v", data)
			}
		})
	}
}

func TestClientTrafficSurvivesReset(t *testing.T) {
	gdb, _ := openTestDB(t)
	stats := NewStatsService(gdb)
	clients := NewClientService(gdb, nil)
	cl := model.Client{Email: "reset", SubID: "reset", Up: 123, Enable: true}
	if err := gdb.Create(&cl).Error; err != nil {
		t.Fatal(err)
	}
	if err := RecordTraffic(gdb, time.Now().UnixMilli(), 0, 0, 0, map[uint][2]int64{cl.ID: {123, 0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := clients.ResetClientTraffic(context.Background(), cl.ID); err != nil {
		t.Fatal(err)
	}
	data, err := stats.GetClientTraffic(cl.ID, "", time.Now())
	if err != nil || data.UsedBytes != 0 || data.LastTrafficResetAt <= 0 || data.TotalUp != 123 || data.Range != "24h" {
		t.Fatalf("reset changed history: %+v, %v", data, err)
	}
	if _, err := clients.DeleteClient(context.Background(), cl.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := stats.GetClientTraffic(cl.ID, "24h", time.Now()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted client history should not be returned: %v", err)
	}
}
