package service

import (
	"sort"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const hourMillis int64 = 3600 * 1000

type StatsService struct {
	db *gorm.DB
}

func NewStatsService(gdb *gorm.DB) *StatsService {
	return &StatsService{db: gdb}
}

type TrafficPoint struct {
	Timestamp int64 `json:"timestamp"`
	Up        int64 `json:"up"`
	Down      int64 `json:"down"`
}

type EntityTrafficRank struct {
	ID        uint     `json:"id"`
	Name      string   `json:"name"`
	Up        int64    `json:"up"`
	Down      int64    `json:"down"`
	Total     int64    `json:"total"`
	UptimePct *float64 `json:"uptimePct,omitempty"`
}

type AnalyticsOverview struct {
	Range            string              `json:"range"`
	StepMs           int64               `json:"stepMs"`
	TotalUp          int64               `json:"totalUp"`
	TotalDown        int64               `json:"totalDown"`
	AverageUptimePct float64             `json:"averageUptimePct"`
	Series           []TrafficPoint      `json:"series"`
	TopNodes         []EntityTrafficRank `json:"topNodes"`
	TopClients       []EntityTrafficRank `json:"topClients"`
}

func truncateHourMs(nowMs int64) int64 {
	if nowMs <= 0 {
		return 0
	}
	return (nowMs / hourMillis) * hourMillis
}

// RecordTraffic upserts hourly node and client traffic deltas inside the caller's transaction.
func RecordTraffic(tx *gorm.DB, nowMs int64, nodeID uint, nodeUp, nodeDown int64, clientDeltas map[uint][2]int64) error {
	bucket := truncateHourMs(nowMs)
	if nodeID > 0 && (nodeUp > 0 || nodeDown > 0) {
		row := model.TrafficStat{
			BucketStart: bucket,
			EntityType:  "node",
			EntityID:    nodeID,
			Up:          nodeUp,
			Down:        nodeDown,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "bucket_start"}, {Name: "entity_type"}, {Name: "entity_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"up":   gorm.Expr("traffic_stats.up + ?", nodeUp),
				"down": gorm.Expr("traffic_stats.down + ?", nodeDown),
			}),
		}).Create(&row).Error; err != nil {
			return err
		}
	}

	for clientID, delta := range clientDeltas {
		if clientID == 0 || (delta[0] <= 0 && delta[1] <= 0) {
			continue
		}
		row := model.TrafficStat{
			BucketStart: bucket,
			EntityType:  "client",
			EntityID:    clientID,
			Up:          delta[0],
			Down:        delta[1],
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "bucket_start"}, {Name: "entity_type"}, {Name: "entity_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"up":   gorm.Expr("traffic_stats.up + ?", delta[0]),
				"down": gorm.Expr("traffic_stats.down + ?", delta[1]),
			}),
		}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// RecordUptimeSample records one heartbeat sample for every enabled node in the current UTC hour.
func (s *StatsService) RecordUptimeSample(now time.Time, onlineNodeIDs map[uint]bool) error {
	bucket := truncateHourMs(now.UTC().UnixMilli())
	return s.db.Transaction(func(tx *gorm.DB) error {
		var nodes []model.Node
		if err := tx.Select("id", "cpu_percent", "mem_used", "mem_total", "disk_used", "disk_total", "net_up_rate", "net_down_rate", "last_seen_at").Where("enabled = ?", true).Find(&nodes).Error; err != nil {
			return err
		}
		for _, node := range nodes {
			nid := node.ID
			onlineInc := 0
			if onlineNodeIDs[nid] {
				onlineInc = 1
				if err := recordPerformance(tx, node, now); err != nil {
					return err
				}
			}
			row := model.NodeUptimeStat{
				BucketStart:   bucket,
				NodeID:        nid,
				OnlineSamples: onlineInc,
				TotalSamples:  1,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "bucket_start"}, {Name: "node_id"}},
				DoUpdates: clause.Assignments(map[string]any{
					"online_samples": gorm.Expr("node_uptime_stats.online_samples + ?", onlineInc),
					"total_samples":  gorm.Expr("node_uptime_stats.total_samples + 1"),
				}),
			}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *StatsService) PruneOldStats(retentionDays int) error {
	if retentionDays <= 0 {
		retentionDays = 90
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).UnixMilli()
	if err := s.db.Where("bucket_start < ?", cutoff).Delete(&model.TrafficStat{}).Error; err != nil {
		return err
	}
	return s.db.Where("bucket_start < ?", cutoff).Delete(&model.NodeUptimeStat{}).Error
}

// trafficWindow aligns both dashboards to UTC buckets, including the current partial bucket.
func trafficWindow(rangeKey string, nowMs int64) (string, int64, []TrafficPoint) {
	stepMs, buckets := hourMillis, 24
	switch rangeKey {
	case "7d":
		stepMs, buckets = 6*hourMillis, 28
	case "30d":
		stepMs, buckets = 24*hourMillis, 30
	default:
		rangeKey = "24h"
	}
	startMs := (nowMs/stepMs - int64(buckets-1)) * stepMs
	series := make([]TrafficPoint, buckets)
	for i := range series {
		series[i].Timestamp = startMs + int64(i)*stepMs
	}
	return rangeKey, stepMs, series
}

type ClientTraffic struct {
	Range              string         `json:"range"`
	StepMs             int64          `json:"stepMs"`
	AsOf               int64          `json:"asOf"`
	TotalUp            int64          `json:"totalUp"`
	TotalDown          int64          `json:"totalDown"`
	Series             []TrafficPoint `json:"series"`
	UsedBytes          int64          `json:"usedBytes"`
	QuotaBytes         int64          `json:"quotaBytes"`
	LastTrafficResetAt int64          `json:"lastTrafficResetAt"`
}

// GetClientTraffic reads counters and history in one snapshot. A quota reset does
// not split the hourly samples or remove traffic from the selected range.
func (s *StatsService) GetClientTraffic(id uint, rangeKey string, now time.Time) (*ClientTraffic, error) {
	result := &ClientTraffic{AsOf: now.UnixMilli()}
	result.Range, result.StepMs, result.Series = trafficWindow(rangeKey, result.AsOf)
	start := result.Series[0].Timestamp
	var stats []model.TrafficStat
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var client model.Client
		if err := tx.Select("id", "up", "down", "total_bytes", "last_traffic_reset_at").First(&client, id).Error; err != nil {
			return err
		}
		result.UsedBytes = client.Up + client.Down
		result.QuotaBytes = client.TotalBytes
		result.LastTrafficResetAt = client.LastTrafficResetAt
		return tx.Select("bucket_start", "up", "down").
			Where("entity_type = ? AND entity_id = ? AND bucket_start BETWEEN ? AND ?", "client", id, start, truncateHourMs(result.AsOf)).
			Find(&stats).Error
	})
	if err != nil {
		return nil, err
	}
	for _, st := range stats {
		point := &result.Series[(st.BucketStart-start)/result.StepMs]
		point.Up += st.Up
		point.Down += st.Down
		result.TotalUp += st.Up
		result.TotalDown += st.Down
	}
	return result, nil
}

func (s *StatsService) GetAnalytics(rangeKey string) (*AnalyticsOverview, error) {
	normKey, stepMs, series := trafficWindow(rangeKey, time.Now().UnixMilli())
	startMs := series[0].Timestamp
	buckets := len(series)

	var stats []model.TrafficStat
	if err := s.db.Where("bucket_start >= ?", startMs).Find(&stats).Error; err != nil {
		return nil, err
	}

	nodeTotals := make(map[uint][2]int64)
	clientTotals := make(map[uint][2]int64)
	var totalUp, totalDown int64

	for _, st := range stats {
		switch st.EntityType {
		case "node":
			cur := nodeTotals[st.EntityID]
			cur[0] += st.Up
			cur[1] += st.Down
			nodeTotals[st.EntityID] = cur
			totalUp += st.Up
			totalDown += st.Down

			idx := int((st.BucketStart - startMs) / stepMs)
			if idx >= 0 && idx < buckets {
				series[idx].Up += st.Up
				series[idx].Down += st.Down
			}
		case "client":
			cur := clientTotals[st.EntityID]
			cur[0] += st.Up
			cur[1] += st.Down
			clientTotals[st.EntityID] = cur
		}
	}

	// Node uptime aggregation
	var uptimeRows []model.NodeUptimeStat
	if err := s.db.Where("bucket_start >= ?", startMs).Find(&uptimeRows).Error; err != nil {
		return nil, err
	}
	uptimeOnline := make(map[uint]int)
	uptimeTotal := make(map[uint]int)
	var allOnline, allTotal int
	for _, r := range uptimeRows {
		uptimeOnline[r.NodeID] += r.OnlineSamples
		uptimeTotal[r.NodeID] += r.TotalSamples
		allOnline += r.OnlineSamples
		allTotal += r.TotalSamples
	}
	avgUptime := 100.0
	if allTotal > 0 {
		avgUptime = float64(allOnline) * 100.0 / float64(allTotal)
	}

	// Resolve names for nodes and clients
	var nodes []model.Node
	_ = s.db.Select("id, name").Find(&nodes).Error
	nodeNames := make(map[uint]string, len(nodes))
	for _, n := range nodes {
		nodeNames[n.ID] = n.Name
		if _, ok := nodeTotals[n.ID]; !ok && uptimeTotal[n.ID] > 0 {
			nodeTotals[n.ID] = [2]int64{0, 0}
		}
	}

	var clients []model.Client
	_ = s.db.Select("id, email").Find(&clients).Error
	clientNames := make(map[uint]string, len(clients))
	for _, c := range clients {
		clientNames[c.ID] = c.Email
	}

	topNodes := make([]EntityTrafficRank, 0, len(nodeTotals))
	for id, v := range nodeTotals {
		name := nodeNames[id]
		if name == "" {
			continue
		}
		item := EntityTrafficRank{
			ID:    id,
			Name:  name,
			Up:    v[0],
			Down:  v[1],
			Total: v[0] + v[1],
		}
		if tot := uptimeTotal[id]; tot > 0 {
			pct := float64(uptimeOnline[id]) * 100.0 / float64(tot)
			item.UptimePct = &pct
		}
		topNodes = append(topNodes, item)
	}
	sort.Slice(topNodes, func(i, j int) bool {
		if topNodes[i].Total != topNodes[j].Total {
			return topNodes[i].Total > topNodes[j].Total
		}
		return topNodes[i].ID < topNodes[j].ID
	})
	if len(topNodes) > 8 {
		topNodes = topNodes[:8]
	}

	topClients := make([]EntityTrafficRank, 0, len(clientTotals))
	for id, v := range clientTotals {
		name := clientNames[id]
		if name == "" {
			continue
		}
		topClients = append(topClients, EntityTrafficRank{
			ID:    id,
			Name:  name,
			Up:    v[0],
			Down:  v[1],
			Total: v[0] + v[1],
		})
	}
	sort.Slice(topClients, func(i, j int) bool {
		if topClients[i].Total != topClients[j].Total {
			return topClients[i].Total > topClients[j].Total
		}
		return topClients[i].ID < topClients[j].ID
	})
	if len(topClients) > 8 {
		topClients = topClients[:8]
	}

	return &AnalyticsOverview{
		Range:            normKey,
		StepMs:           stepMs,
		TotalUp:          totalUp,
		TotalDown:        totalDown,
		AverageUptimePct: avgUptime,
		Series:           series,
		TopNodes:         topNodes,
		TopClients:       topClients,
	}, nil
}
