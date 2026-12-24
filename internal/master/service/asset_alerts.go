package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
)

// Run one serial worker. A failed delivery leaves the marker unchanged so the
// next sweep can retry. No database transaction is held during network I/O.
func (s *NotifyService) RunAssetAlerts(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		if err := s.checkAssetAlerts(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("asset reminders", "err", sanitizeTelegramError(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *NotifyService) checkAssetAlerts(ctx context.Context, now time.Time) error {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return err
	}
	if !(cfg.OnNodeRenewal || cfg.OnNodeQuota) || !(cfg.EmailEnabled || cfg.TelegramEnabled || cfg.WebhookEnabled) {
		return nil
	}
	var nodes []model.Node
	if err := s.db.WithContext(ctx).Select("id", "name", "asset_json", "usage_month", "month_up", "month_down", "renewal_notice", "quota_notice").Where("asset_json <> ?", "").Find(&nodes).Error; err != nil {
		return err
	}
	for _, node := range nodes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		tasks, err := assetTasks(node, now)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			var field, key, event, title, body string
			switch task.Kind {
			case "nodeRenewal":
				if !cfg.OnNodeRenewal {
					continue
				}
				stage := "即将到期"
				if task.Urgent {
					stage = "到期或逾期"
				}
				date := time.UnixMilli(task.Time).UTC().Format(time.DateOnly)
				field = "renewal_notice"
				key = fmt.Sprintf("%s:%t", date, task.Urgent)
				if node.RenewalNotice == key {
					continue
				}
				event = "node_renewal"
				title = "服务器续费 · " + stage
				body = fmt.Sprintf("%s · 续费日期 %s UTC，请核对账单。", node.Name, date)
			case "nodeQuota":
				if !cfg.OnNodeQuota {
					continue
				}
				threshold := 80
				if task.Urgent {
					threshold = 100
				}
				field = "quota_notice"
				key = fmt.Sprintf("%s:%s:%d:%d", node.UsageMonth, task.Direction, task.Limit, threshold)
				if node.QuotaNotice == key {
					continue
				}
				event = "node_quota"
				title = fmt.Sprintf("服务器月流量达到 %d%%", threshold)
				body = fmt.Sprintf("%s · %s UTC · %s · %.2f / %.2f GiB", node.Name, node.UsageMonth, task.Direction, float64(task.Used)/(1<<30), float64(task.Limit)/(1<<30))
			default:
				continue
			}
			sendCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := s.dispatch(sendCtx, event, title, body, false)
			cancel()
			if err != nil {
				slog.Warn("node asset alert failed", "node", node.ID, "event", event, "err", sanitizeTelegramError(err))
				continue
			}
			if err := s.db.Model(&model.Node{}).Where("id = ? AND asset_json = ?", node.ID, node.AssetJSON).UpdateColumn(field, key).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
