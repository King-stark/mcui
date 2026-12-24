package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

// Asset data is private to the asset API, not the monitor-scoped Node DTO.
type NodeAsset struct {
	Region       string   `json:"region"`
	Tags         []string `json:"tags"`
	Provider     string   `json:"provider"`
	CostCents    int64    `json:"costCents"`
	Currency     string   `json:"currency"`
	Cycle        string   `json:"cycle"`
	RenewalDate  string   `json:"renewalDate"`
	RemindDays   int      `json:"remindDays"`
	MonthlyBytes int64    `json:"monthlyBytes"`
	Direction    string   `json:"direction"`
}

type NodeAssetView struct {
	NodeAsset
	NodeID   uint   `json:"nodeId"`
	Month    string `json:"month"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Used     int64  `json:"used"`
}

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func (a *NodeAsset) normalize() error {
	a.Region = strings.TrimSpace(a.Region)
	a.Provider = strings.TrimSpace(a.Provider)
	if (a.Region != "" && !validLabel(a.Region, 48)) || (a.Provider != "" && !validLabel(a.Provider, 80)) {
		return errors.New("invalid region or provider")
	}
	if len(a.Tags) > 16 {
		return errors.New("at most 16 tags are allowed")
	}
	tags := make([]string, 0, len(a.Tags))
	seen := map[string]bool{}
	for _, tag := range a.Tags {
		tag = strings.TrimSpace(tag)
		key := strings.ToLower(tag)
		if !validLabel(tag, 32) {
			return errors.New("tags must contain 1–32 characters")
		}
		if !seen[key] {
			tags = append(tags, tag)
			seen[key] = true
		}
	}
	a.Tags = tags
	a.Currency = strings.ToUpper(strings.TrimSpace(a.Currency))
	if a.Currency == "" {
		a.Currency = "USD"
	}
	if !currencyPattern.MatchString(a.Currency) || a.CostCents < 0 || a.CostCents > 99999999999 {
		return errors.New("invalid price or currency")
	}
	switch a.Cycle {
	case "", "monthly", "quarterly", "semiannual", "yearly", "once":
	default:
		return errors.New("invalid billing cycle")
	}
	if a.RenewalDate != "" {
		due, err := time.Parse(time.DateOnly, a.RenewalDate)
		if err != nil || due.Year() < 1971 {
			return errors.New("renewal date must be YYYY-MM-DD after 1970")
		}
	}
	if a.RemindDays < 0 || a.RemindDays > 90 {
		return errors.New("remindDays must be 0–90")
	}
	if a.MonthlyBytes < 0 || a.MonthlyBytes > 1<<52 {
		return errors.New("invalid monthly quota")
	}
	if a.Direction == "" {
		a.Direction = "both"
	}
	switch a.Direction {
	case "both", "upload", "download":
	default:
		return errors.New("invalid quota direction")
	}
	return nil
}

func (s *NodeService) SaveNodeAsset(id uint, a NodeAsset) error {
	if err := a.normalize(); err != nil {
		return err
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	// Edit only asset configuration: never overwrite a concurrent Agent report.
	result := s.db.Model(&model.Node{}).Where("id = ?", id).Update("asset_json", string(raw))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s *NodeService) NodeAssets(now time.Time) ([]NodeAssetView, error) {
	var nodes []model.Node
	if err := s.db.Select("id", "asset_json", "usage_month", "month_up", "month_down").Order("id").Find(&nodes).Error; err != nil {
		return nil, err
	}
	views := make([]NodeAssetView, 0, len(nodes))
	for _, node := range nodes {
		view, err := assetView(node, now)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

func assetView(node model.Node, now time.Time) (NodeAssetView, error) {
	v := NodeAssetView{NodeID: node.ID, Month: now.UTC().Format("2006-01"), NodeAsset: NodeAsset{Currency: "USD", Direction: "both", RemindDays: 7, Tags: []string{}}}
	if node.AssetJSON != "" {
		if err := json.Unmarshal([]byte(node.AssetJSON), &v.NodeAsset); err != nil {
			return NodeAssetView{}, fmt.Errorf("invalid asset data for node %d", node.ID)
		}
	}
	if node.UsageMonth == v.Month {
		v.Upload = node.MonthUp
		v.Download = node.MonthDown
	}
	switch v.Direction {
	case "upload":
		v.Used = v.Upload
	case "download":
		v.Used = v.Download
	default:
		v.Used = v.Upload + v.Download
	}
	return v, nil
}

// Traffic is the observed increase in host counters, not the sum of proxy
// inbound deltas. Rebase across UTC month changes, resets or missing samples.
func updateMonthlyUsage(updates map[string]any, prev model.Node, sys proto.SystemMetrics, now time.Time) {
	month := now.UTC().Format("2006-01")
	if prev.UsageMonth != month {
		prev.MonthUp = 0
		prev.MonthDown = 0
	}
	valid := sys.NetUpTotal != 0 || sys.NetDownTotal != 0
	sameHost := prev.Uptime == 0 || sys.Uptime == 0 || sys.Uptime >= prev.Uptime
	delta := func(total int64, old, current uint64) int64 {
		if !prev.UsageBaseline || prev.UsageMonth != month || !sameHost || !valid || current < old {
			return total
		}
		// Keep the sum of the two counters in signed SQLite range.
		if current-old > uint64(math.MaxInt64/2-total) {
			return math.MaxInt64 / 2
		}
		return total + int64(current-old)
	}
	updates["usage_month"] = month
	updates["usage_baseline"] = valid
	updates["month_up"] = delta(prev.MonthUp, prev.NetUpTotal, sys.NetUpTotal)
	updates["month_down"] = delta(prev.MonthDown, prev.NetDownTotal, sys.NetDownTotal)
}

// Both dashboard and notifications use the same thresholds and UTC dates.
func assetTasks(n model.Node, now time.Time) ([]OverviewTask, error) {
	if n.AssetJSON == "" {
		return nil, nil
	}
	v, err := assetView(n, now)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatUint(uint64(n.ID), 10)
	var tasks []OverviewTask
	if v.RenewalDate != "" {
		due, err := time.Parse(time.DateOnly, v.RenewalDate)
		if err != nil {
			return nil, err
		}
		if !now.UTC().AddDate(0, 0, v.RemindDays).Before(due) {
			tasks = append(tasks, OverviewTask{ID: id, Name: n.Name, Kind: "nodeRenewal", Time: due.UnixMilli(), Urgent: !now.Before(due)})
		}
	}
	if limit := v.MonthlyBytes; limit > 0 && v.Used >= limit-limit/5 {
		tasks = append(tasks, OverviewTask{ID: id, Name: n.Name, Kind: "nodeQuota", Direction: v.Direction, Used: v.Used, Limit: limit, Urgent: v.Used >= limit})
	}
	return tasks, nil
}
