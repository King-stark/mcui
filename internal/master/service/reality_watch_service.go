package service

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

const (
	realityWatchFailLimit = 3
	realityWatchMaxSpares = 10
	realityWatchMaxEvents = 20
)

var DefaultRealityScanCandidates = []string{
	"www.microsoft.com:443",
	"www.apple.com:443",
	"gateway.icloud.com:443",
	"www.amazon.com:443",
	"www.cloudflare.com:443",
	"cdn.jsdelivr.net:443",
	"www.samsung.com:443",
	"www.bing.com:443",
}

type RealityWatchEvent struct {
	At     int64  `json:"at"`
	From   string `json:"from"`
	To     string `json:"to,omitempty"`
	Reason string `json:"reason"`
}

type RealityWatchInput struct {
	Enabled    bool     `json:"enabled"`
	AutoSwitch bool     `json:"autoSwitch"`
	Spares     []string `json:"spares"`
}

type RealityWatchView struct {
	InboundID     uint                        `json:"inboundId"`
	Target        string                      `json:"target"`
	ServerName    string                      `json:"serverName"`
	Enabled       bool                        `json:"enabled"`
	AutoSwitch    bool                        `json:"autoSwitch"`
	Spares        []string                    `json:"spares"`
	FailCount     int                         `json:"failCount"`
	LastOK        bool                        `json:"lastOk"`
	LastLatencyMs int                         `json:"lastLatencyMs"`
	LastReason    string                      `json:"lastReason,omitempty"`
	LastCheckedAt int64                       `json:"lastCheckedAt"`
	Events        []RealityWatchEvent         `json:"events"`
	Probe         *proto.RealityProbeResponse `json:"probe,omitempty"`
}

type RealityWatchService struct {
	db        *gorm.DB
	tunnels   *tunnel.Manager
	reconcile *ReconcileService
	notify    func(eventType, title, body string)
	tickMu    sync.Mutex
}

func NewRealityWatchService(gdb *gorm.DB, tunnels *tunnel.Manager, reconcile *ReconcileService) *RealityWatchService {
	return &RealityWatchService{
		db:        gdb,
		tunnels:   tunnels,
		reconcile: reconcile,
	}
}

func (s *RealityWatchService) SetEventHook(fn func(eventType, title, body string)) {
	s.notify = fn
}

func extractInboundRealityTarget(ib model.Inbound) (target, serverName string, isReality bool) {
	var stream map[string]any
	if err := json.Unmarshal([]byte(ib.StreamSettings), &stream); err != nil || stream == nil {
		return "", "", false
	}
	sec, _ := stream["security"].(string)
	if !strings.EqualFold(strings.TrimSpace(sec), "reality") {
		return "", "", false
	}
	rm, _ := stream["realitySettings"].(map[string]any)
	if rm == nil {
		return "", "", true
	}
	for _, k := range []string{"target", "dest"} {
		if v, ok := rm[k].(string); ok && strings.TrimSpace(v) != "" {
			target = strings.TrimSpace(v)
			break
		}
	}
	if v, ok := rm["serverName"].(string); ok && strings.TrimSpace(v) != "" {
		serverName = strings.TrimSpace(v)
	}
	if serverName == "" {
		if list, ok := rm["serverNames"].([]any); ok && len(list) > 0 {
			if first, ok := list[0].(string); ok && strings.TrimSpace(first) != "" {
				serverName = strings.TrimSpace(first)
			}
		}
	}
	if serverName == "" && target != "" {
		serverName = realityHostFromTarget(target)
	}
	if target == "" && serverName != "" {
		target = net.JoinHostPort(serverName, "443")
	}
	return target, serverName, true
}

func realityHostFromTarget(target string) string {
	t := strings.TrimSpace(target)
	if h, _, err := net.SplitHostPort(t); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(t, "[]")
}

func normalizeRealityTarget(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "", errors.New("empty target")
	}
	if strings.Contains(t, "://") {
		t = strings.TrimPrefix(strings.TrimPrefix(t, "https://"), "http://")
		if idx := strings.IndexByte(t, '/'); idx >= 0 {
			t = t[:idx]
		}
	}
	if h, p, err := net.SplitHostPort(t); err == nil {
		if strings.TrimSpace(h) == "" || strings.TrimSpace(p) == "" {
			return "", fmt.Errorf("invalid target %q", raw)
		}
		return net.JoinHostPort(strings.Trim(h, "[]"), p), nil
	}
	return net.JoinHostPort(strings.Trim(t, "[]"), "443"), nil
}

func normalizeSpares(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		norm, err := normalizeRealityTarget(trimmed)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
		if len(out) >= realityWatchMaxSpares {
			break
		}
	}
	return out, nil
}

func (s *RealityWatchService) toView(ib model.Inbound, row *model.RealityWatch) *RealityWatchView {
	target, sni, _ := extractInboundRealityTarget(ib)
	view := &RealityWatchView{
		InboundID:  ib.ID,
		Target:     target,
		ServerName: sni,
		AutoSwitch: true,
		Spares:     []string{},
		Events:     []RealityWatchEvent{},
	}
	if row != nil {
		view.Enabled = row.Enabled
		view.AutoSwitch = row.AutoSwitch
		view.FailCount = row.FailCount
		view.LastOK = row.LastOK
		view.LastLatencyMs = row.LastLatencyMs
		view.LastReason = row.LastReason
		view.LastCheckedAt = row.LastCheckedAt
		_ = json.Unmarshal([]byte(row.Spares), &view.Spares)
		_ = json.Unmarshal([]byte(row.Events), &view.Events)
		if view.Spares == nil {
			view.Spares = []string{}
		}
		if view.Events == nil {
			view.Events = []RealityWatchEvent{}
		}
	}
	return view
}

func (s *RealityWatchService) ListWatches() (map[uint]RealityWatchView, error) {
	var rows []model.RealityWatch
	if err := s.db.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]RealityWatchView, len(rows))
	for _, r := range rows {
		var ib model.Inbound
		if err := s.db.First(&ib, r.InboundID).Error; err != nil {
			continue
		}
		rc := r
		out[r.InboundID] = *s.toView(ib, &rc)
	}
	return out, nil
}

func (s *RealityWatchService) GetWatch(inboundID uint) (*RealityWatchView, error) {
	var ib model.Inbound
	if err := s.db.First(&ib, inboundID).Error; err != nil {
		return nil, err
	}
	if _, _, ok := extractInboundRealityTarget(ib); !ok {
		return nil, errors.New("inbound is not using REALITY security")
	}
	var row model.RealityWatch
	err := s.db.Where("inbound_id = ?", inboundID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return s.toView(ib, nil), nil
	}
	if err != nil {
		return nil, err
	}
	return s.toView(ib, &row), nil
}

func (s *RealityWatchService) SaveWatch(inboundID uint, in RealityWatchInput) (*RealityWatchView, error) {
	var ib model.Inbound
	if err := s.db.First(&ib, inboundID).Error; err != nil {
		return nil, err
	}
	if _, _, ok := extractInboundRealityTarget(ib); !ok {
		return nil, errors.New("inbound is not using REALITY security")
	}
	spares, err := normalizeSpares(in.Spares)
	if err != nil {
		return nil, err
	}
	sparesJSON, _ := json.Marshal(spares)

	var row model.RealityWatch
	err = s.db.Where("inbound_id = ?", inboundID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = model.RealityWatch{
			InboundID:  inboundID,
			Enabled:    in.Enabled,
			AutoSwitch: in.AutoSwitch,
			Spares:     string(sparesJSON),
			Events:     "[]",
		}
		if cerr := insertFlag(s.db, &row, "auto_switch", watchFlag); cerr != nil {
			return nil, cerr
		}
	} else if err != nil {
		return nil, err
	} else {
		row.Enabled = in.Enabled
		row.AutoSwitch = in.AutoSwitch
		row.Spares = string(sparesJSON)
		if uerr := s.db.Save(&row).Error; uerr != nil {
			return nil, uerr
		}
	}
	return s.toView(ib, &row), nil
}

func (s *RealityWatchService) probeFromNode(ctx context.Context, nodeID uint, target, serverName string) proto.RealityProbeResponse {
	req := proto.RealityProbeRequest{
		Target:     target,
		ServerName: serverName,
		TimeoutMs:  6000,
	}
	if s.tunnels != nil && s.tunnels.IsOnline(nodeID) {
		res, err := s.tunnels.ProbeReality(ctx, nodeID, req)
		if err == nil {
			return res
		}
		// If Agent is older and doesn't expose /v1/probe/reality yet, fall back to Master-side probe.
		if !strings.Contains(err.Error(), "HTTP 404") {
			return proto.RealityProbeResponse{Target: target, ServerName: serverName, OK: false, Error: err.Error()}
		}
	}
	return probeRealityDirectFallback(ctx, target, serverName, 6*time.Second)
}

func probeRealityDirectFallback(ctx context.Context, target, sni string, timeout time.Duration) proto.RealityProbeResponse {
	norm, err := normalizeRealityTarget(target)
	if err != nil {
		return proto.RealityProbeResponse{Target: target, ServerName: sni, Error: err.Error()}
	}
	if sni == "" {
		sni = realityHostFromTarget(norm)
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	conn, err := (&tls.Dialer{
		NetDialer: netutil.NewSafeDialer(timeout, netutil.StrictPolicy()),
		Config:    &tls.Config{ServerName: sni, MinVersion: tls.VersionTLS13, NextProtos: []string{"h2", "http/1.1"}},
	}).DialContext(pctx, "tcp", norm)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return proto.RealityProbeResponse{Target: norm, ServerName: sni, OK: false, LatencyMs: latency, Error: err.Error()}
	}
	defer conn.Close()
	state := conn.(*tls.Conn).ConnectionState()
	res := proto.RealityProbeResponse{
		Target:     norm,
		ServerName: sni,
		OK:         state.Version == tls.VersionTLS13,
		LatencyMs:  latency,
		TLSVersion: "TLS 1.3",
		ALPN:       state.NegotiatedProtocol,
	}
	if len(state.PeerCertificates) > 0 {
		res.CertSubject = state.PeerCertificates[0].Subject.CommonName
		res.CertIssuer = state.PeerCertificates[0].Issuer.CommonName
	}
	return res
}

func (s *RealityWatchService) CheckNow(ctx context.Context, inboundID uint) (*RealityWatchView, error) {
	return s.evaluateInbound(ctx, inboundID, false)
}

func (s *RealityWatchService) RunPeriodicChecks(ctx context.Context) {
	if !s.tickMu.TryLock() {
		return
	}
	defer s.tickMu.Unlock()

	var watches []model.RealityWatch
	if err := s.db.Where("enabled = ?", true).Find(&watches).Error; err != nil {
		return
	}
	for _, w := range watches {
		if ctx.Err() != nil {
			return
		}
		_, _ = s.evaluateInbound(ctx, w.InboundID, true)
	}
}

func (s *RealityWatchService) evaluateInbound(ctx context.Context, inboundID uint, allowAutoSwitch bool) (*RealityWatchView, error) {
	var ib model.Inbound
	if err := s.db.First(&ib, inboundID).Error; err != nil {
		return nil, err
	}
	target, sni, ok := extractInboundRealityTarget(ib)
	if !ok {
		return nil, errors.New("inbound is not using REALITY security")
	}
	if target == "" {
		return nil, errors.New("REALITY inbound has no target configured")
	}

	var row model.RealityWatch
	err := s.db.Where("inbound_id = ?", inboundID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = model.RealityWatch{
			InboundID:  inboundID,
			Enabled:    false,
			AutoSwitch: true,
			Spares:     "[]",
			Events:     "[]",
		}
		_ = s.db.Create(&row).Error
	} else if err != nil {
		return nil, err
	}

	probe := s.probeFromNode(ctx, ib.NodeID, target, sni)
	now := time.Now().UnixMilli()
	row.LastCheckedAt = now
	row.LastOK = probe.OK
	row.LastLatencyMs = probe.LatencyMs
	row.LastReason = probe.Error
	if probe.OK {
		row.FailCount = 0
	} else {
		row.FailCount++
	}

	var events []RealityWatchEvent
	_ = json.Unmarshal([]byte(row.Events), &events)

	if !probe.OK && allowAutoSwitch && row.AutoSwitch && row.FailCount >= realityWatchFailLimit {
		var spares []string
		_ = json.Unmarshal([]byte(row.Spares), &spares)
		switchedTo := ""
		for _, sp := range spares {
			if strings.EqualFold(sp, target) {
				continue
			}
			spHost := realityHostFromTarget(sp)
			spProbe := s.probeFromNode(ctx, ib.NodeID, sp, spHost)
			if spProbe.OK {
				syncErr := s.switchInboundRealityTarget(ctx, &ib, sp, spHost)
				if syncErr == nil || errors.Is(syncErr, errRealitySwitchReconcilePending) {
					switchedTo = sp
					row.FailCount = 0
					row.LastOK = true
					row.LastLatencyMs = spProbe.LatencyMs
					reason := fmt.Sprintf("auto-switched after %d failures: %s", realityWatchFailLimit, probe.Error)
					if errors.Is(syncErr, errRealitySwitchReconcilePending) {
						row.LastReason = "switched; node sync pending"
						reason += " (node sync pending)"
					} else {
						row.LastReason = ""
					}
					events = append([]RealityWatchEvent{{
						At:     now,
						From:   target,
						To:     sp,
						Reason: reason,
					}}, events...)
					if s.notify != nil {
						s.notify("reality_watch", "REALITY 伪装目标自动切换: "+ib.Remark,
							fmt.Sprintf("入站 %s 原目标 %s 连续 %d 次探测失败 (%s)，已自动切换至备用目标 %s (%d ms)。",
								ib.Remark, target, realityWatchFailLimit, probe.Error, sp, spProbe.LatencyMs))
					}
					break
				}
			}
		}
		if switchedTo == "" {
			events = append([]RealityWatchEvent{{
				At:     now,
				From:   target,
				Reason: fmt.Sprintf("no working spare found (%s)", probe.Error),
			}}, events...)
		}
		if len(events) > realityWatchMaxEvents {
			events = events[:realityWatchMaxEvents]
		}
		evJSON, _ := json.Marshal(events)
		row.Events = string(evJSON)
	}

	_ = s.db.Save(&row).Error
	view := s.toView(ib, &row)
	view.Probe = &probe
	return view, nil
}

var errRealitySwitchReconcilePending = errors.New("reconcile pending after REALITY target switch")

func (s *RealityWatchService) switchInboundRealityTarget(ctx context.Context, ib *model.Inbound, newTarget, newSNI string) error {
	var stream map[string]any
	if err := json.Unmarshal([]byte(ib.StreamSettings), &stream); err != nil || stream == nil {
		return errors.New("invalid streamSettings")
	}
	rm, _ := stream["realitySettings"].(map[string]any)
	if rm == nil {
		return errors.New("missing realitySettings")
	}
	rm["dest"] = newTarget
	rm["target"] = newTarget
	rm["serverNames"] = []string{newSNI}
	if _, hasSingle := rm["serverName"]; hasSingle {
		rm["serverName"] = newSNI
	}
	raw, err := json.Marshal(stream)
	if err != nil {
		return err
	}
	if err := s.db.Model(&model.Inbound{}).Where("id = ?", ib.ID).Update("stream_settings", string(raw)).Error; err != nil {
		return err
	}
	ib.StreamSettings = string(raw)
	if s.reconcile != nil {
		if err := s.reconcile.ReconcileNode(ctx, ib.NodeID); err != nil {
			_ = s.db.Model(&model.Node{}).Where("id = ?", ib.NodeID).Update("config_dirty", true).Error
			return fmt.Errorf("%w: %v", errRealitySwitchReconcilePending, err)
		}
	} else {
		_ = s.db.Model(&model.Node{}).Where("id = ?", ib.NodeID).Update("config_dirty", true).Error
		return errRealitySwitchReconcilePending
	}
	return nil
}

func (s *RealityWatchService) ScanTargets(ctx context.Context, nodeID uint, targets []string) ([]proto.RealityProbeResponse, error) {
	if len(targets) == 0 {
		targets = DefaultRealityScanCandidates
	}
	normed, err := normalizeSpares(targets)
	if err != nil {
		return nil, err
	}
	results := make([]proto.RealityProbeResponse, len(normed))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, t := range normed {
		wg.Add(1)
		go func(idx int, target string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = s.probeFromNode(ctx, nodeID, target, realityHostFromTarget(target))
		}(i, t)
	}
	wg.Wait()
	return results, nil
}
