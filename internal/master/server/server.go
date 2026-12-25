package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/master/dist"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

const sessionCookieName = "mcui_session"

type Config struct {
	BinDir         string
	DataDir        string
	BasePath       string
	SubPath        string
	TrustedProxies []string
	DockerNetwork  *DockerNetwork
}

type Server struct {
	authSvc          *service.AuthService
	nodeSvc          *service.NodeService
	coreSvc          *service.CoreService
	inboundSvc       *service.InboundService
	clientSvc        *service.ClientService
	xrayCfgSvc       *service.XrayConfigService
	singboxCfgSvc    *service.SingboxConfigService
	reconcileSvc     *service.ReconcileService
	agentUpdateSvc   *service.AgentUpdateService
	acmeSvc          *service.ACMEService
	statsSvc         *service.StatsService
	backupSvc        *service.BackupService
	notifySvc        *service.NotifyService
	tgBotSvc         *service.TelegramBotService
	auditSvc         *service.AuditService
	hostRuleSvc      *service.HostRuleService
	realityWatchSvc  *service.RealityWatchService
	outboundProbeSvc *service.OutboundProbeService
	apiTokenSvc      *service.APITokenService
	ldapSvc          *service.LDAPService
	subSvc           *sub.Service
	tunnels          *tunnel.Manager
	wsHub            *hub.Hub
	cfg              Config
	trustedProxies   []netip.Prefix
	loginMu          sync.Mutex
	loginLimits      map[string]loginWindow
	agentRateMu      sync.Mutex
	agentRateLimits  map[string]loginWindow
	subRateMu        sync.Mutex
	subRateLimits    map[string]loginWindow
	secWriteMu       sync.Mutex
	secMu            sync.RWMutex
	secCfg           service.SecuritySettings
	offlineMu        sync.Mutex
	offlineNodes     map[uint]*nodeOfflineState
	loginIPMu        sync.Mutex
	lastLoginIPs     map[uint]string
}

type nodeOfflineState struct {
	timer    *time.Timer
	gen      uint64
	notified bool
}

func New(
	gdb *gorm.DB,
	tunnels *tunnel.Manager,
	wsHub *hub.Hub,
	cfg Config,
) (*Server, error) {
	trustedProxies, err := parseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.BasePath) != "" {
		normBase, berr := service.NormalizePanelBasePath(cfg.BasePath)
		if berr != nil {
			return nil, berr
		}
		cfg.BasePath = normBase
	}
	if strings.TrimSpace(cfg.SubPath) != "" {
		normSub, serr := service.NormalizeSubPath(cfg.SubPath)
		if serr != nil {
			return nil, serr
		}
		cfg.SubPath = normSub
	}
	authSvc, err := service.NewAuthService(gdb)
	if err != nil {
		return nil, err
	}
	reconcileSvc := service.NewReconcileService(gdb, tunnels)
	nodeSvc := service.NewNodeService(gdb, tunnels, wsHub)
	cacheDir := filepath.Join(os.TempDir(), "mcui-agent-cache")
	if strings.TrimSpace(cfg.DataDir) != "" {
		cacheDir = filepath.Join(cfg.DataDir, "agent-cache")
	} else if strings.TrimSpace(cfg.BinDir) != "" {
		cacheDir = filepath.Join(cfg.BinDir, ".cache")
	}
	agentUpdateSvc := service.NewAgentUpdateService(gdb, tunnels, wsHub, cacheDir)
	nodeSvc.SetEnrichHook(agentUpdateSvc.EnrichNode)
	coreSvc := service.NewCoreService(gdb, tunnels)
	inboundSvc := service.NewInboundService(gdb, reconcileSvc)
	clientSvc := service.NewClientService(gdb, reconcileSvc)
	xrayCfgSvc := service.NewXrayConfigService(gdb, reconcileSvc)
	singboxCfgSvc := service.NewSingboxConfigService(gdb, reconcileSvc)
	subSvc := sub.NewService(gdb)
	acmeDataDir := cfg.DataDir
	if strings.TrimSpace(acmeDataDir) == "" {
		acmeDataDir = cfg.BinDir
	}
	acmeSvc, err := service.NewACMEService(gdb, tunnels, acmeDataDir)
	if err != nil {
		return nil, err
	}
	statsSvc := service.NewStatsService(gdb)
	backupSvc := service.NewBackupService(gdb, acmeDataDir)
	notifySvc := service.NewNotifyService(gdb)
	auditSvc := service.NewAuditService(gdb)
	hostRuleSvc := service.NewHostRuleService(gdb)
	realityWatchSvc := service.NewRealityWatchService(gdb, tunnels, reconcileSvc)
	realityWatchSvc.SetEventHook(notifySvc.Notify)
	outboundProbeSvc := service.NewOutboundProbeService(tunnels, xrayCfgSvc, singboxCfgSvc)
	apiTokenSvc := service.NewAPITokenService(gdb)
	ldapSvc := service.NewLDAPService(gdb, clientSvc, reconcileSvc)
	secCfg, err := auditSvc.GetSecuritySettings()
	if err != nil {
		return nil, fmt.Errorf("load security settings: %w", err)
	}
	effectiveBase := cfg.BasePath
	if effectiveBase == "" {
		effectiveBase = secCfg.PanelBasePath
	}
	effectiveSub := cfg.SubPath
	if effectiveSub == "" {
		effectiveSub = secCfg.SubPath
	}
	if effectiveSub == "" {
		effectiveSub = service.DefaultSubPath
	}
	if service.PathsConflict(effectiveBase, effectiveSub) {
		return nil, errors.New("base-path conflicts with sub-path")
	}
	nodeSvc.SetEventHook(notifySvc.Notify)
	acmeSvc.SetEventHook(notifySvc.Notify)

	s := &Server{
		authSvc:          authSvc,
		nodeSvc:          nodeSvc,
		coreSvc:          coreSvc,
		inboundSvc:       inboundSvc,
		clientSvc:        clientSvc,
		xrayCfgSvc:       xrayCfgSvc,
		singboxCfgSvc:    singboxCfgSvc,
		reconcileSvc:     reconcileSvc,
		agentUpdateSvc:   agentUpdateSvc,
		acmeSvc:          acmeSvc,
		statsSvc:         statsSvc,
		backupSvc:        backupSvc,
		notifySvc:        notifySvc,
		auditSvc:         auditSvc,
		hostRuleSvc:      hostRuleSvc,
		realityWatchSvc:  realityWatchSvc,
		outboundProbeSvc: outboundProbeSvc,
		apiTokenSvc:      apiTokenSvc,
		ldapSvc:          ldapSvc,
		subSvc:           subSvc,
		tunnels:          tunnels,
		wsHub:            wsHub,
		cfg:              cfg,
		trustedProxies:   trustedProxies,
		secCfg:           secCfg,
		offlineNodes:     make(map[uint]*nodeOfflineState),
		lastLoginIPs:     make(map[uint]string),
	}
	s.tgBotSvc = service.NewTelegramBotService(notifySvc, nodeSvc, coreSvc, clientSvc, func() string {
		return s.getCachedSecuritySettings().SubBaseURL
	}, s.effectiveSubPath)
	s.tgBotSvc.SetAuditService(auditSvc)

	if tunnels != nil {
		tunnels.SetBinaryHandler(func(rw http.ResponseWriter, req *http.Request, _ uint) {
			version := strings.TrimSpace(req.URL.Query().Get("version"))
			arch := strings.TrimSpace(req.URL.Query().Get("arch"))
			if version == "" || (arch != "amd64" && arch != "arm64") {
				http.NotFound(rw, req)
				return
			}
			f, size, err := agentUpdateSvc.OpenCachedBinary(version, arch)
			if err != nil {
				http.NotFound(rw, req)
				return
			}
			defer f.Close()
			rw.Header().Set("Content-Type", "application/octet-stream")
			rw.Header().Set("Content-Length", strconv.FormatInt(size, 10))
			_, _ = io.Copy(rw, f)
		})
		tunnels.SetHooks(
			func(nodeID uint, rep proto.AgentReport) {
				agentUpdateSvc.RecordReport(nodeID, rep)
				depletedNodes, err := nodeSvc.HandleAgentReport(nodeID, rep)
				if err != nil {
					return
				}
				// Reconcile when a core just finished installing or when a client depleted quota.
				for _, cs := range rep.Cores {
					if cs.Installed && cs.ConfigHash == "" {
						go func(nid uint) {
							ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
							defer cancel()
							_ = reconcileSvc.ReconcileNode(ctx, nid)
						}(nodeID)
						break
					}
				}
				for _, dnID := range depletedNodes {
					go func(nid uint) {
						ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer cancel()
						_ = reconcileSvc.ReconcileNode(ctx, nid)
					}(dnID)
				}
			},
			s.handleTunnelConnected,
			s.handleTunnelClosed,
		)
	}

	return s, nil
}

func (s *Server) handleTunnelConnected(nodeID uint) {
	var nodeName string
	if n, err := s.nodeSvc.GetNode(nodeID); err == nil {
		nodeName = n.Name
		if s.wsHub != nil {
			s.wsHub.Broadcast("node.online", n)
		}
	}
	s.offlineMu.Lock()
	st := s.offlineNodes[nodeID]
	var wasNotified bool
	if st != nil {
		if st.timer != nil {
			st.timer.Stop()
			st.timer = nil
		}
		st.gen++
		wasNotified = st.notified
		delete(s.offlineNodes, nodeID)
	}
	s.offlineMu.Unlock()
	if wasNotified {
		if nodeName == "" {
			nodeName = fmt.Sprintf("Node #%d", nodeID)
		}
		s.notifySvc.Notify("node_offline", "节点恢复上线: "+nodeName, fmt.Sprintf("节点 %s 已重新建立隧道连接。", nodeName))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = s.reconcileSvc.ReconcileNode(ctx, nodeID)
}

func (s *Server) handleTunnelClosed(nodeID uint) {
	var nodeName string
	if n, err := s.nodeSvc.GetNode(nodeID); err == nil {
		nodeName = n.Name
		if s.wsHub != nil {
			s.wsHub.Broadcast("node.offline", n)
		}
	}
	s.scheduleNodeOfflineAlert(nodeID, nodeName, s.notifySvc.GetNodeOfflineGraceDuration())
}

func (s *Server) scheduleNodeOfflineAlert(nodeID uint, nodeName string, grace time.Duration) {
	s.offlineMu.Lock()
	st := s.offlineNodes[nodeID]
	if st == nil {
		st = &nodeOfflineState{}
		s.offlineNodes[nodeID] = st
	}
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	st.gen++
	gen := st.gen
	if st.notified {
		s.offlineMu.Unlock()
		return
	}
	if grace <= 0 {
		st.notified = true
		s.offlineMu.Unlock()
		if nodeName == "" {
			nodeName = fmt.Sprintf("Node #%d", nodeID)
		}
		s.notifySvc.Notify("node_offline", "节点离线告警: "+nodeName, fmt.Sprintf("节点 %s 隧道连接已断开，请检查网络或 Agent 状态。", nodeName))
		return
	}
	st.timer = time.AfterFunc(grace, func() {
		s.fireNodeOfflineAlert(nodeID, gen, grace)
	})
	s.offlineMu.Unlock()
}

func (s *Server) fireNodeOfflineAlert(nodeID uint, gen uint64, grace time.Duration) {
	s.offlineMu.Lock()
	st := s.offlineNodes[nodeID]
	if st == nil || st.gen != gen || st.notified {
		s.offlineMu.Unlock()
		return
	}
	s.offlineMu.Unlock()

	if s.tunnels != nil && s.tunnels.IsOnline(nodeID) {
		return
	}
	n, err := s.nodeSvc.GetNode(nodeID)
	if err != nil {
		s.offlineMu.Lock()
		if cur := s.offlineNodes[nodeID]; cur != nil && cur.gen == gen {
			delete(s.offlineNodes, nodeID)
		}
		s.offlineMu.Unlock()
		return
	}

	s.offlineMu.Lock()
	st = s.offlineNodes[nodeID]
	if st == nil || st.gen != gen || st.notified {
		s.offlineMu.Unlock()
		return
	}
	if s.tunnels != nil && s.tunnels.IsOnline(nodeID) {
		s.offlineMu.Unlock()
		return
	}
	st.timer = nil
	st.notified = true
	s.offlineMu.Unlock()

	nodeName := n.Name
	if nodeName == "" {
		nodeName = fmt.Sprintf("Node #%d", nodeID)
	}
	s.notifySvc.Notify(
		"node_offline",
		"节点离线告警: "+nodeName,
		fmt.Sprintf("节点 %s 隧道连接已断开超过 %s，请检查网络或 Agent 状态。", nodeName, formatOfflineGrace(grace)),
	)
}

func formatOfflineGrace(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%d 秒", int(d/time.Second))
	}
	return d.String()
}

func (s *Server) clearNodeOfflineState(nodeID uint) {
	s.offlineMu.Lock()
	if st := s.offlineNodes[nodeID]; st != nil {
		if st.timer != nil {
			st.timer.Stop()
			st.timer = nil
		}
		st.gen++
		delete(s.offlineNodes, nodeID)
	}
	s.offlineMu.Unlock()
}

func (s *Server) clearAllOfflineTimers() {
	s.offlineMu.Lock()
	for id, st := range s.offlineNodes {
		if st != nil {
			if st.timer != nil {
				st.timer.Stop()
				st.timer = nil
			}
			st.gen++
		}
		delete(s.offlineNodes, id)
	}
	s.offlineMu.Unlock()
}

func (s *Server) CoreService() *service.CoreService               { return s.coreSvc }
func (s *Server) ReconcileService() *service.ReconcileService     { return s.reconcileSvc }
func (s *Server) AgentUpdateService() *service.AgentUpdateService { return s.agentUpdateSvc }

func (s *Server) StartBackgroundLoop(ctx context.Context) {
	go func() {
		<-ctx.Done()
		s.clearAllOfflineTimers()
	}()
	s.agentUpdateSvc.TriggerBackgroundRefresh()
	go s.notifySvc.RunAssetAlerts(ctx)
	go s.acmeSvc.RenewDue(ctx)
	if s.tgBotSvc != nil {
		go s.tgBotSvc.Run(ctx)
	}
	renewTicker := time.NewTicker(6 * time.Hour)
	go func() {
		defer renewTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-renewTicker.C:
				s.acmeSvc.RenewDue(ctx)
				if err := s.statsSvc.PrunePerformance(time.Now()); err != nil {
					slog.Error("prune performance history", "err", err)
				}
				_ = s.statsSvc.PruneOldStats(90)
				s.auditSvc.PruneOldLogs(90)
			}
		}
	}()
	opsTicker := time.NewTicker(1 * time.Minute)
	go func() {
		defer opsTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-opsTicker.C:
				if _, err := s.clientSvc.ResetDueClients(time.Now()); err != nil {
					slog.Error("reset due clients", "err", err)
				}
				onlineMap := make(map[uint]bool)
				if s.tunnels != nil {
					if nodes, err := s.nodeSvc.ListNodes(); err == nil {
						for _, n := range nodes {
							if n.Online {
								onlineMap[n.ID] = true
							}
						}
					}
				}
				if err := s.statsSvc.RecordUptimeSample(time.Now(), onlineMap); err != nil {
					slog.Error("record uptime sample", "err", err)
				}
				go s.backupSvc.RunScheduledIfDue(ctx)
				go s.ldapSvc.RunScheduledIfDue(ctx)
			}
		}
	}()
	realityTicker := time.NewTicker(10 * time.Minute)
	go func() {
		defer realityTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-realityTicker.C:
				s.realityWatchSvc.RunPeriodicChecks(ctx)
			}
		}
	}()
	ticker := time.NewTicker(10 * time.Second)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.clientSvc.DisableExpired(time.Now().UnixMilli()); err != nil {
					slog.Error("disable expired clients", "err", err)
				}
				s.reconcileSvc.ReconcileAllDirty(ctx)
				s.agentUpdateSvc.RefreshIfStale(ctx)
			}
		}
	}()
}

func (s *Server) getCachedSecuritySettings() service.SecuritySettings {
	s.secMu.RLock()
	defer s.secMu.RUnlock()
	return s.secCfg
}

// Serialize settings writes and reloads so an older save cannot reinstate a
// revoked proxy after a newer save. Readers need no database lock.
func (s *Server) syncSecuritySettings(load func() (service.SecuritySettings, error)) (service.SecuritySettings, error) {
	s.secWriteMu.Lock()
	defer s.secWriteMu.Unlock()
	cfg, err := load()
	if err != nil {
		return service.SecuritySettings{}, err
	}
	s.secMu.Lock()
	s.secCfg = cfg
	s.secMu.Unlock()
	return cfg, nil
}

func (s *Server) effectiveBasePath() string {
	if s.cfg.BasePath != "" {
		return s.cfg.BasePath
	}
	return s.getCachedSecuritySettings().PanelBasePath
}

func (s *Server) effectiveSubPath() string {
	if s.cfg.SubPath != "" {
		return s.cfg.SubPath
	}
	if p := s.getCachedSecuritySettings().SubPath; p != "" {
		return p
	}
	return service.DefaultSubPath
}

func (s *Server) isSubscriptionEndpointPath(p string) bool {
	sp := s.effectiveSubPath()
	return p == sp || strings.HasPrefix(p, sp+"/")
}

func (s *Server) matchSubscriptionPath(p string) (string, bool) {
	sp := s.effectiveSubPath()
	prefix := sp + "/"
	if !strings.HasPrefix(p, prefix) {
		return "", false
	}
	subID := strings.TrimPrefix(p, prefix)
	if subID == "" || subID == "p/" || strings.Contains(strings.TrimPrefix(subID, "p/"), "/") {
		return "", false
	}
	return subID, true
}

// SubscriptionHandler returns an HTTP handler that serves only end-user subscription URLs.
// Useful when exposing subscriptions on a dedicated domain or port separate from the admin panel.
func (s *Server) SubscriptionHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if s.isHTTPS(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		subID, ok := s.matchSubscriptionPath(r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		s.serveSubscription(w, r, subID)
	})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public: Agent bootstrap script, binary download, enrollment, tunnel, healthz, and ACME HTTP-01 challenge
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /install-agent.sh", s.handleInstallScript)
	mux.HandleFunc("GET /dl/{artifact}", s.handleDownloadAgentBinary)
	mux.HandleFunc("POST /api/agent/enroll", s.handleAgentEnroll)
	mux.HandleFunc("GET /api/agent/tunnel", s.handleAgentTunnel)
	mux.HandleFunc("GET /.well-known/acme-challenge/{token}", s.handleACMEHTTPChallenge)

	// Public Auth endpoints
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)

	// Protected Admin / Scoped API endpoints
	mux.HandleFunc("GET /api/auth/me", s.requireScope(service.TokenScopeMonitor, s.handleMe))
	mux.HandleFunc("POST /api/auth/password", s.requireSessionOnly(s.handleChangePassword))
	mux.HandleFunc("POST /api/auth/totp/setup", s.requireSessionOnly(s.handleTOTPSetup))
	mux.HandleFunc("POST /api/auth/totp/enable", s.requireSessionOnly(s.handleTOTPEnable))
	mux.HandleFunc("POST /api/auth/totp/disable", s.requireSessionOnly(s.handleTOTPDisable))
	mux.HandleFunc("GET /api/audit-logs", s.requireScope(service.TokenScopeReadonly, s.handleListAuditLogs))
	mux.HandleFunc("GET /api/sub-logs", s.requireScope(service.TokenScopeReadonly, s.handleListAllSubLogs))
	mux.HandleFunc("GET /api/openapi.json", s.requireScope(service.TokenScopeReadonly, s.handleOpenAPISpec))
	mux.HandleFunc("GET /api/tokens", s.requireAdmin(s.handleListAPITokens))
	mux.HandleFunc("POST /api/tokens", s.requireAdmin(s.handleCreateAPIToken))
	mux.HandleFunc("PATCH /api/tokens/{id}", s.requireAdmin(s.handleToggleAPIToken))
	mux.HandleFunc("DELETE /api/tokens/{id}", s.requireAdmin(s.handleDeleteAPIToken))
	mux.HandleFunc("GET /api/settings/public-status", s.requireAdmin(s.handleGetStatusSettings))
	mux.HandleFunc("PUT /api/settings/public-status", s.requireAdmin(s.handleSetStatusSettings))
	mux.HandleFunc("GET /api/settings/ldap", s.requireAdmin(s.handleGetLDAPSettings))
	mux.HandleFunc("PUT /api/settings/ldap", s.requireAdmin(s.handleUpdateLDAPSettings))
	mux.HandleFunc("POST /api/settings/ldap/test", s.requireAdmin(s.handleTestLDAP))
	mux.HandleFunc("POST /api/settings/ldap/sync", s.requireAdmin(s.handleSyncLDAPNow))
	mux.HandleFunc("GET /api/settings/agent-update", s.requireScope(service.TokenScopeReadonly, s.handleGetAgentUpdateSettings))
	mux.HandleFunc("PUT /api/settings/agent-update", s.requireAdmin(s.handleUpdateAgentUpdateSettings))
	mux.HandleFunc("GET /api/settings/security", s.requireScope(service.TokenScopeReadonly, s.handleGetSecuritySettings))
	mux.HandleFunc("PUT /api/settings/security", s.requireAdmin(s.handleUpdateSecuritySettings))
	mux.HandleFunc("GET /api/settings/notifications", s.requireAdmin(s.handleGetNotificationSettings))
	mux.HandleFunc("PUT /api/settings/notifications", s.requireAdmin(s.handleUpdateNotificationSettings))
	mux.HandleFunc("POST /api/settings/notifications/test", s.requireAdmin(s.handleTestNotification))
	mux.HandleFunc("POST /api/backup/export", s.requireSessionOnly(s.handleExportBackup))
	mux.HandleFunc("POST /api/backup/restore", s.requireSessionOnly(s.handleRestoreBackup))
	mux.HandleFunc("GET /api/backup/settings", s.requireAdmin(s.handleGetBackupSettings))
	mux.HandleFunc("PUT /api/backup/settings", s.requireSessionOnly(s.handleUpdateBackupSettings))
	mux.HandleFunc("POST /api/backup/run", s.requireAdmin(s.handleRunBackupNow))
	mux.HandleFunc("POST /api/migration/3x-ui", s.requireAdmin(s.handleImport3xUI))
	mux.HandleFunc("GET /api/cloudflare-credentials", s.requireAdmin(s.handleListCloudflareCredentials))
	mux.HandleFunc("POST /api/cloudflare-credentials", s.requireAdmin(s.handleSaveCloudflareCredential))
	mux.HandleFunc("PUT /api/cloudflare-credentials/{id}", s.requireAdmin(s.handleSaveCloudflareCredential))
	mux.HandleFunc("DELETE /api/cloudflare-credentials/{id}", s.requireAdmin(s.handleDeleteCloudflareCredential))
	mux.HandleFunc("GET /api/certificates", s.requireScope(service.TokenScopeReadonly, s.handleListManagedCertificates))
	mux.HandleFunc("POST /api/certificates", s.requireAdmin(s.handleCreateManagedCertificate))
	mux.HandleFunc("POST /api/certificates/{id}/renew", s.requireAdmin(s.handleRenewManagedCertificate))
	mux.HandleFunc("POST /api/certificates/{id}/deploy", s.requireAdmin(s.handleDeployManagedCertificate))
	mux.HandleFunc("DELETE /api/certificates/{id}", s.requireAdmin(s.handleDeleteManagedCertificate))
	mux.HandleFunc("GET /api/ws", s.requireScope(service.TokenScopeMonitor, func(w http.ResponseWriter, r *http.Request, _ *model.User) {
		if s.wsHub != nil {
			s.wsHub.ServeWS(w, r)
		}
	}))

	mux.HandleFunc("GET /api/overview", s.requireScope(service.TokenScopeMonitor, s.handleOverview))
	mux.HandleFunc("GET /api/overview/tasks", s.requireScope(service.TokenScopeReadonly, s.handleOverviewTasks))
	mux.HandleFunc("GET /api/overview/analytics", s.requireScope(service.TokenScopeMonitor, s.handleOverviewAnalytics))

	// Nodes & Remote Core Lifecycle
	mux.HandleFunc("GET /api/nodes", s.requireScope(service.TokenScopeMonitor, s.handleListNodes))
	mux.HandleFunc("POST /api/nodes", s.requireAdmin(s.handleCreateNode))
	mux.HandleFunc("GET /api/node-assets", s.requireScope(service.TokenScopeReadonly, s.handleNodeAssets))
	mux.HandleFunc("PUT /api/nodes/{id}/asset", s.requireAdmin(s.handleSaveNodeAsset))
	mux.HandleFunc("GET /api/nodes/{id}/performance", s.requireScope(service.TokenScopeMonitor, s.handleNodePerformance))
	mux.HandleFunc("PUT /api/settings/performance", s.requireAdmin(s.handleSetPerformanceRetention))
	mux.HandleFunc("GET /api/nodes/{id}", s.requireScope(service.TokenScopeMonitor, s.handleGetNode))
	mux.HandleFunc("PUT /api/nodes/{id}", s.requireAdmin(s.handleUpdateNode))
	mux.HandleFunc("PATCH /api/nodes/{id}/agent-service", s.requireAdmin(s.handleSetNodeAgentService))
	mux.HandleFunc("DELETE /api/nodes/{id}", s.requireAdmin(s.handleDeleteNode))
	mux.HandleFunc("POST /api/nodes/{id}/enroll-token", s.requireAdmin(s.handleRotateEnrollToken))
	mux.HandleFunc("POST /api/nodes/{id}/reconcile", s.requireAdmin(s.handleReconcileNode))
	mux.HandleFunc("POST /api/nodes/agent/batch-update", s.requireAdmin(s.handleBatchUpdateAgents))
	mux.HandleFunc("POST /api/nodes/{id}/agent/update", s.requireAdmin(s.handleUpdateNodeAgent))
	mux.HandleFunc("POST /api/nodes/{id}/probe-outbounds", s.requireAdmin(s.handleProbeNodeOutbounds))
	mux.HandleFunc("GET /api/nodes/{id}/xray-config", s.requireScope(service.TokenScopeReadonly, s.handleGetNodeXrayConfig))
	mux.HandleFunc("PUT /api/nodes/{id}/xray-config", s.requireAdmin(s.handleUpdateNodeXrayConfig))
	mux.HandleFunc("DELETE /api/nodes/{id}/xray-config", s.requireAdmin(s.handleResetNodeXrayConfig))
	mux.HandleFunc("GET /api/nodes/{id}/singbox-config", s.requireScope(service.TokenScopeReadonly, s.handleGetNodeSingboxConfig))
	mux.HandleFunc("PUT /api/nodes/{id}/singbox-config", s.requireAdmin(s.handleUpdateNodeSingboxConfig))
	mux.HandleFunc("DELETE /api/nodes/{id}/singbox-config", s.requireAdmin(s.handleResetNodeSingboxConfig))

	mux.HandleFunc("GET /api/cores/{coreType}/versions", s.requireScope(service.TokenScopeReadonly, s.handleListCoreVersions))
	mux.HandleFunc("POST /api/nodes/{id}/cores/install", s.requireAdmin(s.handleInstallNodeCore))
	mux.HandleFunc("POST /api/nodes/{id}/cores/uninstall", s.requireAdmin(s.handleUninstallNodeCore))
	mux.HandleFunc("POST /api/nodes/{id}/cores/action", s.requireAdmin(s.handleNodeCoreAction))
	mux.HandleFunc("GET /api/nodes/{id}/cores/{coreType}/logs", s.requireScope(service.TokenScopeReadonly, s.handleNodeCoreLogs))

	// Inbounds, Host Rules & Reality Watch helpers
	mux.HandleFunc("GET /api/inbounds", s.requireScope(service.TokenScopeReadonly, s.handleListInbounds))
	mux.HandleFunc("POST /api/inbounds", s.requireAdmin(s.handleCreateInbound))
	mux.HandleFunc("PUT /api/inbounds/reorder", s.requireAdmin(s.handleReorderInbounds))
	mux.HandleFunc("PUT /api/inbounds/{id}", s.requireAdmin(s.handleUpdateInbound))
	mux.HandleFunc("PATCH /api/inbounds/{id}/connect-ip-family", s.requireAdmin(s.handleSetInboundConnectIPFamily))
	mux.HandleFunc("POST /api/inbounds/{id}/clone", s.requireAdmin(s.handleCloneInbound))
	mux.HandleFunc("POST /api/inbounds/{id}/move", s.requireAdmin(s.handleMoveInbound))
	mux.HandleFunc("DELETE /api/inbounds/{id}", s.requireAdmin(s.handleDeleteInbound))
	mux.HandleFunc("GET /api/inbounds/{id}/host-rules", s.requireScope(service.TokenScopeReadonly, s.handleListHostRules))
	mux.HandleFunc("POST /api/inbounds/{id}/host-rules", s.requireAdmin(s.handleCreateHostRule))
	mux.HandleFunc("PUT /api/inbounds/{id}/host-rules/reorder", s.requireAdmin(s.handleReorderHostRules))
	mux.HandleFunc("PUT /api/host-rules/{id}", s.requireAdmin(s.handleUpdateHostRule))
	mux.HandleFunc("DELETE /api/host-rules/{id}", s.requireAdmin(s.handleDeleteHostRule))
	mux.HandleFunc("GET /api/reality-watches", s.requireScope(service.TokenScopeReadonly, s.handleListRealityWatches))
	mux.HandleFunc("GET /api/inbounds/{id}/reality-watch", s.requireScope(service.TokenScopeReadonly, s.handleGetRealityWatch))
	mux.HandleFunc("PUT /api/inbounds/{id}/reality-watch", s.requireAdmin(s.handleSaveRealityWatch))
	mux.HandleFunc("POST /api/inbounds/{id}/reality-watch/check", s.requireAdmin(s.handleCheckRealityWatch))
	mux.HandleFunc("POST /api/xray/reality-scan", s.requireAdmin(s.handleScanRealityTargets))
	mux.HandleFunc("POST /api/xray/reality-keys", s.requireAdmin(s.handleGenerateRealityKeys))
	mux.HandleFunc("POST /api/xray/vless-encryption", s.requireAdmin(s.handleGenerateVLESSEncryption))
	mux.HandleFunc("POST /api/xray/shadowsocks-2022-key", s.requireAdmin(s.handleGenerateSS2022Key))

	// Central Clients (multi-node inbound bindings)
	mux.HandleFunc("GET /api/clients", s.requireScope(service.TokenScopeReadonly, s.handleListClients))
	mux.HandleFunc("POST /api/clients", s.requireAdmin(s.handleCreateClient))
	mux.HandleFunc("PUT /api/clients/{id}", s.requireAdmin(s.handleUpdateClient))
	mux.HandleFunc("DELETE /api/clients/{id}", s.requireAdmin(s.handleDeleteClient))
	mux.HandleFunc("POST /api/clients/{id}/reset-traffic", s.requireAdmin(s.handleResetClientTraffic))
	mux.HandleFunc("POST /api/clients/{id}/reset-sub-id", s.requireAdmin(s.handleResetClientSubID))
	mux.HandleFunc("GET /api/clients/{id}/traffic", s.requireScope(service.TokenScopeReadonly, s.handleClientTraffic))
	mux.HandleFunc("GET /api/clients/{id}/sub-logs", s.requireScope(service.TokenScopeReadonly, s.handleListClientSubLogs))
	mux.HandleFunc("GET /api/clients/{id}/links", s.requireAdmin(s.handleGetClientLinks))

	s.registerSubscriptionCatalog(mux)

	// Embedded SPA fallback
	mux.Handle("/", s.spaHandler())

	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if s.isHTTPS(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		if subID, ok := s.matchSubscriptionPath(r.URL.Path); ok {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
				return
			}
			s.serveSubscription(w, r, subID)
			return
		}

		// The standalone page is not served under the private panel base path.
		if (r.URL.Path == "/status" || r.URL.Path == "/status/") && s.statusPathAvailable() {
			s.servePublicStatus(w, r)
			return
		}

		// Apply optional custom panel base path while keeping public machine endpoints at root.
		if bp := s.effectiveBasePath(); bp != "" && !s.isPublicRootEndpoint(r.URL.Path) {
			if r.URL.Path == bp || strings.HasPrefix(r.URL.Path, bp+"/") {
				r2 := r.Clone(r.Context())
				stripped := strings.TrimPrefix(r.URL.Path, bp)
				if stripped == "" {
					stripped = "/"
				}
				r2.URL.Path = stripped
				if r2.URL.RawPath != "" {
					if r2.URL.RawPath == bp || strings.HasPrefix(r2.URL.RawPath, bp+"/") {
						rawStripped := strings.TrimPrefix(r2.URL.RawPath, bp)
						if rawStripped == "" {
							rawStripped = "/"
						}
						r2.URL.RawPath = rawStripped
					} else {
						r2.URL.RawPath = ""
					}
				}
				r = r2
			} else {
				http.NotFound(w, r)
				return
			}
		}

		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Method != http.MethodHead {
			isUpload := r.URL.Path == "/api/backup/restore" || r.URL.Path == "/api/migration/3x-ui"
			if isUpload {
				r.Body = http.MaxBytesReader(w, r.Body, 128<<20)
				if r.ContentLength != 0 {
					mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
					if err != nil || mediaType != "multipart/form-data" {
						writeJSON(w, http.StatusUnsupportedMediaType, proto.APIEnvelope[any]{Msg: "Content-Type must be multipart/form-data"})
						return
					}
				}
			} else {
				r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
				if r.ContentLength != 0 {
					mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
					if err != nil || mediaType != "application/json" {
						writeJSON(w, http.StatusUnsupportedMediaType, proto.APIEnvelope[any]{Msg: "Content-Type must be application/json"})
						return
					}
				}
			}
		}
		mux.ServeHTTP(w, r)
	}))
}

func (s *Server) isPublicRootEndpoint(p string) bool {
	return p == "/healthz" ||
		p == "/install-agent.sh" ||
		strings.HasPrefix(p, "/dl/") ||
		p == "/api/agent/enroll" ||
		p == "/api/agent/tunnel" ||
		s.isSubscriptionEndpointPath(p) ||
		strings.HasPrefix(p, "/.well-known/acme-challenge/")
}

type adminHandler func(w http.ResponseWriter, r *http.Request, user *model.User)

func extractSessionToken(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return ""
}

func (s *Server) requireAdmin(next adminHandler) http.HandlerFunc {
	return s.requireScope(service.TokenScopeAdmin, next)
}

func (s *Server) requireSessionOnly(next adminHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := extractSessionToken(r)
		if tok == "" {
			writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[any]{Msg: "authentication required"})
			return
		}
		if service.IsAPITokenFormat(tok) {
			writeJSON(w, http.StatusForbidden, proto.APIEnvelope[any]{Msg: "interactive admin session required for this operation"})
			return
		}
		user, err := s.authSvc.VerifySession(tok)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[any]{Msg: err.Error()})
			return
		}
		next(w, r, user)
	}
}

func (s *Server) requireScope(requiredScope string, next adminHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := extractSessionToken(r)
		if tok == "" {
			writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[any]{Msg: "authentication required"})
			return
		}
		if service.IsAPITokenFormat(tok) {
			apiTok, err := s.apiTokenSvc.Verify(tok, s.clientIP(r))
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[any]{Msg: err.Error()})
				return
			}
			if !service.ScopeSatisfies(apiTok.Scope, requiredScope) {
				writeJSON(w, http.StatusForbidden, proto.APIEnvelope[any]{
					Msg: fmt.Sprintf("API token scope %q does not satisfy required scope %q", apiTok.Scope, requiredScope),
				})
				return
			}
			r = r.WithContext(withTokenScope(r.Context(), apiTok.Scope))
			next(w, r, &model.User{Username: "token:" + apiTok.Name})
			return
		}
		user, err := s.authSvc.VerifySession(tok)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[any]{Msg: err.Error()})
			return
		}
		next(w, r, user)
	}
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totpCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	clientIP := s.clientIP(r)
	now := time.Now()
	if !s.allowLoginAttempt(clientIP, body.Username, now) {
		s.auditSvc.Record(body.Username, clientIP, "auth.login", body.Username, "rate limited", false)
		s.notifySvc.Notify("login_alert", "面板登录异常告警", fmt.Sprintf("IP %s 尝试登录账号 %q 触发频率限制。", clientIP, body.Username))
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, proto.APIEnvelope[any]{Msg: "too many login attempts; retry in one minute"})
		return
	}
	tok, user, err := s.authSvc.LoginWithTOTP(body.Username, body.Password, body.TOTPCode)
	if err != nil {
		if errors.Is(err, service.ErrTOTPRequired) {
			s.recordLoginFailure(clientIP, body.Username, time.Now())
			writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[map[string]any]{
				Msg: err.Error(),
				Obj: map[string]any{"totpRequired": true},
			})
			return
		}
		s.recordLoginFailure(clientIP, body.Username, time.Now())
		s.auditSvc.Record(body.Username, clientIP, "auth.login", body.Username, err.Error(), false)
		writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.clearLoginFailures(clientIP, body.Username)
	s.auditSvc.Record(user.Username, clientIP, "auth.login", user.Username, "login succeeded", true)
	s.loginIPMu.Lock()
	prevIP := s.lastLoginIPs[user.ID]
	s.lastLoginIPs[user.ID] = clientIP
	s.loginIPMu.Unlock()
	if prevIP != "" && prevIP != clientIP {
		s.notifySvc.Notify("login_alert", "面板异地/新 IP 登录提醒", fmt.Sprintf("管理员 %s 从新 IP %s 登录成功（上次登录 IP: %s）。", user.Username, clientIP, prevIP))
	}
	s.setSessionCookie(w, r, tok, 7*24*3600)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]any]{
		Success: true,
		Obj: map[string]any{
			"token": tok,
			"user":  user,
		},
	})
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, tok string, maxAge int) {
	cookiePath := "/"
	if bp := s.effectiveBasePath(); bp != "" {
		cookiePath = bp
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    tok,
		Path:     cookiePath,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
		MaxAge:   maxAge,
	})
}

func (s *Server) refreshSessionCookie(w http.ResponseWriter, r *http.Request, userID uint) {
	if tok, err := s.authSvc.IssueSessionForUser(userID); err == nil && tok != "" {
		s.setSessionCookie(w, r, tok, 7*24*3600)
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if tok := extractSessionToken(r); tok != "" {
		if user, err := s.authSvc.VerifySession(tok); err == nil {
			_ = s.authSvc.RevokeSessions(user.ID)
			s.auditSvc.Record(user.Username, s.clientIP(r), "auth.logout", user.Username, "session revoked", true)
		}
	}
	cookiePath := "/"
	if bp := s.effectiveBasePath(); bp != "" {
		cookiePath = bp
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     cookiePath,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true})
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, user *model.User) {
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.User]{Success: true, Obj: user})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, user *model.User) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewUsername     string `json:"newUsername"`
		NewPassword     string `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if err := s.authSvc.ChangeCredentials(user.ID, body.CurrentPassword, body.NewUsername, body.NewPassword); err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "auth.change_password", user.Username, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "auth.change_password", body.NewUsername, "credentials updated", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Msg: "credentials updated; please sign in again"})
}

func (s *Server) handleGetAgentUpdateSettings(w http.ResponseWriter, r *http.Request, _ *model.User) {
	refresh := r.URL.Query().Get("refresh") == "1"
	settings, err := s.agentUpdateSvc.GetSettings(r.Context(), refresh)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.AgentUpdateSettings]{
		Success: true,
		Obj:     settings,
	})
}

func (s *Server) handleUpdateAgentUpdateSettings(w http.ResponseWriter, r *http.Request, user *model.User) {
	var body struct {
		CheckDev bool `json:"agentUpdateCheckDev"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	settings, err := s.agentUpdateSvc.UpdateSettings(r.Context(), body.CheckDev)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "settings.agent_update", "agent-update", err.Error(), false)
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "settings.agent_update", "agent-update", fmt.Sprintf("checkDev=%v", settings.CheckDev), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.AgentUpdateSettings]{
		Success: true,
		Obj:     settings,
	})
}

func (s *Server) handleBatchUpdateAgents(w http.ResponseWriter, r *http.Request, user *model.User) {
	var body struct {
		NodeIDs       []uint `json:"nodeIds"`
		TargetVersion string `json:"targetVersion"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	batch, err := s.agentUpdateSvc.TriggerBatchUpdate(r.Context(), body.NodeIDs, body.TargetVersion)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.agent_batch_update", "nodes", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.agent_batch_update", batch.ID,
		fmt.Sprintf("target=%s accepted=%v skipped=%v", batch.TargetVersion, batch.Accepted, batch.Skipped), len(batch.Accepted) > 0)
	writeJSON(w, http.StatusAccepted, proto.APIEnvelope[*service.AgentBatchUpdate]{Success: true, Obj: batch})
}

func (s *Server) handleUpdateNodeAgent(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	node, err := s.agentUpdateSvc.TriggerNodeUpdate(r.Context(), id, r.URL.Query().Get("targetVersion"))
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.agent_update", fmt.Sprintf("node#%d", id), err.Error(), false)
		status := http.StatusBadRequest
		if errors.Is(err, gorm.ErrRecordNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.agent_update", node.Name, fmt.Sprintf("nodeId=%d target=%s", node.ID, node.LatestAgentVersion), true)
	writeJSON(w, http.StatusAccepted, proto.APIEnvelope[*model.Node]{
		Success: true,
		Msg:     "agent update started",
		Obj:     node,
	})
}

func (s *Server) handleOverview(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	nodes, _ := s.nodeSvc.ListNodes()
	inbounds, _ := s.inboundSvc.ListInbounds(0)
	clients, _ := s.clientSvc.ListClients()

	var onlineNodes, installedCores, runningCores int
	var netUpRate, netDownRate uint64
	for _, n := range nodes {
		if n.Online {
			onlineNodes++
			netUpRate += n.NetUpRate
			netDownRate += n.NetDownRate
		}
		for _, c := range n.Cores {
			if c.Installed {
				installedCores++
			}
			if c.State == proto.CoreRunning {
				runningCores++
			}
		}
	}

	var totalUp, totalDown int64
	var activeClients int
	for _, cl := range clients {
		totalUp += cl.Up
		totalDown += cl.Down
		if cl.Enable {
			activeClients++
		}
	}

	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]any]{
		Success: true,
		Obj: map[string]any{
			"totalNodes":     len(nodes),
			"onlineNodes":    onlineNodes,
			"installedCores": installedCores,
			"runningCores":   runningCores,
			"totalInbounds":  len(inbounds),
			"totalClients":   len(clients),
			"activeClients":  activeClients,
			"netUpRate":      netUpRate,
			"netDownRate":    netDownRate,
			"totalTrafficUp": totalUp,
			"totalTrafficDn": totalDown,
		},
	})
}

func (s *Server) handleAgentTunnel(w http.ResponseWriter, r *http.Request) {
	if !s.allowAgentRequest("tunnel:"+s.clientIP(r), 30, time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, proto.APIEnvelope[any]{Msg: "too many agent tunnel connection attempts"})
		return
	}
	node, err := s.nodeSvc.AuthenticateNodeToken(r.Header.Get("Authorization"))
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if err := s.tunnels.AcceptWebSocket(w, r, node.ID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleAgentEnroll(w http.ResponseWriter, r *http.Request) {
	if !s.allowAgentRequest("enroll:"+s.clientIP(r), 20, time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, proto.APIEnvelope[any]{Msg: "too many agent enrollment attempts"})
		return
	}
	var req proto.EnrollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	resp, err := s.nodeSvc.Enroll(req)
	if err != nil {
		writeJSON(w, http.StatusForbidden, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[proto.EnrollResponse]{Success: true, Obj: *resp})
}

func (s *Server) handleListNodes(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	nodes, err := s.nodeSvc.ListNodes()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*[]model.Node]{Success: true, Obj: &nodes})
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request, user *model.User) {
	var in service.CreateNodeInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	created, err := s.nodeSvc.CreateNode(in)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.create", in.Name, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.create", created.Node.Name, fmt.Sprintf("nodeId=%d", created.Node.ID), true)
	writeJSON(w, http.StatusCreated, proto.APIEnvelope[*service.NodeWithEnroll]{Success: true, Obj: created})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	node, err := s.nodeSvc.GetNode(id)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Node]{Success: true, Obj: node})
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var in service.UpdateNodeInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	node, err := s.nodeSvc.UpdateNode(id, in)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.update", fmt.Sprintf("node#%d", id), err.Error(), false)
		s.writeNodeMutationErr(w, id, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.update", node.Name, fmt.Sprintf("nodeId=%d", node.ID), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Node]{Success: true, Obj: node})
}

func (s *Server) handleSetNodeAgentService(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		AgentService         *string `json:"agentService"`
		ExpectedAgentService *string `json:"expectedAgentService,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if in.AgentService == nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "agentService is required"})
		return
	}
	node, err := s.nodeSvc.SetAgentService(id, *in.AgentService, in.ExpectedAgentService)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.agent_service", fmt.Sprintf("node#%d", id), err.Error(), false)
		s.writeNodeMutationErr(w, id, err)
		return
	}
	svcLabel := node.AgentService
	if svcLabel == "" {
		svcLabel = service.DefaultAgentService
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.agent_service", node.Name, fmt.Sprintf("nodeId=%d service=%s", node.ID, svcLabel), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Node]{Success: true, Obj: node})
}

func (s *Server) writeNodeMutationErr(w http.ResponseWriter, nodeID uint, err error) {
	if errors.Is(err, service.ErrAgentServiceConflict) {
		latest, getErr := s.nodeSvc.GetNode(nodeID)
		if getErr == nil {
			writeJSON(w, http.StatusConflict, proto.APIEnvelope[*model.Node]{Msg: err.Error(), Obj: latest})
			return
		}
		writeJSON(w, http.StatusConflict, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeGormErr(w, err)
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.nodeSvc.DeleteNode(id); err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.delete", fmt.Sprintf("node#%d", id), err.Error(), false)
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.clearNodeOfflineState(id)
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.delete", fmt.Sprintf("node#%d", id), "node deleted", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true})
}

func (s *Server) handleRotateEnrollToken(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	tok, err := s.nodeSvc.RotateEnrollToken(id, 0)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.rotate_enroll_token", fmt.Sprintf("node#%d", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.rotate_enroll_token", fmt.Sprintf("node#%d", id), "enroll token rotated", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]string]{
		Success: true,
		Obj:     map[string]string{"enrollToken": tok},
	})
}

func (s *Server) handleReconcileNode(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.reconcileSvc.ReconcileNode(r.Context(), id); err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "node.reconcile", fmt.Sprintf("node#%d", id), err.Error(), false)
		writeJSON(w, http.StatusBadGateway, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.reconcile", fmt.Sprintf("node#%d", id), "reconciled", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true})
}

func (s *Server) handleGetNodeXrayConfig(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	cfg, err := s.xrayCfgSvc.GetNodeConfig(id)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	if isRestrictedTokenRequest(r) {
		cfg = redactXrayConfigForReadonly(cfg)
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.NodeXrayConfigView]{Success: true, Obj: cfg})
}

func (s *Server) handleUpdateNodeXrayConfig(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var in service.NodeXrayConfigInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	cfg, err := s.xrayCfgSvc.UpdateNodeConfig(r.Context(), id, in)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "routing.update", fmt.Sprintf("node#%d/xray", id), "xray routing/outbound updated", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.NodeXrayConfigView]{Success: true, Obj: cfg})
}

func (s *Server) handleResetNodeXrayConfig(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	cfg, err := s.xrayCfgSvc.ResetNodeConfig(r.Context(), id)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "routing.reset", fmt.Sprintf("node#%d/xray", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "routing.reset", fmt.Sprintf("node#%d/xray", id), "xray routing/outbound reset", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.NodeXrayConfigView]{Success: true, Obj: cfg})
}

func (s *Server) handleGetNodeSingboxConfig(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	cfg, err := s.singboxCfgSvc.GetNodeConfig(id)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	if isRestrictedTokenRequest(r) {
		cfg = redactSingboxConfigForReadonly(cfg)
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.SingboxConfigView]{Success: true, Obj: cfg})
}

func (s *Server) handleUpdateNodeSingboxConfig(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var in service.SingboxConfigInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	cfg, err := s.singboxCfgSvc.UpdateNodeConfig(r.Context(), id, in)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "routing.update", fmt.Sprintf("node#%d/sing-box", id), "sing-box routing/outbound updated", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.SingboxConfigView]{Success: true, Obj: cfg})
}

func (s *Server) handleResetNodeSingboxConfig(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	cfg, err := s.singboxCfgSvc.ResetNodeConfig(r.Context(), id)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "routing.reset", fmt.Sprintf("node#%d/sing-box", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "routing.reset", fmt.Sprintf("node#%d/sing-box", id), "sing-box routing/outbound reset", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.SingboxConfigView]{Success: true, Obj: cfg})
}

func (s *Server) handleListCoreVersions(w http.ResponseWriter, r *http.Request, _ *model.User) {
	ct := proto.CoreType(r.PathValue("coreType"))
	refresh := r.URL.Query().Get("refresh") == "1"
	var vers []string
	var err error
	if ct == proto.CoreSingbox && r.URL.Query().Get("source") == "official" {
		vers, err = s.coreSvc.ListOfficialSingboxVersions(r.Context(), refresh)
	} else {
		vers, err = s.coreSvc.ListAvailableVersions(r.Context(), ct, refresh)
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[[]string]{Success: true, Obj: vers})
}

func (s *Server) handleInstallNodeCore(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var in service.InstallNodeCoreInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if in.ArchiveURL != "" || in.SHA256 != "" {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "archiveUrl and sha256 overrides are not supported; select an official core version"})
		return
	}
	st, err := s.coreSvc.InstallOnNode(r.Context(), id, in)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "core.install", fmt.Sprintf("node#%d/%s", id, in.CoreType), err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "core.install", fmt.Sprintf("node#%d/%s", id, in.CoreType), "version="+in.Version, true)
	writeJSON(w, http.StatusAccepted, proto.APIEnvelope[proto.CoreStatus]{Success: true, Obj: st})
}

func (s *Server) handleUninstallNodeCore(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		CoreType proto.CoreType `json:"coreType"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if body.CoreType == "" {
		body.CoreType = proto.CoreXray
	}
	st, err := s.coreSvc.UninstallOnNode(r.Context(), id, body.CoreType)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "core.uninstall", fmt.Sprintf("node#%d/%s", id, body.CoreType), err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "core.uninstall", fmt.Sprintf("node#%d/%s", id, body.CoreType), "uninstalled", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[proto.CoreStatus]{Success: true, Obj: st})
}

func (s *Server) handleNodeCoreAction(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var req proto.CoreActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if req.CoreType == "" {
		req.CoreType = proto.CoreXray
	}
	st, err := s.coreSvc.ControlOnNode(r.Context(), id, req.CoreType, req.Action)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "core.action", fmt.Sprintf("node#%d/%s", id, req.CoreType), fmt.Sprintf("action=%s err=%s", req.Action, err.Error()), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "core.action", fmt.Sprintf("node#%d/%s", id, req.CoreType), "action="+req.Action, true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[proto.CoreStatus]{Success: true, Obj: st})
}

func (s *Server) handleNodeCoreLogs(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	ct := proto.CoreType(r.PathValue("coreType"))
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	logs, err := s.coreSvc.GetLogs(r.Context(), id, ct, lines)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[[]string]{Success: true, Obj: logs})
}

func (s *Server) handleListInbounds(w http.ResponseWriter, r *http.Request, _ *model.User) {
	var nodeID uint
	if raw := r.URL.Query().Get("nodeId"); raw != "" {
		if v, err := strconv.ParseUint(raw, 10, 32); err == nil {
			nodeID = uint(v)
		}
	}
	list, err := s.inboundSvc.ListInbounds(nodeID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if isRestrictedTokenRequest(r) {
		list = redactInboundsForReadonly(list)
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: list})
}

func (s *Server) handleCreateInbound(w http.ResponseWriter, r *http.Request, user *model.User) {
	var in service.InboundInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	ib, err := s.inboundSvc.CreateInbound(r.Context(), in)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.create", in.Remark, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.create", ib.Remark, fmt.Sprintf("id=%d nodeId=%d port=%d", ib.ID, ib.NodeID, ib.Port), true)
	writeJSON(w, http.StatusCreated, proto.APIEnvelope[*model.Inbound]{Success: true, Obj: ib})
}

func (s *Server) handleUpdateInbound(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var in service.InboundInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	ib, err := s.inboundSvc.UpdateInbound(r.Context(), id, in)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.update", fmt.Sprintf("inbound#%d", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.update", ib.Remark, fmt.Sprintf("id=%d nodeId=%d port=%d", ib.ID, ib.NodeID, ib.Port), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Inbound]{Success: true, Obj: ib})
}

func (s *Server) handleSetInboundConnectIPFamily(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var input struct {
		ConnectIPFamily string `json:"connectIpFamily"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	ib, err := s.inboundSvc.SetConnectIPFamily(id, input.ConnectIPFamily)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.connect_ip_family", fmt.Sprintf("inbound#%d", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.connect_ip_family", ib.Remark, "family="+ib.ConnectIPFamily, true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Inbound]{Success: true, Obj: ib})
}

func (s *Server) handleDeleteInbound(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	syncResult, err := s.inboundSvc.DeleteInbound(r.Context(), id)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.delete", fmt.Sprintf("inbound#%d", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "inbound.delete", fmt.Sprintf("inbound#%d", id), "deleted", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.ConfigSyncResult]{Success: true, Obj: syncResult})
}

func (s *Server) handleGenerateRealityKeys(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	kp, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	shortID, err := crypto.RandomHex(4)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]string]{
		Success: true,
		Obj: map[string]string{
			"privateKey": kp.PrivateKey,
			"publicKey":  kp.PublicKey,
			"shortId":    shortID,
		},
	})
}

func (s *Server) handleGenerateVLESSEncryption(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	kp, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]string]{Success: true, Obj: map[string]string{
		"decryption": "mlkem768x25519plus.native.600s." + kp.PrivateKey,
		"encryption": "mlkem768x25519plus.native.0rtt." + kp.PublicKey,
	}})
}

func (s *Server) handleGenerateSS2022Key(w http.ResponseWriter, r *http.Request, _ *model.User) {
	var input struct {
		Method string `json:"method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid request"})
		return
	}
	n, err := crypto.Shadowsocks2022KeySize(input.Method)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	key, err := crypto.RandomBase64(n)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]string]{Success: true, Obj: map[string]string{"password": key}})
}

func (s *Server) handleListClients(w http.ResponseWriter, r *http.Request, _ *model.User) {
	list, err := s.clientSvc.ListClients()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if isRestrictedTokenRequest(r) {
		list = redactClientsForReadonly(list)
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: list})
}

func (s *Server) handleCreateClient(w http.ResponseWriter, r *http.Request, user *model.User) {
	var in service.ClientInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	cl, err := s.clientSvc.CreateClient(r.Context(), in)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "client.create", in.Email, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "client.create", cl.Email, fmt.Sprintf("clientId=%d", cl.ID), true)
	writeJSON(w, http.StatusCreated, proto.APIEnvelope[*model.Client]{Success: true, Obj: cl})
}

func (s *Server) handleUpdateClient(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var in service.ClientInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	cl, err := s.clientSvc.UpdateClient(r.Context(), id, in)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "client.update", fmt.Sprintf("client#%d", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "client.update", cl.Email, fmt.Sprintf("clientId=%d enable=%v", cl.ID, cl.Enable), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Client]{Success: true, Obj: cl})
}

func (s *Server) handleDeleteClient(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	syncResult, err := s.clientSvc.DeleteClient(r.Context(), id)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "client.delete", fmt.Sprintf("client#%d", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "client.delete", fmt.Sprintf("client#%d", id), "deleted", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.ConfigSyncResult]{Success: true, Obj: syncResult})
}

func (s *Server) handleResetClientTraffic(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	cl, err := s.clientSvc.ResetClientTraffic(r.Context(), id)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "client.reset_traffic", fmt.Sprintf("client#%d", id), err.Error(), false)
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "client.reset_traffic", cl.Email, fmt.Sprintf("clientId=%d", cl.ID), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Client]{Success: true, Obj: cl})
}

func (s *Server) handleGetClientLinks(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	cl, err := s.clientSvc.GetClient(id)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var bundle *sub.SubscriptionBundle
	appendNode := r.URL.Query().Get("node_suffix") == "1"
	if r.URL.Query().Get("preview") == "1" {
		bundle, err = s.subSvc.BuildPreviewBySubID(cl.SubID, appendNode)
	} else {
		bundle, err = s.subSvc.BuildBySubID(cl.SubID, appendNode)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*sub.SubscriptionBundle]{Success: true, Obj: bundle})
}

func (s *Server) serveSubscription(w http.ResponseWriter, r *http.Request, subID string) {
	ip := s.clientIP(r)
	secCfg := s.getCachedSecuritySettings()
	format := subscriptionFormat(r)
	logID := subID
	subPath := s.effectiveSubPath()
	if strings.HasPrefix(subID, "p/") {
		subPath += "/p"
		logID = "profile"
	}
	if !s.allowSubRequest(ip, subID, secCfg.SubRateLimitPerMin, time.Now()) {
		if secCfg.SubLogEnabled {
			s.auditSvc.RecordSubAccess(0, logID, "", ip, r.UserAgent(), format, http.StatusTooManyRequests)
		}
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many subscription requests", http.StatusTooManyRequests)
		return
	}
	bundle, err := s.subSvc.BuildDelivery(subID, format, r.URL.Query().Get("node_suffix") == "1")
	if err != nil {
		if secCfg.SubLogEnabled {
			s.auditSvc.RecordSubAccess(0, logID, "", ip, r.UserAgent(), format, http.StatusNotFound)
		}
		http.NotFound(w, r)
		return
	}
	cl := bundle.Client
	if secCfg.SubLogEnabled {
		s.auditSvc.RecordSubAccess(cl.ID, logID, cl.Email, ip, r.UserAgent(), format, http.StatusOK)
	}
	var expireSec int64
	if cl.ExpiryTime > 0 {
		expireSec = cl.ExpiryTime / 1000
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Subscription-Userinfo", fmt.Sprintf(
		"upload=%d; download=%d; total=%d; expire=%d",
		cl.Up, cl.Down, cl.TotalBytes, expireSec,
	))
	w.Header().Set("Profile-Title", cl.Email)

	origin := s.subscriptionOrigin(r, secCfg)
	if format != "html" && format != "info" && origin != "" {
		w.Header().Set("Profile-Web-Page-Url", origin+subPath+"/"+url.PathEscape(cl.SubID))
	}

	skipProtocols := make(map[string]bool)
	for _, rawParam := range []string{r.URL.Query().Get("skip"), r.URL.Query().Get("exclude")} {
		for _, item := range strings.Split(rawParam, ",") {
			if p := strings.ToLower(strings.TrimSpace(item)); p != "" {
				if p == "socks5" {
					p = "socks"
				}
				skipProtocols[p] = true
			}
		}
	}

	subLang := detectSubscriptionLang(r)
	switch format {
	case "html":
		info := sub.BuildSubscriptionInfoWithLang(bundle, origin, subPath, r.URL.RawQuery, subLang)
		htmlBytes, err := sub.RenderSubscriptionHTMLWithLang(info, subLang)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write(htmlBytes)
	case "info":
		info := sub.BuildSubscriptionInfoWithLang(bundle, origin, subPath, r.URL.RawQuery, subLang)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_ = json.NewEncoder(w).Encode(info)
	default:
		switch format {
		case "clash", "mihomo":
			w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
		case "singbox", "sing-box":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		default:
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		}
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		output, err := sub.RenderFormat(bundle, format, skipProtocols)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(output)
	}
}

func (s *Server) subscriptionOrigin(r *http.Request, secCfg service.SecuritySettings) string {
	if subBase := strings.TrimRight(strings.TrimSpace(secCfg.SubBaseURL), "/"); subBase != "" {
		return subBase
	}
	if r != nil && validInstallHost(r.Host) {
		scheme := "http"
		if s.isHTTPS(r) {
			scheme = "https"
		}
		return fmt.Sprintf("%s://%s", scheme, r.Host)
	}
	return ""
}

func detectSubscriptionLang(r *http.Request) string {
	if r == nil {
		return "zh"
	}
	if qLang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang"))); qLang != "" {
		if strings.HasPrefix(qLang, "en") {
			return "en"
		}
		return "zh"
	}
	accept := strings.ToLower(r.Header.Get("Accept-Language"))
	if accept != "" && !strings.Contains(accept, "zh") && strings.Contains(accept, "en") {
		return "en"
	}
	return "zh"
}

func subscriptionFormat(r *http.Request) string {
	q := r.URL.Query()
	if q.Get("html") == "1" || strings.EqualFold(q.Get("view"), "html") {
		return "html"
	}
	if format := strings.ToLower(strings.TrimSpace(q.Get("format"))); format != "" {
		return format
	}

	userAgent := strings.ToLower(r.UserAgent())
	switch {
	case strings.Contains(userAgent, "sing-box"),
		strings.Contains(userAgent, "singbox"),
		strings.Contains(userAgent, "hiddify"),
		strings.Contains(userAgent, "sfm"),
		strings.Contains(userAgent, "sfa"),
		strings.Contains(userAgent, "sfi"),
		strings.Contains(userAgent, "sft"),
		strings.Contains(userAgent, "karing"):
		return "singbox"
	case strings.Contains(userAgent, "clash"),
		strings.Contains(userAgent, "mihomo"),
		strings.Contains(userAgent, "meta"),
		strings.Contains(userAgent, "flclash"),
		strings.Contains(userAgent, "stash"),
		strings.Contains(userAgent, "verge"),
		strings.Contains(userAgent, "nekobox"),
		strings.Contains(userAgent, "rabbit-hole"),
		strings.Contains(userAgent, "sparkle"),
		strings.Contains(userAgent, "koala-clash"):
		return "clash"
	case isBase64SubClientUA(userAgent):
		return "base64"
	}

	accept := strings.ToLower(r.Header.Get("Accept"))
	switch {
	case strings.Contains(accept, "text/html"):
		return "html"
	case strings.Contains(accept, "yaml"):
		return "clash"
	case strings.Contains(accept, "application/json"):
		return "singbox"
	default:
		return "base64"
	}
}

func isBase64SubClientUA(userAgent string) bool {
	for _, token := range []string{
		"v2ray",
		"shadowrocket",
		"quantumult",
		"surge",
		"loon",
		"happ",
		"incy",
		"streisand",
		"foxray",
		"nekoray",
		"yamabiko",
	} {
		if strings.Contains(userAgent, token) {
			return true
		}
	}
	return false
}

func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !validInstallHost(r.Host) {
		http.Error(w, "invalid Host", http.StatusBadRequest)
		return
	}
	scheme := "http"
	if s.isHTTPS(r) {
		scheme = "https"
	}
	masterOrigin := fmt.Sprintf("%s://%s", scheme, r.Host)
	shaAMD64 := s.agentBinarySHA256("linux", "amd64")
	shaARM64 := s.agentBinarySHA256("linux", "arm64")

	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	script := fmt.Sprintf(`#!/usr/bin/env sh
set -eu

ACTION="install"
ENROLL_TOKEN="${MCUI_ENROLL_TOKEN:-}"
SERVICE_NAME="${MCUI_AGENT_SERVICE:-mcui-agent}"
DEFAULT_MASTER_URL='%s'
MASTER_URL="$DEFAULT_MASTER_URL"
EXPECTED_SHA256_AMD64='%s'
EXPECTED_SHA256_ARM64='%s'
INSECURE_FLAG=""

if [ $# -gt 0 ]; then
  case "$1" in install|update|uninstall) ACTION="$1"; shift ;; esac
fi
while [ $# -gt 0 ]; do
  case "$1" in
    --token|--master|--service)
      if [ $# -lt 2 ] || [ -z "$2" ]; then echo "Error: $1 requires a value" >&2; exit 1; fi
      case "$1" in
        --token) ENROLL_TOKEN="$2" ;;
        --master) MASTER_URL="$2" ;;
        --service) SERVICE_NAME="$2" ;;
      esac
      shift 2 ;;
    --insecure) INSECURE_FLAG="--insecure"; shift ;;
    *) echo "Unknown argument: $1" >&2; exit 1 ;;
  esac
done

# Only an HTTP(S) origin, a prefixed service name, and a hexadecimal enrollment token are accepted.
MASTER_URL=${MASTER_URL%%/}
if [ "$(printf '%%s' "$MASTER_URL" | wc -l)" -ne 0 ] || ! printf '%%s\n' "$MASTER_URL" | LC_ALL=C grep -Eq '^https?://[][A-Za-z0-9.:_-]+$'; then
  echo "Error: --master must be an HTTP(S) origin" >&2; exit 1
fi
if [ "$(printf '%%s' "$SERVICE_NAME" | wc -l)" -ne 0 ] || ! printf '%%s\n' "$SERVICE_NAME" | LC_ALL=C grep -Eq '^mcui-agent(-[a-z0-9][a-z0-9_-]{0,35})?$'; then
  echo "Error: --service must be 'mcui-agent' or 'mcui-agent-<suffix>' (1-36 lowercase letters, digits, '-', '_')" >&2; exit 1
fi
if [ "$ACTION" = "install" ]; then
  case "$ENROLL_TOKEN" in *[!0-9a-fA-F]*) echo "Error: invalid enrollment token" >&2; exit 1 ;; esac
  if [ "${#ENROLL_TOKEN}" -ne 40 ]; then
    echo "Error: --token must be a 40-character hexadecimal enrollment token" >&2; exit 1
  fi
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "Error: run this script as root" >&2
  exit 1
fi

BIN_PATH="/usr/local/bin/${SERVICE_NAME}"
CFG_DIR="/etc/${SERVICE_NAME}"
CFG_PATH="${CFG_DIR}/agent.json"
DATA_DIR="/var/lib/${SERVICE_NAME}"
SYSTEMD_UNIT="${SERVICE_NAME}.service"
SYSTEMD_PATH="/etc/systemd/system/${SYSTEMD_UNIT}"
OPENRC_PATH="/etc/init.d/${SERVICE_NAME}"
LOG_PATH="/var/log/${SERVICE_NAME}.log"

if [ "$ACTION" = "uninstall" ]; then
  if command -v systemctl >/dev/null 2>&1 && [ -f "$SYSTEMD_PATH" ]; then
    systemctl disable --now "$SYSTEMD_UNIT"
    rm -f "$SYSTEMD_PATH"
    systemctl daemon-reload
  fi
  if command -v rc-service >/dev/null 2>&1 && [ -f "$OPENRC_PATH" ]; then
    rc-service "$SERVICE_NAME" stop >/dev/null 2>&1 || true
    if command -v rc-update >/dev/null 2>&1; then
      rc-update del "$SERVICE_NAME" default >/dev/null 2>&1 || true
    fi
    rm -f "$OPENRC_PATH" "/run/${SERVICE_NAME}.pid" "$LOG_PATH"
  fi
  rm -f "$BIN_PATH" "${BIN_PATH}.tmp"
  rm -rf "$CFG_DIR" "$DATA_DIR"
  echo "${SERVICE_NAME}, configuration, data and core files removed."
  exit 0
fi

if [ "$ACTION" = "install" ]; then
  if [ -z "$ENROLL_TOKEN" ]; then echo "Error: --token <ENROLL_TOKEN> is required" >&2; exit 1; fi
  if [ -e "$CFG_PATH" ]; then
    echo "Error: Agent configuration already exists (${CFG_PATH}); use update, uninstall, or another --service mcui-agent-<suffix>" >&2
    exit 1
  fi
else
  if [ ! -f "$CFG_PATH" ] || [ ! -f "$BIN_PATH" ]; then
    echo "Error: Agent service ${SERVICE_NAME} is not installed; use install first" >&2
    exit 1
  fi
fi

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) GO_ARCH="amd64" ;;
  aarch64|arm64) GO_ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

if command -v apk >/dev/null 2>&1 && [ ! -f /etc/ssl/certs/ca-certificates.crt ]; then
  echo "Installing ca-certificates on Alpine..."
  apk add --no-cache ca-certificates >/dev/null 2>&1 || echo "Warning: failed to install ca-certificates; HTTPS connections may fail." >&2
fi

download_file() {
  url="$1"
  dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL ${INSECURE_FLAG:+-k} "$url" -o "$dest"
    return $?
  fi
  if command -v wget >/dev/null 2>&1; then
    if [ -n "$INSECURE_FLAG" ] && wget --help 2>&1 | grep -q -- '--no-check-certificate'; then
      if ! wget -q --no-check-certificate -O "$dest" "$url"; then
        echo "Error: failed to download ${url} with wget (try installing curl: apk add --no-cache curl)" >&2
        return 1
      fi
    else
      if ! wget -q -O "$dest" "$url"; then
        echo "Error: failed to download ${url} with wget (try installing curl: apk add --no-cache curl)" >&2
        return 1
      fi
    fi
    return 0
  fi
  echo "Error: neither curl nor wget is installed" >&2
  return 1
}

mkdir -p /usr/local/bin "$CFG_DIR" "$DATA_DIR"
chmod 700 "$CFG_DIR" "$DATA_DIR"
echo "Downloading ${SERVICE_NAME} (linux-${GO_ARCH}) from ${MASTER_URL}..."
TMP_BIN=$(mktemp "/usr/local/bin/.${SERVICE_NAME}.tmp.XXXXXX")
TMP_SHA=""
cleanup_tmp() {
  rm -f "$TMP_BIN" "${TMP_SHA:-}"
}
trap cleanup_tmp EXIT HUP INT TERM
download_file "${MASTER_URL}/dl/mcui-agent-linux-${GO_ARCH}" "$TMP_BIN"

EXPECTED_SHA=""
if [ "$MASTER_URL" = "$DEFAULT_MASTER_URL" ]; then
  if [ "$GO_ARCH" = "amd64" ]; then
    EXPECTED_SHA="$EXPECTED_SHA256_AMD64"
  else
    EXPECTED_SHA="$EXPECTED_SHA256_ARM64"
  fi
fi
if [ -z "$EXPECTED_SHA" ]; then
  TMP_SHA=$(mktemp /tmp/mcui-agent-sha256.XXXXXX)
  if download_file "${MASTER_URL}/dl/mcui-agent-linux-${GO_ARCH}.sha256" "$TMP_SHA"; then
    EXPECTED_SHA=$(awk '{print $1; exit}' "$TMP_SHA" | tr 'A-F' 'a-f')
  fi
fi
if [ -z "$EXPECTED_SHA" ]; then
  echo "Error: missing SHA-256 checksum for mcui-agent-linux-${GO_ARCH}" >&2
  exit 1
fi

ACTUAL_SHA=""
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL_SHA=$(sha256sum "$TMP_BIN" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL_SHA=$(shasum -a 256 "$TMP_BIN" | awk '{print $1}')
elif command -v openssl >/dev/null 2>&1; then
  ACTUAL_SHA=$(openssl dgst -sha256 "$TMP_BIN" | awk '{print $NF}')
else
  echo "Error: sha256sum, shasum, or openssl is required to verify mcui-agent checksum" >&2
  exit 1
fi
ACTUAL_SHA=$(printf '%%s' "$ACTUAL_SHA" | tr 'A-F' 'a-f')
if [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
  echo "Error: mcui-agent SHA-256 mismatch (got ${ACTUAL_SHA}, want ${EXPECTED_SHA})" >&2
  exit 1
fi

chmod +x "$TMP_BIN"
mv "$TMP_BIN" "$BIN_PATH"
cleanup_tmp
trap - EXIT HUP INT TERM

if [ "$ACTION" = "install" ]; then
  (
    umask 077
    cat >"$CFG_PATH" <<EOF
{
  "masterUrl": "${MASTER_URL}",
  "enrollToken": "${ENROLL_TOKEN}",
  "dataDir": "${DATA_DIR}",
  "insecureTls": $( [ -n "$INSECURE_FLAG" ] && echo "true" || echo "false" )
}
EOF
  )
  chmod 600 "$CFG_PATH"
fi

if command -v systemctl >/dev/null 2>&1; then
  if [ "$ACTION" = "install" ]; then
    cat >"$SYSTEMD_PATH" <<EOF
[Unit]
Description=MCUI Zero-Port Node Agent (${SERVICE_NAME})
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${BIN_PATH} -config ${CFG_PATH}
Restart=always
RestartSec=3
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable --now "$SYSTEMD_UNIT"
  else
    systemctl restart "$SYSTEMD_UNIT"
  fi
  echo "${SERVICE_NAME} ${ACTION} complete."
elif command -v rc-service >/dev/null 2>&1 && command -v rc-update >/dev/null 2>&1 && [ -d /run/openrc ]; then
  if [ "$ACTION" = "install" ]; then
    cat >"$OPENRC_PATH" <<EOF
#!/sbin/openrc-run

name="${SERVICE_NAME}"
description="MCUI Zero-Port Node Agent (${SERVICE_NAME})"
command="${BIN_PATH}"
command_args="-config ${CFG_PATH}"
pidfile="/run/\${RC_SVCNAME}.pid"
supervisor="supervise-daemon"
respawn_delay=3
respawn_max=0
output_log="${LOG_PATH}"
error_log="${LOG_PATH}"

depend() {
	need net
	after firewall
}

start_pre() {
	if [ "\$(ulimit -n 2>/dev/null || echo 0)" -lt 1048576 ] 2>/dev/null; then
		ulimit -n 1048576 2>/dev/null || true
	fi
}
EOF
    chmod 755 "$OPENRC_PATH"
    rc-update add "$SERVICE_NAME" default
    rc-service "$SERVICE_NAME" start
    echo "${SERVICE_NAME} ${ACTION} complete."
  elif [ -f "$OPENRC_PATH" ]; then
    rc-service "$SERVICE_NAME" restart
    echo "${SERVICE_NAME} ${ACTION} complete."
  else
    echo "OpenRC service ${OPENRC_PATH} not found. Restart manually: ${BIN_PATH} -config ${CFG_PATH}"
  fi
else
  echo "No supported service manager (systemd/OpenRC) detected. Start or restart manually: ${BIN_PATH} -config ${CFG_PATH}"
fi
`, masterOrigin, shaAMD64, shaARM64)
	_, _ = w.Write([]byte(script))
}

func (s *Server) agentBinaryPath(goos, goarch string) string {
	binDir := s.cfg.BinDir
	if binDir == "" {
		binDir = "./bin"
	}
	return filepath.Join(binDir, fmt.Sprintf("mcui-agent-%s-%s", goos, goarch))
}

func (s *Server) agentBinarySHA256(goos, goarch string) string {
	p := s.agentBinaryPath(goos, goarch)
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Server) handleDownloadAgentBinary(w http.ResponseWriter, r *http.Request) {
	artifact := r.PathValue("artifact")
	wantChecksum := false
	if strings.HasSuffix(artifact, ".sha256") {
		wantChecksum = true
		artifact = strings.TrimSuffix(artifact, ".sha256")
	}
	trimmed := strings.TrimPrefix(artifact, "mcui-agent-")
	parts := strings.Split(trimmed, "-")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	goos, goarch := parts[0], parts[1]
	if goos != "linux" || (goarch != "amd64" && goarch != "arm64") {
		http.NotFound(w, r)
		return
	}
	p := s.agentBinaryPath(goos, goarch)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		if wantChecksum {
			sum := s.agentBinarySHA256(goos, goarch)
			if sum == "" {
				http.Error(w, "failed to compute agent checksum", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = fmt.Fprintf(w, "%s  mcui-agent-%s-%s\n", sum, goos, goarch)
			return
		}
		http.ServeFile(w, r, p)
		return
	}
	http.Error(w, "agent binary not found on master (build bin/mcui-agent-linux-"+goarch+" first)", http.StatusNotFound)
}

func validInstallHost(host string) bool {
	if strings.ContainsAny(host, "\r\n\t /\\'\"$`(){}") {
		return false
	}
	u, err := url.Parse("http://" + host)
	if err != nil || u.Host != host || u.User != nil || u.Hostname() == "" {
		return false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	} else if strings.HasSuffix(host, ":") {
		return false
	}
	hostname := u.Hostname()
	if net.ParseIP(hostname) != nil {
		return !strings.Contains(hostname, ":") || strings.HasPrefix(host, "[")
	}
	if len(hostname) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(hostname, "."), ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

type loginWindow struct {
	count int
	until time.Time
}

func parseTrustedProxies(entries []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, raw := range entries {
		for _, part := range strings.Split(raw, ",") {
			item := strings.TrimSpace(part)
			if item == "" {
				continue
			}
			if strings.Contains(item, "/") {
				pfx, err := netip.ParsePrefix(item)
				if err != nil {
					return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", item, err)
				}
				prefixes = append(prefixes, netip.PrefixFrom(pfx.Addr().Unmap(), pfx.Bits()))
				continue
			}
			addr, err := netip.ParseAddr(item)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy IP %q: %w", item, err)
			}
			unmapped := addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(unmapped, unmapped.BitLen()))
		}
	}
	return prefixes, nil
}

func parseRemoteIP(remoteAddr string) netip.Addr {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

func (s *Server) isTrustedProxy(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	unmapped := addr.Unmap()
	for _, pfx := range s.trustedProxies {
		if pfx.Contains(unmapped) {
			return true
		}
	}
	if network := s.cfg.DockerNetwork; network != nil {
		switch s.getCachedSecuritySettings().DockerProxyMode {
		case service.DockerProxyGateway:
			return network.gateway == unmapped
		case service.DockerProxySubnet:
			return network.subnet.Contains(unmapped)
		}
	}
	return false
}

func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	remote := parseRemoteIP(r.RemoteAddr)
	return s.isTrustedProxy(remote) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) clientIP(r *http.Request) string {
	remote := parseRemoteIP(r.RemoteAddr)
	if !remote.IsValid() {
		return r.RemoteAddr
	}
	if !s.isTrustedProxy(remote) {
		return remote.String()
	}
	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		var parts []string
		for _, headerVal := range xff {
			parts = append(parts, strings.Split(headerVal, ",")...)
		}
		var lastValid netip.Addr
		for i := len(parts) - 1; i >= 0; i-- {
			trimmed := strings.TrimSpace(parts[i])
			if trimmed == "" {
				continue
			}
			addr, err := netip.ParseAddr(trimmed)
			if err != nil {
				break
			}
			addr = addr.Unmap()
			lastValid = addr
			if !s.isTrustedProxy(addr) {
				return addr.String()
			}
		}
		if lastValid.IsValid() {
			return lastValid.String()
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if addr, err := netip.ParseAddr(xri); err == nil {
			return addr.Unmap().String()
		}
	}
	return remote.String()
}

func loginRateKeys(ip, username string) []string {
	return []string{
		"ip:" + ip,
		"ipuser:" + ip + ":" + strings.TrimSpace(username),
	}
}

func (s *Server) pruneExpiredLoginWindowsLocked(now time.Time) {
	for key, window := range s.loginLimits {
		if !now.Before(window.until) {
			delete(s.loginLimits, key)
		}
	}
}

func (s *Server) evictOldestLoginWindowLocked() {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for key, window := range s.loginLimits {
		if first || window.until.Before(oldestTime) {
			oldestKey = key
			oldestTime = window.until
			first = false
		}
	}
	if oldestKey != "" {
		delete(s.loginLimits, oldestKey)
	}
}

func (s *Server) allowLoginAttempt(ip, username string, now time.Time) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if s.loginLimits == nil {
		return true
	}
	s.pruneExpiredLoginWindowsLocked(now)
	for _, key := range loginRateKeys(ip, username) {
		if s.loginLimits[key].count >= 10 {
			return false
		}
	}
	return true
}

func (s *Server) recordLoginFailure(ip, username string, now time.Time) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if s.loginLimits == nil {
		s.loginLimits = make(map[string]loginWindow)
	}
	s.pruneExpiredLoginWindowsLocked(now)
	for _, key := range loginRateKeys(ip, username) {
		window, ok := s.loginLimits[key]
		if !ok {
			for len(s.loginLimits) >= 4096 {
				s.evictOldestLoginWindowLocked()
			}
			window.until = now.Add(time.Minute)
		}
		window.count++
		s.loginLimits[key] = window
	}
}

func (s *Server) clearLoginFailures(ip, username string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if s.loginLimits == nil {
		return
	}
	for _, key := range loginRateKeys(ip, username) {
		delete(s.loginLimits, key)
	}
}

func (s *Server) allowAgentRequest(key string, limitPerMin int, now time.Time) bool {
	if limitPerMin <= 0 {
		return true
	}
	s.agentRateMu.Lock()
	defer s.agentRateMu.Unlock()
	if s.agentRateLimits == nil {
		s.agentRateLimits = make(map[string]loginWindow)
	}
	for k, w := range s.agentRateLimits {
		if !now.Before(w.until) {
			delete(s.agentRateLimits, k)
		}
	}
	w, ok := s.agentRateLimits[key]
	if ok && w.count >= limitPerMin {
		return false
	}
	if !ok {
		if len(s.agentRateLimits) >= 4096 {
			for ek := range s.agentRateLimits {
				delete(s.agentRateLimits, ek)
				break
			}
		}
		w.until = now.Add(time.Minute)
	}
	w.count++
	s.agentRateLimits[key] = w
	return true
}

type cachedStaticAsset struct {
	etag        string
	contentType string
	gzipped     []byte
}

func isStaticIcon(cleanPath string) bool {
	return cleanPath == "favicon.svg" || cleanPath == "favicon.ico" || cleanPath == "apple-touch-icon.png"
}

func isCompressibleAsset(cleanPath string) bool {
	if !strings.HasPrefix(cleanPath, "assets/") && cleanPath != "favicon.svg" {
		return false
	}
	switch strings.ToLower(path.Ext(cleanPath)) {
	case ".js", ".mjs", ".css", ".svg", ".json", ".map":
		return true
	default:
		return false
	}
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, params, hasParams := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		if !hasParams {
			return true
		}
		q := 1.0
		for _, param := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
				continue
			}
			parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				q = 0
				break
			}
			q = parsed
		}
		return q > 0
	}
	return false
}

func etagMatches(header, etag string) bool {
	if header == "" || etag == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func loadCachedAsset(cache *sync.Map, cleanPath string) (*cachedStaticAsset, bool) {
	if v, ok := cache.Load(cleanPath); ok {
		if entry, ok := v.(*cachedStaticAsset); ok {
			return entry, true
		}
	}
	raw, err := fs.ReadFile(dist.Assets, cleanPath)
	if err != nil {
		return nil, false
	}
	sum := sha256.Sum256(raw)
	ct := mime.TypeByExtension(path.Ext(cleanPath))
	if ct == "" {
		ct = http.DetectContentType(raw)
	}
	entry := &cachedStaticAsset{
		etag:        `"` + hex.EncodeToString(sum[:16]) + `"`,
		contentType: ct,
	}
	if isCompressibleAsset(cleanPath) && len(raw) >= 512 {
		var buf bytes.Buffer
		if gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression); err == nil {
			if _, werr := gz.Write(raw); werr == nil && gz.Close() == nil && buf.Len() < len(raw) {
				entry.gzipped = buf.Bytes()
			}
		}
	}
	actual, _ := cache.LoadOrStore(cleanPath, entry)
	return actual.(*cachedStaticAsset), true
}

func (s *Server) spaHandler() http.Handler {
	fileServer := http.FileServer(http.FS(dist.Assets))
	var assetCache sync.Map
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			writeJSON(w, http.StatusNotFound, proto.APIEnvelope[any]{Msg: "endpoint not found"})
			return
		}
		if s.isSubscriptionEndpointPath(r.URL.Path) ||
			strings.HasPrefix(r.URL.Path, "/dl/") || r.URL.Path == "/dl" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}
		if cleanPath != "index.html" {
			if f, err := fs.Stat(dist.Assets, cleanPath); err == nil && !f.IsDir() {
				isAsset := strings.HasPrefix(cleanPath, "assets/")
				isIcon := isStaticIcon(cleanPath)
				if isAsset {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else if isIcon {
					w.Header().Set("Cache-Control", "public, max-age=86400")
				}
				if isAsset || isIcon {
					if entry, ok := loadCachedAsset(&assetCache, cleanPath); ok {
						w.Header().Set("ETag", entry.etag)
						if etagMatches(r.Header.Get("If-None-Match"), entry.etag) {
							w.WriteHeader(http.StatusNotModified)
							return
						}
						if len(entry.gzipped) > 0 {
							w.Header().Add("Vary", "Accept-Encoding")
							if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Get("Accept-Encoding")) {
								w.Header().Set("Content-Type", entry.contentType)
								w.Header().Set("Content-Encoding", "gzip")
								w.Header().Set("Content-Length", strconv.Itoa(len(entry.gzipped)))
								if r.Method == http.MethodHead {
									w.WriteHeader(http.StatusOK)
									return
								}
								_, _ = w.Write(entry.gzipped)
								return
							}
						}
					}
				}
				fileServer.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(cleanPath, "assets/") {
				http.NotFound(w, r)
				return
			}
		}
		indexBytes, err := fs.ReadFile(dist.Assets, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		nonce, nerr := crypto.RandomHex(16)
		if nerr != nil || nonce == "" {
			http.Error(w, "failed to generate CSP nonce", http.StatusInternalServerError)
			return
		}
		htmlStr := strings.ReplaceAll(string(indexBytes), "<script>", `<script nonce="`+nonce+`">`)
		if bp := s.effectiveBasePath(); bp != "" {
			quoted, _ := json.Marshal(bp)
			inject := `<script nonce="` + nonce + `">window.__MCUI_BASE_PATH__=` + string(quoted) + `;</script>`
			htmlStr = strings.Replace(htmlStr, "</head>", inject+"</head>", 1)
			escapedBP := html.EscapeString(bp)
			htmlStr = strings.ReplaceAll(htmlStr, `src="/assets/`, `src="`+escapedBP+`/assets/`)
			htmlStr = strings.ReplaceAll(htmlStr, `href="/assets/`, `href="`+escapedBP+`/assets/`)
			htmlStr = strings.ReplaceAll(htmlStr, `href="/favicon.`, `href="`+escapedBP+`/favicon.`)
			htmlStr = strings.ReplaceAll(htmlStr, `href="/apple-touch-icon.png"`, `href="`+escapedBP+`/apple-touch-icon.png"`)
		}
		indexBytes = []byte(htmlStr)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write(indexBytes)
	})
}

func parseUintParam(w http.ResponseWriter, r *http.Request, name string) (uint, bool) {
	v, err := strconv.ParseUint(r.PathValue(name), 10, 32)
	if err != nil || v == 0 {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid id"})
		return 0, false
	}
	return uint(v), true
}

func writeGormErr(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, gorm.ErrRecordNotFound) {
		status = http.StatusNotFound
	}
	writeJSON(w, status, proto.APIEnvelope[any]{Msg: err.Error()})
}

func writeJSON[T any](w http.ResponseWriter, code int, env proto.APIEnvelope[T]) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(env)
}
