package service

import (
	"errors"
	"strconv"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const performanceRetentionKey = "node_performance_days"

type PerformancePoint struct {
	Timestamp int64    `json:"timestamp"`
	Samples   int      `json:"samples"`
	CPU       *float64 `json:"cpu"`
	Memory    *float64 `json:"memory"`
	Disk      *float64 `json:"disk"`
	Upload    *float64 `json:"upload"`
	Download  *float64 `json:"download"`
}

type PerformanceHistory struct {
	StepMs        int64              `json:"stepMs"`
	RetentionDays int                `json:"retentionDays"`
	Series        []PerformancePoint `json:"series"`
}

func (s *StatsService) PerformanceRetention() (int, error) {
	var row model.Setting
	err := s.db.First(&row, "key = ?", performanceRetentionKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 90, nil
	}
	if err != nil {
		return 0, err
	}
	days, err := strconv.Atoi(row.Value)
	if err != nil || days < 1 || days > 365 {
		return 0, errors.New("invalid performance retention")
	}
	return days, nil
}

func (s *StatsService) SetPerformanceRetention(days int) error {
	if days < 1 || days > 365 {
		return errors.New("retention must be 1–365 days")
	}
	return s.db.Save(&model.Setting{Key: performanceRetentionKey, Value: strconv.Itoa(days)}).Error
}

func (s *StatsService) PrunePerformance(now time.Time) error {
	days, err := s.PerformanceRetention()
	if err != nil {
		return err
	}
	return s.db.Where("bucket_start < ?", performanceCutoff(now, days)).Delete(&model.NodePerformance{}).Error
}

func performanceCutoff(now time.Time, days int) int64 {
	return truncateHourMs(now.UnixMilli()) - int64(days*24-1)*hourMillis
}

func freshNodeMetrics(lastSeen int64, now time.Time) bool {
	return lastSeen > 0 && lastSeen >= now.Add(-90*time.Second).UnixMilli() && lastSeen <= now.UnixMilli()
}

// Called inside the existing minute sample transaction for online nodes.
// Keep independent denominators for missing RAM/disk totals.
func recordPerformance(tx *gorm.DB, node model.Node, now time.Time) error {
	if !freshNodeMetrics(node.LastSeenAt, now) {
		return nil
	}
	row := model.NodePerformance{NodeID: node.ID, BucketStart: truncateHourMs(now.UnixMilli()), Samples: 1, CPU: node.CPUPercent, Upload: float64(node.NetUpRate), Download: float64(node.NetDownRate)}
	if pct := usagePercent(node.MemUsed, node.MemTotal); pct != nil {
		row.Memory = *pct
		row.MemorySamples = 1
	}
	if pct := usagePercent(node.DiskUsed, node.DiskTotal); pct != nil {
		row.Disk = *pct
		row.DiskSamples = 1
	}
	updates := map[string]any{}
	for _, field := range []string{"samples", "cpu", "memory", "disk", "memory_samples", "disk_samples", "upload", "download"} {
		updates[field] = gorm.Expr(field + " + excluded." + field)
	}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "node_id"}, {Name: "bucket_start"}}, DoUpdates: clause.Assignments(updates)}).Create(&row).Error
}

func sampleAverage(total float64, n int) *float64 {
	if n == 0 {
		return nil
	}
	value := total / float64(n)
	return &value
}

func (s *StatsService) Performance(nodeID uint, period string, now time.Time) (*PerformanceHistory, error) {
	var n model.Node
	if err := s.db.Select("id").First(&n, nodeID).Error; err != nil {
		return nil, err
	}
	days, err := s.PerformanceRetention()
	if err != nil {
		return nil, err
	}
	_, step, window := trafficWindow(period, now.UnixMilli())
	start := window[0].Timestamp
	var rows []model.NodePerformance
	if err := s.db.Where("node_id = ? AND bucket_start BETWEEN ? AND ?", nodeID, max(start, performanceCutoff(now, days)), truncateHourMs(now.UnixMilli())).Find(&rows).Error; err != nil {
		return nil, err
	}
	sums := make([]model.NodePerformance, len(window))
	for _, r := range rows {
		sum := &sums[(r.BucketStart-start)/step]
		sum.Samples += r.Samples
		sum.MemorySamples += r.MemorySamples
		sum.DiskSamples += r.DiskSamples
		sum.CPU += r.CPU
		sum.Memory += r.Memory
		sum.Disk += r.Disk
		sum.Upload += r.Upload
		sum.Download += r.Download
	}
	result := &PerformanceHistory{StepMs: step, RetentionDays: days, Series: make([]PerformancePoint, len(window))}
	for i, v := range sums {
		result.Series[i] = PerformancePoint{Timestamp: window[i].Timestamp, Samples: v.Samples, CPU: sampleAverage(v.CPU, v.Samples), Memory: sampleAverage(v.Memory, v.MemorySamples), Disk: sampleAverage(v.Disk, v.DiskSamples), Upload: sampleAverage(v.Upload, v.Samples), Download: sampleAverage(v.Download, v.Samples)}
	}
	return result, nil
}
