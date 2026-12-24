package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type NodeService struct {
	db         *gorm.DB
	tunnels    *tunnel.Manager
	wsHub      *hub.Hub
	enrichHook func(*model.Node)
	eventHook  func(eventType, title, body string)
}

func NewNodeService(gdb *gorm.DB, tunnels *tunnel.Manager, wsHub *hub.Hub) *NodeService {
	return &NodeService{
		db:      gdb,
		tunnels: tunnels,
		wsHub:   wsHub,
	}
}

func (s *NodeService) SetEnrichHook(fn func(*model.Node)) {
	s.enrichHook = fn
}

func (s *NodeService) SetEventHook(fn func(eventType, title, body string)) {
	s.eventHook = fn
}

const (
	DefaultAgentService      = "mcui-agent"
	CustomAgentServicePrefix = "mcui-agent-"
)

var (
	agentServiceSuffixRE    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,35}$`)
	ErrAgentServiceConflict = errors.New("agent service name was modified by another request; please refresh and try again")
)

// NormalizeAgentService validates and normalizes an Agent service name.
// Empty string or "mcui-agent" normalizes to "" (meaning the default service).
// Custom names must start with "mcui-agent-" followed by 1-36 lowercase ASCII
// letters, digits, hyphens, or underscores.
func NormalizeAgentService(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || name == DefaultAgentService {
		return "", nil
	}
	if !strings.HasPrefix(name, CustomAgentServicePrefix) {
		return "", errors.New(`agent service name must be "mcui-agent" or start with "mcui-agent-"`)
	}
	suffix := strings.TrimPrefix(name, CustomAgentServicePrefix)
	if !agentServiceSuffixRE.MatchString(suffix) {
		return "", errors.New("agent service suffix must be 1-36 lowercase letters, digits, hyphens, or underscores, starting with a letter or digit")
	}
	return CustomAgentServicePrefix + suffix, nil
}

type CreateNodeInput struct {
	Name         string `json:"name"`
	PublicHost   string `json:"publicHost"`
	AgentService string `json:"agentService,omitempty"`
	Remark       string `json:"remark"`
}

type UpdateNodeInput struct {
	Name                 string  `json:"name"`
	PublicHost           *string `json:"publicHost,omitempty"`
	AgentService         *string `json:"agentService,omitempty"`
	ExpectedAgentService *string `json:"expectedAgentService,omitempty"`
	Remark               *string `json:"remark,omitempty"`
	Enabled              *bool   `json:"enabled,omitempty"`
}

type NodeWithEnroll struct {
	Node        model.Node `json:"node"`
	EnrollToken string     `json:"enrollToken"`
}

func (s *NodeService) CreateNode(in CreateNodeInput) (*NodeWithEnroll, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errors.New("node name is required")
	}
	agentService, err := NormalizeAgentService(in.AgentService)
	if err != nil {
		return nil, err
	}
	enrollToken, err := crypto.RandomHex(20)
	if err != nil {
		return nil, err
	}
	node := model.Node{
		Name:            name,
		PublicHost:      strings.TrimSpace(in.PublicHost),
		AgentService:    agentService,
		Remark:          strings.TrimSpace(in.Remark),
		Enabled:         true,
		EnrollTokenHash: crypto.SHA256Hex(enrollToken),
		EnrollExpiresAt: time.Now().Add(24 * time.Hour).UnixMilli(),
	}
	if err := s.db.Create(&node).Error; err != nil {
		return nil, fmt.Errorf("create node: %w", err)
	}
	return &NodeWithEnroll{Node: node, EnrollToken: enrollToken}, nil
}

func (s *NodeService) RotateEnrollToken(nodeID uint, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	enrollToken, err := crypto.RandomHex(20)
	if err != nil {
		return "", err
	}
	res := s.db.Model(&model.Node{}).Where("id = ?", nodeID).Updates(map[string]any{
		"enroll_token_hash": crypto.SHA256Hex(enrollToken),
		"enroll_expires_at": time.Now().Add(ttl).UnixMilli(),
	})
	if res.Error != nil {
		return "", res.Error
	}
	if res.RowsAffected == 0 {
		return "", gorm.ErrRecordNotFound
	}
	return enrollToken, nil
}

func (s *NodeService) UpdateNode(nodeID uint, in UpdateNodeInput) (*model.Node, error) {
	updates := map[string]any{}
	if name := strings.TrimSpace(in.Name); name != "" {
		updates["name"] = name
	}
	if in.PublicHost != nil {
		updates["public_host"] = strings.TrimSpace(*in.PublicHost)
	}
	if in.Remark != nil {
		updates["remark"] = strings.TrimSpace(*in.Remark)
	}
	var expectedAgentService *string
	if in.AgentService != nil {
		agentService, err := NormalizeAgentService(*in.AgentService)
		if err != nil {
			return nil, err
		}
		updates["agent_service"] = agentService
		if in.ExpectedAgentService != nil {
			expected, err := NormalizeAgentService(*in.ExpectedAgentService)
			if err != nil {
				return nil, fmt.Errorf("expected agent service: %w", err)
			}
			expectedAgentService = &expected
		}
	}
	if in.Enabled != nil {
		updates["enabled"] = *in.Enabled
	}
	if len(updates) == 0 {
		return s.GetNode(nodeID)
	}
	updates["updated_at"] = time.Now().UnixMilli()

	q := s.db.Model(&model.Node{}).Where("id = ?", nodeID)
	if expectedAgentService != nil {
		q = q.Where("COALESCE(agent_service, '') = ?", *expectedAgentService)
	}
	res := q.Updates(updates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		var existing model.Node
		if err := s.db.Select("id").First(&existing, nodeID).Error; err != nil {
			return nil, err
		}
		if expectedAgentService != nil {
			return nil, ErrAgentServiceConflict
		}
	}
	if in.Enabled != nil && !*in.Enabled && s.tunnels != nil {
		s.tunnels.Disconnect(nodeID)
	}
	updated, err := s.GetNode(nodeID)
	if err != nil {
		return nil, err
	}
	if s.wsHub != nil {
		s.wsHub.Broadcast("node.updated", updated)
	}
	return updated, nil
}

// SetAgentService atomically updates only the node's persisted agent_service column.
// When expectedAgentService is non-nil, the update succeeds only if the current value matches
// after normalization; otherwise ErrAgentServiceConflict is returned.
func (s *NodeService) SetAgentService(nodeID uint, agentService string, expectedAgentService *string) (*model.Node, error) {
	return s.UpdateNode(nodeID, UpdateNodeInput{
		AgentService:         &agentService,
		ExpectedAgentService: expectedAgentService,
	})
}

func (s *NodeService) DeleteNode(nodeID uint) error {
	if s.tunnels != nil {
		s.tunnels.Disconnect(nodeID)
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var inboundIDs []uint
		if err := tx.Model(&model.Inbound{}).Where("node_id = ?", nodeID).Pluck("id", &inboundIDs).Error; err != nil {
			return err
		}
		if len(inboundIDs) > 0 {
			if err := tx.Where("inbound_id IN ?", inboundIDs).Delete(&model.ClientInbound{}).Error; err != nil {
				return err
			}
			if err := tx.Where("inbound_id IN ?", inboundIDs).Delete(&model.InboundHostRule{}).Error; err != nil {
				return err
			}
			if err := tx.Where("inbound_id IN ?", inboundIDs).Delete(&model.RealityWatch{}).Error; err != nil {
				return err
			}
			if err := detachGroupInbounds(tx, inboundIDs); err != nil {
				return err
			}
			if err := tx.Where("id IN ?", inboundIDs).Delete(&model.Inbound{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("node_id = ?", nodeID).Delete(&model.NodeCore{}).Error; err != nil {
			return err
		}
		if err := tx.Where("node_id = ?", nodeID).Delete(&model.NodeXrayConfig{}).Error; err != nil {
			return err
		}
		if err := tx.Where("node_id = ?", nodeID).Delete(&model.NodeSingboxConfig{}).Error; err != nil {
			return err
		}
		if err := tx.Where("node_id = ?", nodeID).Delete(&model.NodePerformance{}).Error; err != nil {
			return err
		}
		if err := tx.Where("node_id = ?", nodeID).Delete(&model.NodeUptimeStat{}).Error; err != nil {
			return err
		}
		if err := tx.Where("entity_type = ? AND entity_id = ?", "node", nodeID).Delete(&model.TrafficStat{}).Error; err != nil {
			return err
		}

		// Remove deleted nodeID from any ManagedCertificate.NodeIDs JSON arrays.
		var certs []model.ManagedCertificate
		if err := tx.Find(&certs).Error; err != nil {
			return err
		}
		for _, cert := range certs {
			var ids []uint
			if err := json.Unmarshal([]byte(cert.NodeIDs), &ids); err != nil || len(ids) == 0 {
				continue
			}
			filtered := make([]uint, 0, len(ids))
			changed := false
			for _, id := range ids {
				if id == nodeID {
					changed = true
					continue
				}
				filtered = append(filtered, id)
			}
			if changed {
				raw, err := json.Marshal(filtered)
				if err != nil {
					return err
				}
				if err := tx.Model(&model.ManagedCertificate{}).Where("id = ?", cert.ID).Update("node_ids", string(raw)).Error; err != nil {
					return err
				}
			}
		}

		if err := detachStatusNode(tx, nodeID); err != nil {
			return err
		}
		return tx.Delete(&model.Node{}, nodeID).Error
	})
}

func (s *NodeService) ListNodes() ([]model.Node, error) {
	var nodes []model.Node
	if err := s.db.Preload("Cores").Order("id ASC").Find(&nodes).Error; err != nil {
		return nil, err
	}
	for i := range nodes {
		if s.tunnels != nil {
			nodes[i].Online = s.tunnels.IsOnline(nodes[i].ID)
		}
		if s.enrichHook != nil {
			s.enrichHook(&nodes[i])
		}
	}
	return nodes, nil
}

func (s *NodeService) GetNode(nodeID uint) (*model.Node, error) {
	var node model.Node
	if err := s.db.Preload("Cores").First(&node, nodeID).Error; err != nil {
		return nil, err
	}
	if s.tunnels != nil {
		node.Online = s.tunnels.IsOnline(node.ID)
	}
	if s.enrichHook != nil {
		s.enrichHook(&node)
	}
	return &node, nil
}

func (s *NodeService) Enroll(req proto.EnrollRequest) (*proto.EnrollResponse, error) {
	rawToken := strings.TrimSpace(req.EnrollToken)
	if rawToken == "" {
		return nil, errors.New("enrollToken is required")
	}
	tokenHash := crypto.SHA256Hex(rawToken)

	var resp proto.EnrollResponse
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var node model.Node
		if err := tx.Where("enroll_token_hash = ?", tokenHash).First(&node).Error; err != nil {
			return errors.New("invalid or already-consumed enrollment token")
		}
		if time.Now().UnixMilli() > node.EnrollExpiresAt {
			return errors.New("enrollment token has expired")
		}

		nodeToken, err := crypto.RandomHex(32)
		if err != nil {
			return err
		}
		node.NodeTokenHash = crypto.SHA256Hex(nodeToken)
		node.UsageBaseline = false
		node.EnrollTokenHash = ""
		node.EnrollExpiresAt = 0
		node.Hostname = req.Hostname
		node.OS = req.OS
		node.Arch = req.Arch
		node.Enabled = true
		node.ConfigDirty = true

		if err := tx.Save(&node).Error; err != nil {
			return err
		}

		resp = proto.EnrollResponse{
			NodeID:    node.ID,
			NodeName:  node.Name,
			NodeToken: nodeToken,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

func (s *NodeService) AuthenticateNodeToken(rawBearer string) (*model.Node, error) {
	token := strings.TrimSpace(strings.TrimPrefix(rawBearer, "Bearer"))
	if token == "" {
		return nil, errors.New("missing bearer token")
	}
	hash := crypto.SHA256Hex(token)
	var node model.Node
	if err := s.db.Where("node_token_hash = ? AND enabled = ?", hash, true).First(&node).Error; err != nil {
		return nil, errors.New("invalid or disabled node token")
	}
	return &node, nil
}

func (s *NodeService) MarkDirty(nodeID uint) error {
	return s.db.Model(&model.Node{}).Where("id = ?", nodeID).Update("config_dirty", true).Error
}

func (s *NodeService) ClearDirty(nodeID uint) error {
	return s.db.Model(&model.Node{}).Where("id = ?", nodeID).Update("config_dirty", false).Error
}

const maxTrafficValue int64 = 1<<63 - 1

func addTraffic(current, delta int64) (int64, error) {
	if delta < 0 {
		return 0, errors.New("traffic delta must not be negative")
	}
	if current < 0 || delta > maxTrafficValue-current {
		return 0, errors.New("traffic counter is invalid or would overflow")
	}
	return current + delta, nil
}

// HandleAgentReport persists system metrics, core statuses, and traffic deltas reported by an Agent.
// Returns affectedClientEmails if any client exceeded quota or expired during this report tick.
func (s *NodeService) HandleAgentReport(nodeID uint, rep proto.AgentReport) ([]uint, error) {
	for tag, delta := range rep.InboundTraffic {
		if delta.Up < 0 || delta.Down < 0 {
			return nil, fmt.Errorf("inbound %q reported a negative traffic delta", tag)
		}
	}
	for email, delta := range rep.UserTraffic {
		if delta.Up < 0 || delta.Down < 0 {
			return nil, fmt.Errorf("client %q reported a negative traffic delta", email)
		}
	}

	now := time.Now().UnixMilli()
	var depletedNodeIDs []uint
	type pendingAlert struct {
		eventType string
		title     string
		body      string
	}
	var alerts []pendingAlert

	err := s.db.Transaction(func(tx *gorm.DB) error {
		var nodeRow model.Node
		if err := tx.Select("id", "name", "usage_month", "usage_baseline", "month_up", "month_down", "net_up_total", "net_down_total", "uptime").First(&nodeRow, nodeID).Error; err != nil {
			return err
		}
		nodeLabel := nodeRow.Name
		if nodeLabel == "" {
			nodeLabel = fmt.Sprintf("Node #%d", nodeID)
		}

		var prevCores []model.NodeCore
		_ = tx.Where("node_id = ?", nodeID).Find(&prevCores).Error
		prevCoreStates := make(map[proto.CoreType]proto.CoreState, len(prevCores))
		for _, pc := range prevCores {
			prevCoreStates[pc.CoreType] = pc.State
		}

		updates := map[string]any{
			"last_seen_at":   now,
			"agent_version":  rep.AgentVersion,
			"hostname":       rep.System.Hostname,
			"os":             rep.System.OS,
			"arch":           rep.System.Arch,
			"cpu_percent":    rep.System.CPUPercent,
			"cpu_cores":      rep.System.CPUCores,
			"mem_used":       rep.System.MemUsed,
			"mem_total":      rep.System.MemTotal,
			"disk_used":      rep.System.DiskUsed,
			"disk_total":     rep.System.DiskTotal,
			"net_up_rate":    rep.System.NetUpRate,
			"net_down_rate":  rep.System.NetDownRate,
			"net_up_total":   rep.System.NetUpTotal,
			"net_down_total": rep.System.NetDownTotal,
			"uptime":         rep.System.Uptime,
		}
		updateMonthlyUsage(updates, nodeRow, rep.System, time.UnixMilli(now))
		if rep.System.PublicIPv4 != "" {
			updates["public_ipv4"] = rep.System.PublicIPv4
		}
		if rep.System.PublicIPv6 != "" {
			updates["public_ipv6"] = rep.System.PublicIPv6
		}
		if err := tx.Model(&model.Node{}).Where("id = ?", nodeID).Updates(updates).Error; err != nil {
			return err
		}

		for _, cs := range rep.Cores {
			row := model.NodeCore{
				NodeID:           nodeID,
				CoreType:         cs.CoreType,
				Installed:        cs.Installed,
				InstalledVersion: cs.Version,
				State:            cs.State,
				ErrorMsg:         cs.ErrorMsg,
				ProgressPct:      cs.ProgressPct,
				ConfigHash:       cs.ConfigHash,
				V2RayAPI:         cs.V2RayAPI,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "node_id"}, {Name: "core_type"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"installed", "installed_version", "state", "error_msg", "progress_pct", "config_hash", "v2ray_api", "updated_at",
				}),
			}).Create(&row).Error; err != nil {
				return err
			}
			prevState := prevCoreStates[cs.CoreType]
			if cs.State == proto.CoreError && prevState != proto.CoreError {
				detail := strings.TrimSpace(cs.ErrorMsg)
				if detail == "" {
					detail = "core process exited abnormally"
				}
				alerts = append(alerts, pendingAlert{
					eventType: "core_crash",
					title:     fmt.Sprintf("内核异常退出: %s (%s)", nodeLabel, cs.CoreType),
					body:      fmt.Sprintf("节点 %s 的 %s 内核进入异常状态: %s", nodeLabel, cs.CoreType, detail),
				})
			}
		}

		var nodeUpDelta, nodeDownDelta int64
		for tag, delta := range rep.InboundTraffic {
			if delta.Up == 0 && delta.Down == 0 {
				continue
			}
			nodeUpDelta += delta.Up
			nodeDownDelta += delta.Down
			var inbound model.Inbound
			if err := tx.Where("node_id = ? AND tag = ?", nodeID, tag).First(&inbound).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return err
			}
			up, err := addTraffic(inbound.Up, delta.Up)
			if err != nil {
				return fmt.Errorf("inbound %q upload counter: %w", tag, err)
			}
			down, err := addTraffic(inbound.Down, delta.Down)
			if err != nil {
				return fmt.Errorf("inbound %q download counter: %w", tag, err)
			}
			if err := tx.Model(&inbound).Updates(map[string]any{"up": up, "down": down}).Error; err != nil {
				return err
			}
		}

		var exhaustedClientIDs []uint
		clientDeltas := make(map[uint][2]int64)
		for email, delta := range rep.UserTraffic {
			if delta.Up == 0 && delta.Down == 0 {
				continue
			}
			var cl model.Client
			if err := tx.Where("email = ?", email).First(&cl).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return err
			}
			var bindingCount int64
			if err := tx.Table("client_inbounds").
				Joins("JOIN inbounds ON inbounds.id = client_inbounds.inbound_id").
				Where("client_inbounds.client_id = ? AND inbounds.node_id = ?", cl.ID, nodeID).
				Count(&bindingCount).Error; err != nil {
				return err
			}
			if bindingCount == 0 {
				continue
			}

			up, err := addTraffic(cl.Up, delta.Up)
			if err != nil {
				return fmt.Errorf("client %q upload counter: %w", email, err)
			}
			down, err := addTraffic(cl.Down, delta.Down)
			if err != nil {
				return fmt.Errorf("client %q download counter: %w", email, err)
			}
			used, err := addTraffic(up, down)
			if err != nil {
				return fmt.Errorf("client %q total counter: %w", email, err)
			}
			cd := clientDeltas[cl.ID]
			cd[0] += delta.Up
			cd[1] += delta.Down
			clientDeltas[cl.ID] = cd

			clientUpdates := map[string]any{"up": up, "down": down}
			if cl.TotalBytes > 0 {
				if !cl.Alerted100 && used >= cl.TotalBytes {
					clientUpdates["alerted100"] = true
					clientUpdates["alerted80"] = true
					alerts = append(alerts, pendingAlert{
						eventType: "client_quota",
						title:     fmt.Sprintf("客户端流量已耗尽: %s", cl.Email),
						body:      fmt.Sprintf("客户端 %s 已使用 100%% 流量配额并已自动停用。", cl.Email),
					})
				} else if !cl.Alerted80 && float64(used) >= float64(cl.TotalBytes)*0.8 {
					clientUpdates["alerted80"] = true
					alerts = append(alerts, pendingAlert{
						eventType: "client_quota",
						title:     fmt.Sprintf("客户端流量达到 80%%: %s", cl.Email),
						body:      fmt.Sprintf("客户端 %s 当前流量使用已超过配额的 80%%。", cl.Email),
					})
				}
			}
			if err := tx.Model(&cl).Updates(clientUpdates).Error; err != nil {
				return err
			}
			if cl.Enable {
				overQuota := cl.TotalBytes > 0 && used >= cl.TotalBytes
				expired := cl.ExpiryTime > 0 && now >= cl.ExpiryTime
				if overQuota || expired {
					if err := tx.Model(&cl).Update("enable", false).Error; err != nil {
						return err
					}
					exhaustedClientIDs = append(exhaustedClientIDs, cl.ID)
				}
			}
		}

		if err := RecordTraffic(tx, now, nodeID, nodeUpDelta, nodeDownDelta, clientDeltas); err != nil {
			return err
		}

		if len(exhaustedClientIDs) > 0 {
			if err := tx.Model(&model.Inbound{}).
				Distinct("inbounds.node_id").
				Joins("JOIN client_inbounds ON client_inbounds.inbound_id = inbounds.id").
				Where("client_inbounds.client_id IN ?", exhaustedClientIDs).
				Pluck("inbounds.node_id", &depletedNodeIDs).Error; err != nil {
				return err
			}
			if len(depletedNodeIDs) > 0 {
				if err := tx.Model(&model.Node{}).Where("id IN ?", depletedNodeIDs).Update("config_dirty", true).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if s.eventHook != nil {
		for _, a := range alerts {
			s.eventHook(a.eventType, a.title, a.body)
		}
	}

	if s.wsHub != nil {
		if updated, gerr := s.GetNode(nodeID); gerr == nil {
			s.wsHub.Broadcast("node.updated", updated)
		}
	}
	return depletedNodeIDs, nil
}
