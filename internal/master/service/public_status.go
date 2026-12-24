package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

const statusSettingKey = "public_status_v1"

type StatusEntry struct {
	NodeID uint   `json:"nodeId"`
	Alias  string `json:"alias"`
}

type StatusSettings struct {
	Enabled bool          `json:"enabled"`
	Title   string        `json:"title"`
	Layout  string        `json:"layout"`
	Theme   string        `json:"theme"`
	CPU     bool          `json:"cpu"`
	Memory  bool          `json:"memory"`
	Disk    bool          `json:"disk"`
	Nodes   []StatusEntry `json:"nodes"`
}

// This is the entire allowlist for one public row. Never pass a Node or the
// private settings (which contain internal IDs) to a public template.
type PublicStatusRow struct {
	Alias             string
	Online            bool
	CPU, Memory, Disk *float64
}

func validLabel(s string, max int) bool {
	return s != "" && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (cfg *StatusSettings) validate() error {
	cfg.Title = strings.TrimSpace(cfg.Title)
	if !validLabel(cfg.Title, 80) || (cfg.Theme != "system" && cfg.Theme != "light" && cfg.Theme != "dark") || (cfg.Layout != "cards" && cfg.Layout != "list") {
		return errors.New("invalid status page title, theme or layout")
	}
	if len(cfg.Nodes) > 100 || (cfg.Enabled && len(cfg.Nodes) == 0) {
		return errors.New("select 1–100 servers for publication")
	}
	ids := map[uint]bool{}
	labels := map[string]bool{}
	for i := range cfg.Nodes {
		entry := &cfg.Nodes[i]
		entry.Alias = strings.TrimSpace(entry.Alias)
		key := strings.ToLower(entry.Alias)
		if entry.NodeID == 0 || ids[entry.NodeID] || labels[key] || !validLabel(entry.Alias, 48) {
			return errors.New("each server needs a unique public alias and node")
		}
		ids[entry.NodeID], labels[key] = true, true
	}
	return nil
}

func readStatusSettings(db *gorm.DB) (StatusSettings, error) {
	var row model.Setting
	err := db.First(&row, "key = ?", statusSettingKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return StatusSettings{Title: "Service Status", Theme: "system", Layout: "cards", Nodes: []StatusEntry{}}, nil
	}
	if err != nil {
		return StatusSettings{}, err
	}
	var cfg StatusSettings
	if err := json.Unmarshal([]byte(row.Value), &cfg); err != nil {
		return StatusSettings{}, err
	}
	if err := cfg.validate(); err != nil {
		return StatusSettings{}, err
	}
	return cfg, nil
}

func (s *StatsService) StatusSettings() (StatusSettings, error) { return readStatusSettings(s.db) }

func saveStatusSettings(db *gorm.DB, cfg StatusSettings) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return db.Save(&model.Setting{Key: statusSettingKey, Value: string(raw)}).Error
}

func (s *StatsService) SetStatusSettings(cfg StatusSettings) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		ids := make([]uint, 0, len(cfg.Nodes))
		for _, entry := range cfg.Nodes {
			ids = append(ids, entry.NodeID)
		}
		if len(ids) > 0 {
			var count int64
			if err := tx.Model(&model.Node{}).Where("id IN ?", ids).Count(&count).Error; err != nil {
				return err
			}
			if int(count) != len(ids) {
				return errors.New("status page contains a missing node")
			}
		}
		return saveStatusSettings(tx, cfg)
	})
}

func detachStatusNode(tx *gorm.DB, id uint) error {
	cfg, err := readStatusSettings(tx)
	if err != nil {
		return err
	}
	for i, n := range cfg.Nodes {
		if n.NodeID == id {
			cfg.Nodes = append(cfg.Nodes[:i], cfg.Nodes[i+1:]...)
			if len(cfg.Nodes) == 0 {
				cfg.Enabled = false
			}
			return saveStatusSettings(tx, cfg)
		}
	}
	return nil
}

func usagePercent(used, total uint64) *float64 {
	if total == 0 {
		return nil
	}
	v := 100 * float64(used) / float64(total)
	return &v
}

func (s *StatsService) PublicStatusRows(cfg StatusSettings, online func(uint) bool) ([]PublicStatusRow, error) {
	if !cfg.Enabled || len(cfg.Nodes) == 0 {
		return nil, nil
	}
	ids := make([]uint, 0, len(cfg.Nodes))
	for _, entry := range cfg.Nodes {
		ids = append(ids, entry.NodeID)
	}
	var nodes []model.Node
	if err := s.db.Select("id", "cpu_percent", "mem_used", "mem_total", "disk_used", "disk_total", "last_seen_at").Where("enabled = ? AND id IN ?", true, ids).Find(&nodes).Error; err != nil {
		return nil, err
	}
	byID := make(map[uint]model.Node, len(nodes))
	for _, node := range nodes {
		byID[node.ID] = node
	}
	now := time.Now()
	rows := make([]PublicStatusRow, 0, len(nodes))
	for _, entry := range cfg.Nodes {
		n, ok := byID[entry.NodeID]
		if !ok {
			continue
		}
		row := PublicStatusRow{Alias: entry.Alias, Online: online(n.ID)}
		if row.Online && freshNodeMetrics(n.LastSeenAt, now) {
			if cfg.CPU {
				row.CPU = &n.CPUPercent
			}
			if cfg.Memory {
				row.Memory = usagePercent(n.MemUsed, n.MemTotal)
			}
			if cfg.Disk {
				row.Disk = usagePercent(n.DiskUsed, n.DiskTotal)
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}
