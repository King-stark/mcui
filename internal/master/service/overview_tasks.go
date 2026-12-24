package service

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

// OverviewTask is a read-only projection, not an alert log. Do not include
// core error text, credentials, subscription IDs or certificate material.
type OverviewTask struct {
	Direction string `json:"direction,omitempty"`
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Urgent    bool   `json:"urgent"`
	Time      int64  `json:"time,omitempty"`
	Used      int64  `json:"used,omitempty"`
	Limit     int64  `json:"limit,omitempty"`
}

// OverviewTasks queries only fields needed for the dashboard. In particular,
// don't load client secrets or the client-inbound graph on each refresh.
func (s *StatsService) OverviewTasks(now time.Time, online func(uint) bool, offlineGrace time.Duration) ([]OverviewTask, error) {
	var nodes []model.Node
	if err := s.db.Select("id", "name", "last_seen_at", "enabled", "asset_json", "usage_month", "month_up", "month_down").
		Preload("Cores", "state = ?", proto.CoreError).Order("id").Find(&nodes).Error; err != nil {
		return nil, err
	}
	var clients []model.Client
	if err := s.db.Select("id", "email", "enable", "up", "down", "total_bytes", "expiry_time").Where("total_bytes > 0 OR expiry_time > 0").Order("id").Find(&clients).Error; err != nil {
		return nil, err
	}
	var certs []model.ManagedCertificate
	if err := s.db.Select("id", "domains", "status", "not_after").Order("id").Find(&certs).Error; err != nil {
		return nil, err
	}

	tasks := make([]OverviewTask, 0)
	for _, node := range nodes {
		items, err := assetTasks(node, now)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, items...)
		if !node.Enabled {
			continue
		}
		id := strconv.FormatUint(uint64(node.ID), 10)
		if !online(node.ID) {
			// Never connected is not an outage. Suppress stale core state while offline.
			if node.LastSeenAt > 0 && node.LastSeenAt <= now.Add(-offlineGrace).UnixMilli() {
				tasks = append(tasks, OverviewTask{Kind: "offline", ID: id, Name: node.Name, Urgent: true, Time: node.LastSeenAt})
			}
			continue
		}
		for _, core := range node.Cores {
			tasks = append(tasks, OverviewTask{Kind: "core", ID: id, Name: node.Name + " · " + string(core.CoreType), Urgent: true})
		}
	}
	week := now.Add(7 * 24 * time.Hour).UnixMilli()
	for _, cl := range clients {
		id := strconv.FormatUint(uint64(cl.ID), 10)
		used := cl.Up + cl.Down
		// Exhaustion and expiry can automatically disable a client. Keep those
		// hard limits visible; only show early warnings for enabled clients.
		if limit := cl.TotalBytes; limit > 0 && (used >= limit || (cl.Enable && used >= limit-limit/5)) {
			tasks = append(tasks, OverviewTask{Kind: "quota", ID: id, Name: cl.Email, Used: used, Limit: limit, Urgent: used >= limit})
		}
		expired := cl.ExpiryTime <= now.UnixMilli()
		if cl.ExpiryTime > 0 && cl.ExpiryTime <= week && (cl.Enable || expired) {
			tasks = append(tasks, OverviewTask{Kind: "clientExpiry", ID: id, Name: cl.Email, Time: cl.ExpiryTime, Urgent: expired})
		}
	}
	for _, cert := range certs {
		var domains []string
		if err := json.Unmarshal([]byte(cert.Domains), &domains); err != nil {
			return nil, err
		}
		deadline := week
		if identifiersContainIP(domains) {
			deadline = now.Add(24 * time.Hour).UnixMilli()
		}
		task := OverviewTask{ID: cert.ID, Name: strings.Join(domains, ", "), Time: cert.NotAfter}
		switch {
		case cert.Status == "error":
			task.Kind = "certificateError"
			task.Urgent = true
		case cert.NotAfter > 0 && cert.NotAfter <= deadline:
			task.Kind = "certificateExpiry"
			task.Urgent = cert.NotAfter <= now.UnixMilli()
		default:
			continue
		}
		tasks = append(tasks, task)
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		if tasks[i].Urgent != tasks[j].Urgent {
			return tasks[i].Urgent
		}
		return tasks[i].Time < tasks[j].Time
	})
	return tasks, nil
}
