package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestOverviewTasks(t *testing.T) {
	db, _ := openTestDB(t)
	stats := NewStatsService(db)
	now := time.Unix(1800000000, 0)
	online := func(id uint) bool { return id == 1 }
	if tasks, err := stats.OverviewTasks(now, online, time.Minute); err != nil || tasks == nil || len(tasks) != 0 {
		t.Fatalf("empty: %v %v", tasks, err)
	}
	then := now.Add(-time.Minute).UnixMilli()
	nodes := []model.Node{{ID: 1, Name: "connected", LastSeenAt: then}, {ID: 2, Name: "disconnected", LastSeenAt: then}, {ID: 3, Name: "in grace", LastSeenAt: then + 1}, {ID: 4, Name: "new"}, {ID: 5, Name: "disabled", LastSeenAt: then}}
	cores := []model.NodeCore{{NodeID: 1, CoreType: proto.CoreXray, State: proto.CoreError, ErrorMsg: "sensitive"}, {NodeID: 1, CoreType: proto.CoreSingbox, State: proto.CoreStopped}, {NodeID: 2, CoreType: proto.CoreXray, State: proto.CoreError}}
	week := now.Add(7 * 24 * time.Hour).UnixMilli()
	clients := []model.Client{
		{Email: "near", SubID: "sensitive-1", Enable: true, TotalBytes: 100, Up: 30, Down: 50, ExpiryTime: week},
		{Email: "over", SubID: "sensitive-2", Enable: false, TotalBytes: 100, Down: 100, ExpiryTime: now.UnixMilli()},
		{Email: "ok", SubID: "sensitive-3", Enable: true, TotalBytes: 100, Down: 79, ExpiryTime: week + 1},
		{Email: "paused", SubID: "sensitive-4", Enable: false, TotalBytes: 100, Down: 80, ExpiryTime: week},
		{Email: "unlimited", SubID: "sensitive-5", Enable: true, Up: 100},
	}
	day := now.Add(24 * time.Hour).UnixMilli()
	certs := []model.ManagedCertificate{
		{ID: "a", Domains: `["a.example.org"]`, Status: "active", NotAfter: week},
		{ID: "b", Domains: `["b.example.org"]`, Status: "error", NotAfter: then, LastError: "sensitive"},
		{ID: "c", Domains: `["1.1.1.1"]`, Status: "active", NotAfter: day},
		{ID: "d", Domains: `["1.1.1.2"]`, Status: "active", NotAfter: day + 1},
	}
	for _, data := range []any{&nodes, &cores, &clients, &certs} {
		if err := db.Create(data).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.Node{}).Where("id = ?", 5).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	tasks, err := stats.OverviewTasks(now, online, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i, item := range tasks {
		if i > 0 && item.Urgent && !tasks[i-1].Urgent {
			t.Fatal("urgent tasks not first")
		}
		seen[item.Kind+":"+item.Name] = item.Urgent
	}
	want := map[string]bool{"core:connected · xray": true, "offline:disconnected": true, "quota:near": false, "quota:over": true, "clientExpiry:near": false, "clientExpiry:over": true, "certificateExpiry:a.example.org": false, "certificateError:b.example.org": true, "certificateExpiry:1.1.1.1": false}
	if len(tasks) != len(want) || !reflect.DeepEqual(seen, want) {
		t.Fatalf("got %#v, want %#v", seen, want)
	}
	raw, _ := json.Marshal(tasks)
	if strings.Contains(string(raw), "sensitive") {
		t.Fatal("unexpected secret in projection")
	}
}
