package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/mieru"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
	"github.com/hurried9326/mcui/pkg/tsubasa"
	"gorm.io/gorm"
)

type InboundService struct {
	db        *gorm.DB
	reconcile *ReconcileService
}

func NewInboundService(gdb *gorm.DB, reconcile *ReconcileService) *InboundService {
	return &InboundService{db: gdb, reconcile: reconcile}
}

type InboundInput struct {
	NodeID          uint               `json:"nodeId"`
	CoreType        proto.CoreType     `json:"coreType"`
	Remark          string             `json:"remark"`
	Enable          *bool              `json:"enable,omitempty"`
	SortOrder       *int               `json:"sortOrder,omitempty"`
	Listen          string             `json:"listen"`
	ConnectIPFamily string             `json:"connectIpFamily"`
	Port            int                `json:"port"`
	Protocol        proto.ProtocolType `json:"protocol"`
	Settings        json.RawMessage    `json:"settings,omitempty"`
	StreamSettings  json.RawMessage    `json:"streamSettings,omitempty"`
	Sniffing        json.RawMessage    `json:"sniffing,omitempty"`
}

type CloneInboundInput struct {
	TargetNodeID uint   `json:"targetNodeId"`
	Port         int    `json:"port"`
	Remark       string `json:"remark"`
	CopyClients  bool   `json:"copyClients"`
	CopyHosts    *bool  `json:"copyHosts,omitempty"`
	Enable       *bool  `json:"enable,omitempty"`
}

type MoveInboundInput struct {
	TargetNodeID uint   `json:"targetNodeId"`
	Port         int    `json:"port,omitempty"`
	Remark       string `json:"remark,omitempty"`
}

func isProtocolSupportedByCore(coreType proto.CoreType, protocol proto.ProtocolType) bool {
	switch coreType {
	case proto.CoreTsubasa:
		return protocol == proto.ProtocolTsubasa
	case proto.CoreMita:
		return protocol == proto.ProtocolMieru
	case proto.CoreXray:
		switch protocol {
		case proto.ProtocolVLESS, proto.ProtocolVMess, proto.ProtocolTrojan, proto.ProtocolShadowsocks, proto.ProtocolSOCKS:
			return true
		}
		return false
	case proto.CoreSingbox:
		switch protocol {
		case proto.ProtocolHysteria2, proto.ProtocolTUIC, proto.ProtocolAnyTLS,
			proto.ProtocolVLESS, proto.ProtocolShadowsocks, proto.ProtocolTrojan,
			proto.ProtocolVMess, proto.ProtocolNaive, proto.ProtocolSOCKS:
			return true
		}
		return false
	default:
		return false
	}
}

func validateInboundInput(in InboundInput) error {
	if in.NodeID == 0 {
		return errors.New("nodeId is required")
	}
	if in.Port < 1 || in.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if in.ConnectIPFamily != "" && in.ConnectIPFamily != "ipv4" && in.ConnectIPFamily != "ipv6" {
		return errors.New("connectIpFamily must be ipv4 or ipv6")
	}
	switch in.Protocol {
	case proto.ProtocolVLESS, proto.ProtocolVMess, proto.ProtocolTrojan, proto.ProtocolShadowsocks, proto.ProtocolSOCKS, proto.ProtocolMieru,
		proto.ProtocolHysteria2, proto.ProtocolTUIC, proto.ProtocolAnyTLS, proto.ProtocolNaive, proto.ProtocolTsubasa:
	default:
		return fmt.Errorf("unsupported protocol %q", in.Protocol)
	}
	for _, raw := range []json.RawMessage{in.Settings, in.StreamSettings, in.Sniffing} {
		if len(raw) > 0 && !json.Valid(raw) {
			return errors.New("invalid JSON in inbound settings/streamSettings/sniffing")
		}
	}
	ct := in.CoreType
	if ct == "" {
		ct = proto.CoreXray
	}
	if !isProtocolSupportedByCore(ct, in.Protocol) {
		return fmt.Errorf("protocol %q is incompatible with core %q", in.Protocol, ct)
	}
	if ct == proto.CoreTsubasa {
		if listen := strings.TrimSpace(in.Listen); listen != "" && net.ParseIP(listen) == nil {
			return errors.New("Tsubasa listen must be an IP address")
		}
		if len(in.StreamSettings) > 0 {
			var stream struct{ Network, Security string }
			if json.Unmarshal(in.StreamSettings, &stream) != nil || (stream.Network != "" && stream.Network != "udp") || (stream.Security != "" && stream.Security != "none") {
				return errors.New("Tsubasa requires UDP with native security")
			}
		}
	}
	if ct == proto.CoreMita || ct == proto.CoreTsubasa {
		_, _, err := inboundPortRange(ct, in.Port, in.Settings, in.StreamSettings)
		return err
	} else {
		var settings map[string]any
		if len(in.Settings) > 0 {
			if err := json.Unmarshal(in.Settings, &settings); err != nil || settings == nil {
				return errors.New("settings must be a JSON object")
			}
		}
		var stream map[string]any
		if len(in.StreamSettings) > 0 {
			if err := json.Unmarshal(in.StreamSettings, &stream); err != nil || stream == nil {
				return errors.New("streamSettings must be a JSON object")
			}
		}
		if in.Protocol == proto.ProtocolSOCKS {
			return validateSOCKSInbound(ct, settings, stream)
		}
		if ct == proto.CoreSingbox {
			if err := validateSingboxInbound(in.Protocol, settings, stream); err != nil {
				return err
			}
		} else if ct == proto.CoreXray {
			if err := validateXrayInbound(in.Protocol, settings); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateSOCKSInbound(core proto.CoreType, settings, stream map[string]any) error {
	for k, v := range settings {
		switch k {
		case "auth":
			if v != "password" {
				return errors.New("SOCKS5 requires password authentication")
			}
		case "udp":
			if _, ok := v.(bool); !ok || core != proto.CoreXray {
				return errors.New("SOCKS5 udp must be a boolean and is configurable only on Xray")
			}
		default:
			return fmt.Errorf("unsupported SOCKS5 setting %q; accounts come from bound clients", k)
		}
	}
	for k, v := range stream {
		if (k == "network" && v == "tcp") || (k == "security" && v == "none") ||
			(k == "sockopt" && core == proto.CoreXray) {
			continue
		}
		return errors.New("SOCKS5 requires plain TCP without TLS or transport wrappers")
	}
	return nil
}

func validateXrayInbound(protocol proto.ProtocolType, settings map[string]any) error {
	if settings == nil {
		return nil
	}
	rawFallbacks, exists := settings["fallbacks"]
	if !exists || rawFallbacks == nil {
		return nil
	}
	if protocol != proto.ProtocolVLESS && protocol != proto.ProtocolTrojan {
		return fmt.Errorf("fallbacks are only supported for VLESS and Trojan inbounds")
	}
	list, ok := rawFallbacks.([]any)
	if !ok {
		return errors.New("fallbacks must be an array")
	}
	for i, item := range list {
		fb, ok := item.(map[string]any)
		if !ok || fb == nil {
			return fmt.Errorf("fallbacks[%d] must be an object", i)
		}
		dest := fb["dest"]
		switch v := dest.(type) {
		case string:
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("fallbacks[%d].dest is required", i)
			}
		case float64:
			if v <= 0 || v > 65535 {
				return fmt.Errorf("fallbacks[%d].dest port must be 1-65535", i)
			}
		default:
			return fmt.Errorf("fallbacks[%d].dest is required", i)
		}
	}
	return nil
}

func validateSingboxInbound(protocol proto.ProtocolType, settings, stream map[string]any) error {
	sec, _ := stream["security"].(string)
	sec = strings.ToLower(strings.TrimSpace(sec))
	switch protocol {
	case proto.ProtocolHysteria2, proto.ProtocolTUIC, proto.ProtocolAnyTLS, proto.ProtocolNaive:
		if sec != "" && sec != "tls" {
			return fmt.Errorf("%s requires TLS security", protocol)
		}
	case proto.ProtocolVMess:
		if sec == "reality" {
			return errors.New("VMess does not support REALITY security")
		}
	}
	if protocol == proto.ProtocolHysteria2 {
		for _, k := range []string{"upMbps", "up_mbps", "downMbps", "down_mbps"} {
			if v, ok := settings[k].(float64); ok && v < 0 {
				return fmt.Errorf("%s must not be negative", k)
			}
		}
		if masq, ok := settings["masquerade"]; ok && masq != nil && masq != "" {
			if err := netutil.ValidateHysteria2Masquerade(masq); err != nil {
				return err
			}
		}
	}
	if protocol == proto.ProtocolTUIC {
		for _, k := range []string{"congestionControl", "congestion_control"} {
			if v, ok := settings[k].(string); ok && strings.TrimSpace(v) != "" {
				switch strings.TrimSpace(v) {
				case "bbr", "cubic", "new_reno":
				default:
					return fmt.Errorf("unsupported TUIC congestion control %q", v)
				}
			}
		}
	}
	return nil
}

// Keep the indexed port equal to the first port of a Mieru range.
func normalizeMieruPort(in *InboundInput) {
	if in.CoreType == proto.CoreMita {
		_, _, first, _, err := mieru.Parse(in.Settings, in.StreamSettings, in.Port)
		if err == nil {
			in.Port = first
		}
	}
}

func inboundPortRange(core proto.CoreType, port int, settings, stream []byte) (int, int, error) {
	switch core {
	case proto.CoreMita:
		_, _, start, end, err := mieru.Parse(settings, stream, port)
		return start, end, err
	case proto.CoreTsubasa:
		cfg, err := tsubasa.Parse(settings)
		if err != nil {
			return 0, 0, err
		}
		return port, max(port, cfg.PortEnd), cfg.ValidatePort(port)
	default:
		return port, port, nil
	}
}

var errPortConflict = errors.New("port range conflicts with inbound")

func (s *InboundService) checkPortConflicts(in InboundInput, exclude uint) error {
	start, end, err := inboundPortRange(in.CoreType, in.Port, in.Settings, in.StreamSettings)
	if err != nil {
		return err
	}
	var existing []model.Inbound
	if err := s.db.Where("node_id = ? AND id <> ?", in.NodeID, exclude).Find(&existing).Error; err != nil {
		return err
	}
	for _, ib := range existing {
		if in.CoreType == proto.CoreTsubasa && ib.CoreType == proto.CoreTsubasa {
			return errors.New("only one Tsubasa inbound is allowed per node")
		}
		a, b, err := inboundPortRange(ib.CoreType, ib.Port, []byte(ib.Settings), []byte(ib.StreamSettings))
		if err != nil {
			return fmt.Errorf("invalid port range on inbound %q: %w", ib.Remark, err)
		}
		if start <= b && a <= end {
			return fmt.Errorf("%w %q", errPortConflict, ib.Remark)
		}
	}
	return nil
}

func (s *InboundService) ListInbounds(nodeID uint) ([]model.Inbound, error) {
	var list []model.Inbound
	q := s.db.Order("sort_order ASC, id ASC")
	if nodeID > 0 {
		q = q.Where("node_id = ?", nodeID)
	}
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return list, nil
	}

	var nodes []model.Node
	_ = s.db.Select("id, name").Find(&nodes).Error
	nodeNames := make(map[uint]string, len(nodes))
	for _, n := range nodes {
		nodeNames[n.ID] = n.Name
	}

	type countRow struct {
		InboundID uint
		Cnt       int
	}
	var counts []countRow
	_ = s.db.Table("client_inbounds").
		Select("inbound_id, COUNT(*) AS cnt").
		Group("inbound_id").
		Scan(&counts).Error
	countMap := make(map[uint]int, len(counts))
	for _, c := range counts {
		countMap[c.InboundID] = c.Cnt
	}

	var hostCounts []countRow
	_ = s.db.Table("inbound_host_rules").
		Select("inbound_id, COUNT(*) AS cnt").
		Group("inbound_id").
		Scan(&hostCounts).Error
	hostCountMap := make(map[uint]int, len(hostCounts))
	for _, c := range hostCounts {
		hostCountMap[c.InboundID] = c.Cnt
	}

	for i := range list {
		list[i].NodeName = nodeNames[list[i].NodeID]
		list[i].ClientCount = countMap[list[i].ID]
		list[i].HostRuleCount = hostCountMap[list[i].ID]
	}
	return list, nil
}

// SQLite transactions start deferred. Take the writer lock before reading the
// source or checking overlapping ranges, even when the node has no inbounds.
func inboundWrite(db *gorm.DB, fn func(tx *gorm.DB) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE inbounds SET id = id WHERE 0").Error; err != nil {
			return err
		}
		return fn(tx)
	})
}

func (s *InboundService) writeAndSync(ctx context.Context, id uint, change func(*InboundService, model.Inbound) (*model.Inbound, error)) (*model.Inbound, error) {
	var ib *model.Inbound
	var before model.Inbound
	err := inboundWrite(s.db.WithContext(ctx), func(tx *gorm.DB) error {
		if id != 0 {
			if err := tx.First(&before, id).Error; err != nil {
				return err
			}
		}
		var err error
		ib, err = change(NewInboundService(tx, nil), before)
		if err != nil {
			return err
		}
		if ib.CoreType == proto.CoreTsubasa {
			// Check the final target inside the write transaction for create, edit, clone and move.
			var core model.NodeCore
			if err := tx.Select("installed_version").Where("node_id = ? AND core_type = ? AND installed = ?", ib.NodeID, ib.CoreType, true).Find(&core).Error; err != nil {
				return err
			}
			cfg, err := tsubasa.Parse([]byte(ib.Settings))
			if err != nil {
				return err
			}
			if err := cfg.ValidateVersion(core.InstalledVersion); err != nil {
				return err
			}
			return ensureTsubasaBindings(tx, ib.ID, cfg)
		}
		if ib.Protocol == proto.ProtocolSOCKS {
			if err := validateSOCKSBindings(tx, "inbound_id", ib.ID); err != nil {
				return err
			}
		}
		if before.CoreType == proto.CoreTsubasa {
			return tx.Model(&model.ClientInbound{}).Where("inbound_id = ?", ib.ID).Update("tunnel_ip", "").Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	nodes := []uint{ib.NodeID}
	if before.ID == ib.ID && before.NodeID != ib.NodeID {
		nodes = []uint{before.NodeID, ib.NodeID}
	}
	syncResult := reconcileNodes(ctx, s.db, s.reconcile, nodes)
	ib.SyncStatus = syncResult.SyncStatus
	ib.SyncErrors = syncResult.SyncErrors
	return ib, nil
}

func (s *InboundService) CreateInbound(ctx context.Context, in InboundInput) (*model.Inbound, error) {
	return s.writeAndSync(ctx, 0, func(tx *InboundService, _ model.Inbound) (*model.Inbound, error) {
		return tx.createInbound(in)
	})
}

func (s *InboundService) createInbound(in InboundInput) (*model.Inbound, error) {
	if in.Protocol == "socks5" {
		in.Protocol = proto.ProtocolSOCKS
	}
	if in.CoreType == "" {
		in.CoreType = proto.CoreXray
	}
	if in.ConnectIPFamily == "" {
		in.ConnectIPFamily = "ipv4"
	}
	if err := validateInboundInput(in); err != nil {
		return nil, err
	}
	normalizeMieruPort(&in)
	if err := prepareSS2022Settings(&in, ""); err != nil {
		return nil, err
	}

	var node model.Node
	if err := s.db.First(&node, in.NodeID).Error; err != nil {
		return nil, fmt.Errorf("node not found: %w", err)
	}

	// Enforce your workflow rule: the core must be installed on the node before creating an inbound on it.
	var nc model.NodeCore
	if err := s.db.Where("node_id = ? AND core_type = ? AND installed = ?", in.NodeID, in.CoreType, true).First(&nc).Error; err != nil {
		return nil, fmt.Errorf("core %q is not installed on node %q yet; install the core first", in.CoreType, node.Name)
	}

	if err := s.checkPortConflicts(in, 0); err != nil {
		return nil, err
	}

	suffix, _ := crypto.RandomHex(4)
	tag := fmt.Sprintf("ib-%d-%d-%s", in.NodeID, in.Port, suffix)

	enable := true
	if in.Enable != nil {
		enable = *in.Enable
	}
	listen := strings.TrimSpace(in.Listen)
	if listen == "" {
		listen = "0.0.0.0"
	}
	remark := strings.TrimSpace(in.Remark)
	if remark == "" {
		remark = fmt.Sprintf("%s-%s-%d", node.Name, in.Protocol, in.Port)
	}

	defaultStream := `{"network":"tcp","security":"none"}`
	switch in.Protocol {
	case proto.ProtocolTsubasa:
		defaultStream = `{"network":"udp","security":"none"}`
	case proto.ProtocolHysteria2, proto.ProtocolTUIC:
		defaultStream = `{"network":"udp","security":"tls"}`
	case proto.ProtocolAnyTLS, proto.ProtocolNaive:
		defaultStream = `{"network":"tcp","security":"tls"}`
	}

	sortOrder := 0
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	} else {
		var maxOrder int
		_ = s.db.Model(&model.Inbound{}).Select("COALESCE(MAX(sort_order), -10)").Scan(&maxOrder).Error
		sortOrder = maxOrder + 10
	}

	ib := model.Inbound{
		NodeID:          in.NodeID,
		CoreType:        in.CoreType,
		Tag:             tag,
		Remark:          remark,
		Enable:          enable,
		SortOrder:       sortOrder,
		Listen:          listen,
		ConnectIPFamily: in.ConnectIPFamily,
		Port:            in.Port,
		Protocol:        in.Protocol,
		Settings:        defaultJSONText(in.Settings, "{}"),
		StreamSettings:  defaultJSONText(in.StreamSettings, defaultStream),
		Sniffing:        defaultJSONText(in.Sniffing, `{"enabled":true,"destOverride":["http","tls","quic"]}`),
	}
	if err := s.db.Create(&ib).Error; err != nil {
		return nil, err
	}
	ib.NodeName = node.Name
	return &ib, nil
}

func (s *InboundService) UpdateInbound(ctx context.Context, id uint, in InboundInput) (*model.Inbound, error) {
	if id == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return s.writeAndSync(ctx, id, func(tx *InboundService, ib model.Inbound) (*model.Inbound, error) {
		return tx.updateInbound(ib, in)
	})
}

func (s *InboundService) updateInbound(ib model.Inbound, in InboundInput) (*model.Inbound, error) {
	if in.Protocol == "socks5" {
		in.Protocol = proto.ProtocolSOCKS
	}
	if in.NodeID == 0 {
		in.NodeID = ib.NodeID
	}
	if in.CoreType == "" {
		in.CoreType = ib.CoreType
	}
	if err := validateInboundInput(in); err != nil {
		return nil, err
	}
	if err := prepareSS2022Settings(&in, ib.Settings); err != nil {
		return nil, err
	}

	if in.NodeID != ib.NodeID || in.CoreType != ib.CoreType {
		var core model.NodeCore
		if err := s.db.Where("node_id = ? AND core_type = ? AND installed = ?", in.NodeID, in.CoreType, true).First(&core).Error; err != nil {
			return nil, fmt.Errorf("core %q is not installed on target node", in.CoreType)
		}
	}
	if len(in.Settings) == 0 {
		in.Settings = json.RawMessage(ib.Settings)
	}
	if len(in.StreamSettings) == 0 {
		in.StreamSettings = json.RawMessage(ib.StreamSettings)
	}
	if err := validateInboundInput(in); err != nil {
		return nil, err
	}
	normalizeMieruPort(&in)
	if err := s.checkPortConflicts(in, ib.ID); err != nil {
		return nil, err
	}

	updates := map[string]any{
		"node_id":   in.NodeID,
		"core_type": in.CoreType,
		"port":      in.Port,
		"protocol":  in.Protocol,
	}
	if remark := strings.TrimSpace(in.Remark); remark != "" {
		updates["remark"] = remark
	}
	if in.Enable != nil {
		updates["enable"] = *in.Enable
	}
	if in.SortOrder != nil {
		updates["sort_order"] = *in.SortOrder
	}
	if in.ConnectIPFamily != "" {
		updates["connect_ip_family"] = in.ConnectIPFamily
	}
	if listen := strings.TrimSpace(in.Listen); listen != "" {
		updates["listen"] = listen
	}
	if len(in.Settings) > 0 {
		updates["settings"] = string(in.Settings)
	}
	if len(in.StreamSettings) > 0 {
		updates["stream_settings"] = string(in.StreamSettings)
	}
	if len(in.Sniffing) > 0 {
		updates["sniffing"] = string(in.Sniffing)
	}

	if err := s.db.Model(&model.Inbound{}).Where("id = ?", ib.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := s.db.First(&ib, ib.ID).Error; err != nil {
		return nil, err
	}
	return &ib, nil
}

func (s *InboundService) SetConnectIPFamily(id uint, family string) (*model.Inbound, error) {
	if family != "ipv4" && family != "ipv6" {
		return nil, errors.New("connectIpFamily must be ipv4 or ipv6")
	}
	if err := s.db.Model(&model.Inbound{}).Where("id = ?", id).Update("connect_ip_family", family).Error; err != nil {
		return nil, err
	}
	var ib model.Inbound
	if err := s.db.First(&ib, id).Error; err != nil {
		return nil, err
	}
	return &ib, nil
}

func prepareSS2022Settings(in *InboundInput, previous string) error {
	if in.Protocol != proto.ProtocolShadowsocks || len(in.Settings) == 0 {
		return nil
	}
	var settings map[string]any
	if err := json.Unmarshal(in.Settings, &settings); err != nil || settings == nil {
		return errors.New("invalid Shadowsocks settings")
	}
	method, _ := settings["method"].(string)
	if !strings.HasPrefix(method, "2022-blake3-") {
		return nil
	}
	var old map[string]any
	_ = json.Unmarshal([]byte(previous), &old)
	key, _ := settings["password"].(string)
	if key == "" && old["method"] == method {
		key, _ = old["password"].(string)
	}
	if key == "" {
		n, err := crypto.Shadowsocks2022KeySize(method)
		if err != nil {
			return err
		}
		key, err = crypto.RandomBase64(n)
		if err != nil {
			return err
		}
	}
	if err := crypto.ValidateShadowsocks2022Key(method, key); err != nil {
		return err
	}
	settings["password"] = key
	raw, err := json.Marshal(settings)
	if err == nil {
		in.Settings = raw
	}
	return err
}

func (s *InboundService) ReorderInbounds(orderedIDs []uint) error {
	if len(orderedIDs) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		for idx, id := range orderedIDs {
			if err := tx.Model(&model.Inbound{}).Where("id = ?", id).Update("sort_order", idx*10).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// updateMieruSettingsPortRange rewrites settings.portRange when a Mieru inbound is cloned or moved to a different port.
func updateMieruSettingsPortRange(rawSettings string, newPort int) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(rawSettings), &m); err != nil || m == nil {
		m = make(map[string]any)
	}
	if existing, _ := m["portRange"].(string); strings.TrimSpace(existing) != "" {
		m["portRange"] = fmt.Sprintf("%d-%d", newPort, newPort)
	}
	out, err := json.Marshal(m)
	if err != nil {
		return rawSettings
	}
	return string(out)
}

// Keep a Tsubasa range's width when relocating it. Check the resulting range,
// not the source range, against ports already reserved at the destination.
func relocatedSettings(src model.Inbound, port int) (string, error) {
	if port == src.Port {
		return src.Settings, nil
	}
	switch src.CoreType {
	case proto.CoreMita:
		return updateMieruSettingsPortRange(src.Settings, port), nil
	case proto.CoreTsubasa:
		cfg, err := tsubasa.Parse([]byte(src.Settings))
		if err != nil {
			return "", err
		}
		if err := cfg.ValidatePort(src.Port); err != nil {
			return "", err
		}
		if cfg.PortEnd != 0 {
			cfg.PortEnd += port - src.Port
			if err := cfg.ValidatePort(port); err != nil {
				return "", err
			}
			raw, err := json.Marshal(cfg)
			return string(raw), err
		}
	}
	return src.Settings, nil
}

func (s *InboundService) CloneInbound(ctx context.Context, id uint, req CloneInboundInput) (*model.Inbound, error) {
	if id == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return s.writeAndSync(ctx, id, func(tx *InboundService, src model.Inbound) (*model.Inbound, error) {
		return tx.cloneInbound(src, req)
	})
}

func (s *InboundService) cloneInbound(src model.Inbound, req CloneInboundInput) (*model.Inbound, error) {
	targetNodeID := req.TargetNodeID
	if targetNodeID == 0 {
		targetNodeID = src.NodeID
	}
	port := req.Port
	if port == 0 {
		port = src.Port
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("port must be between 1 and 65535")
	}

	var targetNode model.Node
	if err := s.db.First(&targetNode, targetNodeID).Error; err != nil {
		return nil, fmt.Errorf("target node not found: %w", err)
	}
	var nc model.NodeCore
	if err := s.db.Where("node_id = ? AND core_type = ? AND installed = ?", targetNodeID, src.CoreType, true).First(&nc).Error; err != nil {
		return nil, fmt.Errorf("core %q is not installed on node %q", src.CoreType, targetNode.Name)
	}

	clonedSettings, err := relocatedSettings(src, port)
	if err != nil {
		return nil, err
	}
	checkIn := InboundInput{
		NodeID:         targetNodeID,
		CoreType:       src.CoreType,
		Port:           port,
		Protocol:       src.Protocol,
		Settings:       json.RawMessage(clonedSettings),
		StreamSettings: json.RawMessage(src.StreamSettings),
	}
	if err := s.checkPortConflicts(checkIn, 0); err != nil {
		return nil, err
	}

	remark := strings.TrimSpace(req.Remark)
	if remark == "" {
		if targetNodeID == src.NodeID {
			remark = src.Remark + "-copy"
		} else {
			remark = src.Remark + "-" + targetNode.Name
		}
	}
	enable := src.Enable
	if req.Enable != nil {
		enable = *req.Enable
	}
	copyHosts := true
	if req.CopyHosts != nil {
		copyHosts = *req.CopyHosts
	}

	var maxOrder int
	_ = s.db.Model(&model.Inbound{}).Select("COALESCE(MAX(sort_order), -10)").Scan(&maxOrder).Error
	suffix, _ := crypto.RandomHex(4)
	cloned := model.Inbound{
		NodeID:          targetNodeID,
		CoreType:        src.CoreType,
		Tag:             fmt.Sprintf("ib-%d-%d-%s", targetNodeID, port, suffix),
		Remark:          remark,
		Enable:          enable,
		SortOrder:       maxOrder + 10,
		Listen:          src.Listen,
		ConnectIPFamily: src.ConnectIPFamily,
		Port:            port,
		Protocol:        src.Protocol,
		Settings:        clonedSettings,
		StreamSettings:  src.StreamSettings,
		Sniffing:        src.Sniffing,
	}

	if err := s.db.Create(&cloned).Error; err != nil {
		return nil, err
	}
	if req.CopyClients {
		var links []model.ClientInbound
		if err := s.db.Where("inbound_id = ?", src.ID).Find(&links).Error; err != nil {
			return nil, err
		}
		for _, lk := range links {
			lk.InboundID = cloned.ID
			lk.CreatedAt = 0
			if err := s.db.Create(&lk).Error; err != nil {
				return nil, err
			}
		}
		cloned.ClientCount = len(links)
	}
	if copyHosts {
		var rules []model.InboundHostRule
		if err := s.db.Where("inbound_id = ?", src.ID).Order("sort_order ASC, id ASC").Find(&rules).Error; err != nil {
			return nil, err
		}
		for _, r := range rules {
			r.ID = 0
			r.InboundID = cloned.ID
			r.CreatedAt = 0
			r.UpdatedAt = 0
			if err := s.db.Create(&r).Error; err != nil {
				return nil, err
			}
		}
		cloned.HostRuleCount = len(rules)
	}

	cloned.NodeName = targetNode.Name
	return &cloned, nil
}

func (s *InboundService) MoveInbound(ctx context.Context, id uint, req MoveInboundInput) (*model.Inbound, error) {
	if id == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return s.writeAndSync(ctx, id, func(tx *InboundService, ib model.Inbound) (*model.Inbound, error) {
		return tx.moveInbound(ib, req)
	})
}

func (s *InboundService) moveInbound(ib model.Inbound, req MoveInboundInput) (*model.Inbound, error) {
	if req.TargetNodeID == 0 {
		return nil, errors.New("targetNodeId is required")
	}
	if req.TargetNodeID == ib.NodeID {
		return nil, errors.New("inbound is already on the target node")
	}

	var targetNode model.Node
	if err := s.db.First(&targetNode, req.TargetNodeID).Error; err != nil {
		return nil, fmt.Errorf("target node not found: %w", err)
	}
	var nc model.NodeCore
	if err := s.db.Where("node_id = ? AND core_type = ? AND installed = ?", req.TargetNodeID, ib.CoreType, true).First(&nc).Error; err != nil {
		return nil, fmt.Errorf("core %q is not installed on node %q", ib.CoreType, targetNode.Name)
	}

	nextPort := ib.Port
	if req.Port != 0 {
		nextPort = req.Port
	}
	if nextPort < 1 || nextPort > 65535 {
		return nil, errors.New("port must be between 1 and 65535")
	}

	nextSettings, err := relocatedSettings(ib, nextPort)
	if err != nil {
		return nil, err
	}
	checkIn := InboundInput{
		NodeID:         req.TargetNodeID,
		CoreType:       ib.CoreType,
		Port:           nextPort,
		Protocol:       ib.Protocol,
		Settings:       json.RawMessage(nextSettings),
		StreamSettings: json.RawMessage(ib.StreamSettings),
	}
	if err := s.checkPortConflicts(checkIn, ib.ID); err != nil {
		return nil, err
	}

	updates := map[string]any{
		"node_id":  req.TargetNodeID,
		"port":     nextPort,
		"settings": nextSettings,
	}
	if remark := strings.TrimSpace(req.Remark); remark != "" {
		updates["remark"] = remark
	}
	if err := s.db.Model(&model.Inbound{}).Where("id = ?", ib.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := s.db.First(&ib, ib.ID).Error; err != nil {
		return nil, err
	}
	ib.NodeName = targetNode.Name
	return &ib, nil
}

func (s *InboundService) DeleteInbound(ctx context.Context, id uint) (ConfigSyncResult, error) {
	var ib model.Inbound
	if err := s.db.First(&ib, id).Error; err != nil {
		return ConfigSyncResult{}, err
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("inbound_id = ?", id).Delete(&model.ClientInbound{}).Error; err != nil {
			return err
		}
		if err := tx.Where("inbound_id = ?", id).Delete(&model.InboundHostRule{}).Error; err != nil {
			return err
		}
		if err := tx.Where("inbound_id = ?", id).Delete(&model.RealityWatch{}).Error; err != nil {
			return err
		}
		if err := detachGroupInbounds(tx, []uint{id}); err != nil {
			return err
		}
		return tx.Delete(&model.Inbound{}, id).Error
	})
	if err != nil {
		return ConfigSyncResult{}, err
	}
	return reconcileNodes(ctx, s.db, s.reconcile, []uint{ib.NodeID}), nil
}

func defaultJSONText(raw json.RawMessage, fallback string) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return fallback
	}
	return trimmed
}
