package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/hurried9326/mcui/internal/agent/core"
	"github.com/hurried9326/mcui/pkg/proto"
)

type hopRule struct {
	ports string
	port  int
}

type persistedHopRule struct {
	Ports string `json:"ports"`
	Port  int    `json:"port"`
}

const (
	defaultPortHopNFTTable      = "mcui_hysteria_hop"
	defaultPortHopIPTablesChain = "MCUI_HYSTERIA_HOP"
	defaultAgentDataDir         = "/var/lib/mcui-agent"
)

func portHopFirewallNames(statePath string) (nftTable, iptablesChain string) {
	trimmed := strings.TrimSpace(statePath)
	if trimmed == "" {
		return defaultPortHopNFTTable, defaultPortHopIPTablesChain
	}
	dataDir := filepath.Clean(filepath.Dir(trimmed))
	if dataDir == defaultAgentDataDir {
		return defaultPortHopNFTTable, defaultPortHopIPTablesChain
	}
	sum := sha256.Sum256([]byte(dataDir))
	suffix := hex.EncodeToString(sum[:4])
	return defaultPortHopNFTTable + "_" + suffix, defaultPortHopIPTablesChain + "_" + strings.ToUpper(suffix)
}

// PortHopManager coordinates host NAT port-hopping rules across proxy cores
// and persists desired rules so Agent restarts restore them automatically.
type PortHopManager struct {
	mu            sync.Mutex
	statePath     string
	nftTable      string
	iptablesChain string
	desired       map[proto.CoreType][]hopRule
	active        map[proto.CoreType]bool
	applyFn       func(context.Context, []hopRule) error
}

func NewPortHopManager(statePath string) *PortHopManager {
	nftTable, iptablesChain := portHopFirewallNames(statePath)
	m := &PortHopManager{
		statePath:     statePath,
		nftTable:      nftTable,
		iptablesChain: iptablesChain,
		desired:       make(map[proto.CoreType][]hopRule),
		active:        make(map[proto.CoreType]bool),
	}
	m.applyFn = m.applyPlatform
	return m
}

func (m *PortHopManager) effectiveNFTTable() string {
	if m.nftTable != "" {
		return m.nftTable
	}
	return defaultPortHopNFTTable
}

func (m *PortHopManager) effectiveIPTablesChain() string {
	if m.iptablesChain != "" {
		return m.iptablesChain
	}
	return defaultPortHopIPTablesChain
}

func newPortHopManager() *PortHopManager {
	return NewPortHopManager("")
}

func (m *PortHopManager) sync(ctx context.Context, coreType proto.CoreType, spec proto.DesiredCoreSpec) error {
	rules, err := hopRulesForSpec(spec)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	nextDesired := cloneHopMap(m.desired)
	nextActive := cloneBoolMap(m.active)
	if len(rules) == 0 {
		delete(nextDesired, coreType)
		delete(nextActive, coreType)
	} else {
		nextDesired[coreType] = rules
		nextActive[coreType] = true
	}

	combined, err := combineHopRules(activeHopMap(nextDesired, nextActive))
	if err != nil {
		return err
	}
	if len(combined) == 0 && len(activeHopMap(m.desired, m.active)) == 0 {
		_ = m.apply(ctx, combined)
		m.desired = nextDesired
		m.active = nextActive
		if err := m.persistLocked(); err != nil {
			slog.Warn("persist port-hop state failed", "err", err)
		}
		return nil
	}
	if err := m.apply(ctx, combined); err != nil {
		return err
	}
	m.desired = nextDesired
	m.active = nextActive
	if err := m.persistLocked(); err != nil {
		slog.Warn("persist port-hop state failed", "err", err)
	}
	return nil
}

// SetCoreRunning toggles whether a core's persisted port-hopping rules are active on the host firewall.
func (m *PortHopManager) SetCoreRunning(ctx context.Context, coreType proto.CoreType, running bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.desired[coreType]) == 0 {
		delete(m.active, coreType)
		return nil
	}
	nextActive := cloneBoolMap(m.active)
	if running {
		nextActive[coreType] = true
	} else {
		delete(nextActive, coreType)
	}
	combined, err := combineHopRules(activeHopMap(m.desired, nextActive))
	if err != nil {
		return err
	}
	if err := m.apply(ctx, combined); err != nil {
		return err
	}
	m.active = nextActive
	return nil
}

// ClearCore removes a core's persisted and active port-hopping rules (e.g. on uninstall).
func (m *PortHopManager) ClearCore(ctx context.Context, coreType proto.CoreType) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.desired[coreType]) == 0 && !m.active[coreType] {
		return nil
	}
	nextDesired := cloneHopMap(m.desired)
	nextActive := cloneBoolMap(m.active)
	delete(nextDesired, coreType)
	delete(nextActive, coreType)
	combined, err := combineHopRules(activeHopMap(nextDesired, nextActive))
	if err != nil {
		return err
	}
	if err := m.apply(ctx, combined); err != nil {
		return err
	}
	m.desired = nextDesired
	m.active = nextActive
	return m.persistLocked()
}

// ClearActive removes all active firewall NAT rules on graceful shutdown while keeping LKG persistence.
func (m *PortHopManager) ClearActive(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.active) == 0 {
		return nil
	}
	if err := m.apply(ctx, nil); err != nil {
		return err
	}
	m.active = make(map[proto.CoreType]bool)
	return nil
}

// Restore loads persisted port-hopping rules and applies rules for cores that are currently running.
func (m *PortHopManager) Restore(ctx context.Context, cores *core.Manager) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.loadLocked(); err != nil {
		return err
	}
	nextActive := make(map[proto.CoreType]bool)
	for ct, rules := range m.desired {
		if len(rules) == 0 {
			continue
		}
		if cores == nil {
			nextActive[ct] = true
			continue
		}
		drv, err := cores.Get(ct)
		if err == nil && drv.Status().State == proto.CoreRunning {
			nextActive[ct] = true
		}
	}
	combined, err := combineHopRules(activeHopMap(m.desired, nextActive))
	if err != nil {
		return err
	}
	if len(combined) == 0 {
		m.active = nextActive
		return nil
	}
	if err := m.apply(ctx, combined); err != nil {
		return err
	}
	m.active = nextActive
	return nil
}

func (m *PortHopManager) persistLocked() error {
	if strings.TrimSpace(m.statePath) == "" {
		return nil
	}
	dir := filepath.Dir(m.statePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(toPersistedHopMap(m.desired), "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".port-hops-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, m.statePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (m *PortHopManager) loadLocked() error {
	if strings.TrimSpace(m.statePath) == "" {
		return nil
	}
	raw, err := os.ReadFile(m.statePath)
	if errors.Is(err, os.ErrNotExist) {
		m.desired = make(map[proto.CoreType][]hopRule)
		return nil
	}
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		m.desired = make(map[proto.CoreType][]hopRule)
		return nil
	}
	var loaded map[proto.CoreType][]persistedHopRule
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	m.desired = fromPersistedHopMap(loaded)
	return nil
}

func toPersistedHopMap(src map[proto.CoreType][]hopRule) map[proto.CoreType][]persistedHopRule {
	out := make(map[proto.CoreType][]persistedHopRule, len(src))
	for ct, rules := range src {
		items := make([]persistedHopRule, len(rules))
		for i, r := range rules {
			items[i] = persistedHopRule{Ports: r.ports, Port: r.port}
		}
		out[ct] = items
	}
	return out
}

func fromPersistedHopMap(src map[proto.CoreType][]persistedHopRule) map[proto.CoreType][]hopRule {
	out := make(map[proto.CoreType][]hopRule, len(src))
	for ct, items := range src {
		rules := make([]hopRule, len(items))
		for i, item := range items {
			rules[i] = hopRule{ports: item.Ports, port: item.Port}
		}
		out[ct] = rules
	}
	return out
}

func cloneHopMap(src map[proto.CoreType][]hopRule) map[proto.CoreType][]hopRule {
	out := make(map[proto.CoreType][]hopRule, len(src))
	for k, v := range src {
		cp := make([]hopRule, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}

func cloneBoolMap(src map[proto.CoreType]bool) map[proto.CoreType]bool {
	out := make(map[proto.CoreType]bool, len(src))
	for k, v := range src {
		if v {
			out[k] = true
		}
	}
	return out
}

func activeHopMap(desired map[proto.CoreType][]hopRule, active map[proto.CoreType]bool) map[proto.CoreType][]hopRule {
	out := make(map[proto.CoreType][]hopRule, len(active))
	for ct, on := range active {
		if on && len(desired[ct]) > 0 {
			out[ct] = desired[ct]
		}
	}
	return out
}

const maxHopRuleSegments = 64

func hopRulesForSpec(spec proto.DesiredCoreSpec) ([]hopRule, error) {
	var rules []hopRule
	for _, inbound := range spec.Inbounds {
		if inbound.Protocol != proto.ProtocolHysteria2 || len(inbound.Settings) == 0 {
			continue
		}
		var settings map[string]any
		if err := json.Unmarshal(inbound.Settings, &settings); err != nil {
			return nil, fmt.Errorf("hysteria2 inbound %q has invalid settings: %w", inbound.Tag, err)
		}
		managed, _ := settings["manageHopPorts"].(bool)
		if !managed {
			continue
		}
		ports, _ := settings["hopPorts"].(string)
		if strings.TrimSpace(ports) == "" {
			return nil, fmt.Errorf("hysteria2 inbound %q requires hopPorts when firewall management is enabled", inbound.Tag)
		}
		if inbound.Port < 1 || inbound.Port > 65535 {
			return nil, fmt.Errorf("hysteria2 inbound %q has an invalid listening port", inbound.Tag)
		}
		for _, portRange := range strings.Split(ports, ",") {
			if len(rules) >= maxHopRuleSegments {
				return nil, fmt.Errorf("hysteria2 hopPorts exceeds maximum %d segments", maxHopRuleSegments)
			}
			normalized, err := normalizeHopPortRange(strings.TrimSpace(portRange))
			if err != nil {
				return nil, fmt.Errorf("hysteria2 inbound %q hopPorts: %w", inbound.Tag, err)
			}
			rules = append(rules, hopRule{ports: normalized, port: inbound.Port})
		}
	}
	return rules, nil
}

func normalizeHopPortRange(value string) (string, error) {
	parts := strings.Split(value, "-")
	if len(parts) < 1 || len(parts) > 2 {
		return "", errors.New("expected comma-separated ports or ranges")
	}
	start, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || start < 1 || start > 65535 {
		return "", errors.New("port must be between 1 and 65535")
	}
	end := start
	if len(parts) == 2 {
		end, err = strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || end < start || end > 65535 {
			return "", errors.New("port range end must be between its start and 65535")
		}
	}
	if start == end {
		return strconv.Itoa(start), nil
	}
	return fmt.Sprintf("%d-%d", start, end), nil
}

func iptablesPortRange(canonical string) string {
	return strings.ReplaceAll(canonical, "-", ":")
}

type hopInterval struct {
	start int
	end   int
	port  int
}

func parseHopRuleInterval(rule hopRule) (hopInterval, error) {
	parts := strings.Split(rule.ports, "-")
	if len(parts) < 1 || len(parts) > 2 {
		return hopInterval{}, fmt.Errorf("invalid hop port range %q", rule.ports)
	}
	start, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || start < 1 || start > 65535 {
		return hopInterval{}, fmt.Errorf("invalid hop port %q", rule.ports)
	}
	end := start
	if len(parts) == 2 {
		end, err = strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || end < start || end > 65535 {
			return hopInterval{}, fmt.Errorf("invalid hop port range %q", rule.ports)
		}
	}
	return hopInterval{start: start, end: end, port: rule.port}, nil
}

func formatHopInterval(iv hopInterval) hopRule {
	if iv.start == iv.end {
		return hopRule{ports: strconv.Itoa(iv.start), port: iv.port}
	}
	return hopRule{ports: fmt.Sprintf("%d-%d", iv.start, iv.end), port: iv.port}
}

func combineHopRules(byCore map[proto.CoreType][]hopRule) ([]hopRule, error) {
	var intervals []hopInterval
	for _, coreRules := range byCore {
		for _, rule := range coreRules {
			if len(intervals) >= maxHopRuleSegments {
				return nil, fmt.Errorf("total Hysteria 2 hopPort segments exceed maximum %d", maxHopRuleSegments)
			}
			iv, err := parseHopRuleInterval(rule)
			if err != nil {
				return nil, err
			}
			intervals = append(intervals, iv)
		}
	}
	if len(intervals) == 0 {
		return nil, nil
	}
	sort.Slice(intervals, func(i, j int) bool {
		if intervals[i].start != intervals[j].start {
			return intervals[i].start < intervals[j].start
		}
		if intervals[i].end != intervals[j].end {
			return intervals[i].end < intervals[j].end
		}
		return intervals[i].port < intervals[j].port
	})
	merged := []hopInterval{intervals[0]}
	for _, cur := range intervals[1:] {
		last := &merged[len(merged)-1]
		if cur.start <= last.end {
			if cur.port != last.port {
				return nil, fmt.Errorf("managed Hysteria 2 port %d maps to multiple listener ports", cur.start)
			}
			if cur.end > last.end {
				last.end = cur.end
			}
			continue
		}
		if cur.start == last.end+1 && cur.port == last.port {
			last.end = cur.end
			continue
		}
		merged = append(merged, cur)
	}
	rules := make([]hopRule, 0, len(merged))
	for _, iv := range merged {
		rules = append(rules, formatHopInterval(iv))
	}
	return rules, nil
}

func (m *PortHopManager) apply(ctx context.Context, rules []hopRule) error {
	if m.applyFn != nil {
		return m.applyFn(ctx, rules)
	}
	return m.applyPlatform(ctx, rules)
}

func (m *PortHopManager) applyPlatform(ctx context.Context, rules []hopRule) error {
	if runtime.GOOS != "linux" {
		if len(rules) == 0 {
			return nil
		}
		return errors.New("automatic Hysteria 2 port forwarding requires Linux")
	}
	if len(rules) == 0 {
		var errs []string
		if _, err := exec.LookPath("nft"); err == nil {
			if err := m.applyNFT(ctx, nil); err != nil {
				errs = append(errs, err.Error())
			}
		}
		if _, err := exec.LookPath("iptables"); err == nil {
			if err := m.applyIPTablesWithBinary(ctx, "iptables", nil); err != nil {
				errs = append(errs, err.Error())
			}
		}
		if _, err := exec.LookPath("ip6tables"); err == nil {
			if err := m.applyIPTablesWithBinary(ctx, "ip6tables", nil); err != nil {
				errs = append(errs, err.Error())
			}
		}
		if len(errs) > 0 {
			return errors.New(strings.Join(errs, "; "))
		}
		return nil
	}
	if _, err := exec.LookPath("nft"); err == nil {
		if err := m.applyNFT(ctx, rules); err == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("iptables"); err == nil {
		if err := m.applyIPTablesWithBinary(ctx, "iptables", rules); err != nil {
			return fmt.Errorf("apply Hysteria 2 forwarding with iptables: %w", err)
		}
		if _, err := exec.LookPath("ip6tables"); err == nil {
			if exec.CommandContext(ctx, "ip6tables", "-t", "nat", "-L", "-n").Run() == nil {
				if err6 := m.applyIPTablesWithBinary(ctx, "ip6tables", rules); err6 != nil {
					slog.Warn("failed to apply Hysteria 2 IPv6 port-hop rules via ip6tables", "err", err6)
				}
			}
		}
		return nil
	}
	return errors.New("automatic Hysteria 2 port forwarding requires nft or iptables")
}

func (m *PortHopManager) applyNFT(ctx context.Context, rules []hopRule) error {
	table := m.effectiveNFTTable()
	if len(rules) == 0 {
		if err := exec.CommandContext(ctx, "nft", "delete", "table", "inet", table).Run(); err != nil {
			return nil
		}
		return nil
	}
	if err := exec.CommandContext(ctx, "nft", "list", "chain", "inet", table, "prerouting").Run(); err != nil {
		if err := exec.CommandContext(ctx, "nft", "add", "table", "inet", table).Run(); err != nil {
			return err
		}
		if err := exec.CommandContext(ctx, "nft", "add", "chain", "inet", table, "prerouting", "{", "type", "nat", "hook", "prerouting", "priority", "dstnat", ";", "policy", "accept", ";", "}").Run(); err != nil {
			return err
		}
	}
	var script strings.Builder
	script.WriteString(fmt.Sprintf("flush chain inet %s prerouting\n", table))
	for _, rule := range rules {
		script.WriteString(fmt.Sprintf("add rule inet %s prerouting udp dport %s redirect to :%d\n", table, rule.ports, rule.port))
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script.String())
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nft apply failed: %s: %w", strings.TrimSpace(string(output)), err)
	}
	return nil
}

func (m *PortHopManager) applyIPTables(ctx context.Context, rules []hopRule) error {
	return m.applyIPTablesWithBinary(ctx, "iptables", rules)
}

func (m *PortHopManager) applyIPTablesWithBinary(ctx context.Context, bin string, rules []hopRule) error {
	table := m.effectiveIPTablesChain()
	if len(rules) == 0 {
		if err := exec.CommandContext(ctx, bin, "-t", "nat", "-F", table).Run(); err != nil {
			return nil
		}
		_ = exec.CommandContext(ctx, bin, "-t", "nat", "-D", "PREROUTING", "-j", table).Run()
		return exec.CommandContext(ctx, bin, "-t", "nat", "-X", table).Run()
	}
	if err := exec.CommandContext(ctx, bin, "-t", "nat", "-S", table).Run(); err != nil {
		if err := exec.CommandContext(ctx, bin, "-t", "nat", "-N", table).Run(); err != nil {
			return err
		}
	}
	if err := exec.CommandContext(ctx, bin, "-t", "nat", "-C", "PREROUTING", "-j", table).Run(); err != nil {
		if err := exec.CommandContext(ctx, bin, "-t", "nat", "-I", "PREROUTING", "1", "-j", table).Run(); err != nil {
			return err
		}
	}
	if err := exec.CommandContext(ctx, bin, "-t", "nat", "-F", table).Run(); err != nil {
		return err
	}
	for _, rule := range rules {
		dport := iptablesPortRange(rule.ports)
		if err := exec.CommandContext(ctx, bin, "-t", "nat", "-A", table, "-p", "udp", "--dport", dport, "-j", "REDIRECT", "--to-ports", strconv.Itoa(rule.port)).Run(); err != nil {
			return err
		}
	}
	return nil
}
