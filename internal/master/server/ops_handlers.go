package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

func (s *Server) handleNodeAssets(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := s.nodeSvc.NodeAssets(time.Now())
	if err != nil {
		writeGormErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*[]service.NodeAssetView]{Success: true, Obj: &items})
}

func (s *Server) handleSaveNodeAsset(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var input service.NodeAsset
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid asset configuration"})
		return
	}
	err := s.nodeSvc.SaveNodeAsset(id, input)
	s.auditSvc.Record(user.Username, s.clientIP(r), "node.asset", fmt.Sprint(id), "update", err == nil)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[bool]{Success: true, Obj: true})
}

func (s *Server) handleNodePerformance(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	period := r.URL.Query().Get("range")
	switch period {
	case "", "24h", "7d", "30d":
	default:
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "range must be 24h, 7d or 30d"})
		return
	}
	result, err := s.statsSvc.Performance(id, period, time.Now())
	if err != nil {
		writeGormErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.PerformanceHistory]{Success: true, Obj: result})
}

func (s *Server) handleSetPerformanceRetention(w http.ResponseWriter, r *http.Request, user *model.User) {
	var cfg struct {
		RetentionDays int `json:"retentionDays"`
	}
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil || cfg.RetentionDays < 1 || cfg.RetentionDays > 365 {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "retentionDays must be 1–365"})
		return
	}
	if err := s.statsSvc.SetPerformanceRetention(cfg.RetentionDays); err != nil {
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "settings.performance", "all nodes", fmt.Sprintf("days=%d", cfg.RetentionDays), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[int]{Success: true, Obj: cfg.RetentionDays})
}

func (s *Server) handleOverviewTasks(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	tasks, err := s.statsSvc.OverviewTasks(time.Now(), s.tunnels.IsOnline, s.notifySvc.GetNodeOfflineGraceDuration())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot load overview tasks"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*[]service.OverviewTask]{Success: true, Obj: &tasks})
}

func (s *Server) handleOverviewAnalytics(w http.ResponseWriter, r *http.Request, _ *model.User) {
	rangeKey := strings.TrimSpace(r.URL.Query().Get("range"))
	analytics, err := s.statsSvc.GetAnalytics(rangeKey)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.AnalyticsOverview]{Success: true, Obj: analytics})
}

func (s *Server) handleResetClientSubID(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	cl, err := s.clientSvc.ResetClientSubID(r.Context(), id)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "client.reset_sub_id", cl.Email, fmt.Sprintf("clientId=%d", cl.ID), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*model.Client]{Success: true, Obj: cl})
}

func (s *Server) handleClientTraffic(w http.ResponseWriter, r *http.Request, _ *model.User) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	rangeKey := strings.TrimSpace(r.URL.Query().Get("range"))
	switch rangeKey {
	case "", "24h", "7d", "30d":
	default:
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "range must be 24h, 7d or 30d"})
		return
	}
	traffic, err := s.statsSvc.GetClientTraffic(id, rangeKey, time.Now())
	if err != nil {
		writeGormErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.ClientTraffic]{Success: true, Obj: traffic})
}

func (s *Server) handleListClientSubLogs(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	logs, err := s.auditSvc.ListSubAccessLogs(id, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[[]model.SubAccessLog]{Success: true, Obj: logs})
}

func (s *Server) handleListAllSubLogs(w http.ResponseWriter, r *http.Request, _ *model.User) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	logs, err := s.auditSvc.ListSubAccessLogs(0, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[[]model.SubAccessLog]{Success: true, Obj: logs})
}

// --- 2FA (TOTP) ---

func (s *Server) handleTOTPSetup(w http.ResponseWriter, _ *http.Request, user *model.User) {
	secret, uri, err := s.authSvc.BeginTOTPSetup(user.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]string]{
		Success: true,
		Obj: map[string]string{
			"secret": secret,
			"uri":    uri,
		},
	})
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request, user *model.User) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		Secret          string `json:"secret"`
		Code            string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	recoveryCodes, err := s.authSvc.EnableTOTP(user.ID, body.CurrentPassword, body.Secret, body.Code)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "auth.totp_enable", user.Username, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.refreshSessionCookie(w, r, user.ID)
	s.auditSvc.Record(user.Username, s.clientIP(r), "auth.totp_enable", user.Username, "2FA enabled", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]any]{
		Success: true,
		Msg:     "two-factor authentication enabled",
		Obj:     map[string]any{"recoveryCodes": recoveryCodes},
	})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request, user *model.User) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		Code            string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if err := s.authSvc.DisableTOTP(user.ID, body.CurrentPassword, body.Code); err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "auth.totp_disable", user.Username, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.refreshSessionCookie(w, r, user.ID)
	s.auditSvc.Record(user.Username, s.clientIP(r), "auth.totp_disable", user.Username, "2FA disabled", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Msg: "two-factor authentication disabled"})
}

// --- Audit Logs & Security Settings ---

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request, _ *model.User) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	action := r.URL.Query().Get("action")
	items, total, err := s.auditSvc.List(limit, offset, action)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]any]{
		Success: true,
		Obj: map[string]any{
			"items": items,
			"total": total,
		},
	})
}

type securitySettingsResponse struct {
	service.SecuritySettings
	DockerGateway string `json:"dockerGateway,omitempty"`
	DockerSubnet  string `json:"dockerSubnet,omitempty"`
}

func (s *Server) effectiveSecuritySettings(settings service.SecuritySettings) securitySettingsResponse {
	cfg := securitySettingsResponse{SecuritySettings: settings}
	if s.cfg.BasePath != "" {
		cfg.PanelBasePath = s.cfg.BasePath
		cfg.PanelBasePathLocked = true
	}
	if s.cfg.SubPath != "" {
		cfg.SubPath = s.cfg.SubPath
		cfg.SubPathLocked = true
	}
	if network := s.cfg.DockerNetwork; network == nil {
		cfg.DockerProxyMode = ""
	} else if network.gateway.IsValid() {
		cfg.DockerGateway = network.gateway.String()
		cfg.DockerSubnet = network.subnet.String()
	}
	return cfg
}

func (s *Server) handleGetSecuritySettings(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	cfg, err := s.auditSvc.GetSecuritySettings()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[securitySettingsResponse]{Success: true, Obj: s.effectiveSecuritySettings(cfg)})
}

func (s *Server) handleUpdateSecuritySettings(w http.ResponseWriter, r *http.Request, user *model.User) {
	var in service.SecuritySettings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if s.cfg.DockerNetwork == nil {
		in.DockerProxyMode = ""
	}
	if s.cfg.BasePath != "" || s.cfg.SubPath != "" {
		prev := s.getCachedSecuritySettings()
		if s.cfg.BasePath != "" {
			in.PanelBasePath = prev.PanelBasePath
		}
		if s.cfg.SubPath != "" {
			in.SubPath = prev.SubPath
		}
	}
	if s.cfg.BasePath != "" {
		normSub, serr := service.NormalizeSubPath(in.SubPath)
		if serr != nil {
			writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: serr.Error()})
			return
		}
		if service.PathsConflict(s.cfg.BasePath, normSub) {
			writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "subPath conflicts with panelBasePath"})
			return
		}
	}
	if s.cfg.SubPath != "" {
		normBase, berr := service.NormalizePanelBasePath(in.PanelBasePath)
		if berr != nil {
			writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: berr.Error()})
			return
		}
		if service.PathsConflict(normBase, s.cfg.SubPath) {
			writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "panelBasePath conflicts with subPath"})
			return
		}
	}
	clientIP := s.clientIP(r)
	settings, err := s.syncSecuritySettings(func() (service.SecuritySettings, error) {
		return s.auditSvc.UpdateSecuritySettings(in)
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	cfg := s.effectiveSecuritySettings(settings)
	detail := fmt.Sprintf("basePath=%q subPath=%q subBase=%q rateLimit=%d", cfg.PanelBasePath, cfg.SubPath, cfg.SubBaseURL, cfg.SubRateLimitPerMin)
	if cfg.DockerProxyMode != "" {
		detail += " dockerProxyMode=" + cfg.DockerProxyMode
	}
	s.auditSvc.Record(user.Username, clientIP, "settings.security", "security", detail, true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[securitySettingsResponse]{Success: true, Obj: cfg})
}

// --- Notifications ---

func (s *Server) handleGetNotificationSettings(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	cfg, err := s.notifySvc.GetSettings()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.NotificationSettings]{Success: true, Obj: cfg})
}

func (s *Server) handleUpdateNotificationSettings(w http.ResponseWriter, r *http.Request, user *model.User) {
	var in service.NotificationSettings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	cfg, err := s.notifySvc.UpdateSettings(in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "settings.notifications", "notifications",
		fmt.Sprintf("tg=%v webhook=%v email=%v botOps=%v offlineGraceSec=%d", cfg.TelegramEnabled, cfg.WebhookEnabled, cfg.EmailEnabled, cfg.TelegramBotOps, cfg.NodeOfflineGraceSec), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.NotificationSettings]{Success: true, Obj: cfg})
}

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request, _ *model.User) {
	if err := s.notifySvc.SendTest(r.Context()); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Msg: "test notification sent"})
}

// --- Backup, Restore & 3x-ui Migration ---

func (s *Server) handleExportBackup(w http.ResponseWriter, r *http.Request, user *model.User) {
	var body struct {
		Passphrase string `json:"passphrase"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	data, filename, err := s.backupSvc.ExportSnapshot(r.Context(), body.Passphrase)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "backup.export", filename, err.Error(), false)
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "backup.export", filename, fmt.Sprintf("size=%d encrypted=%v", len(data), body.Passphrase != ""), true)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request, user *model.User) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid multipart upload: " + err.Error()})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "missing backup file field"})
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 128<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	passphrase := r.FormValue("passphrase")
	report, err := s.backupSvc.RestoreSnapshot(r.Context(), raw, passphrase)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "backup.restore", "snapshot", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	if err := s.authSvc.ReloadSecret(); err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "database restored but failed to reload session secret: " + err.Error()})
		return
	}
	if s.tunnels != nil {
		s.tunnels.DisconnectAll()
	}
	_, _ = s.syncSecuritySettings(s.auditSvc.GetSecuritySettings)
	s.auditSvc.Record(user.Username, s.clientIP(r), "backup.restore", "snapshot",
		fmt.Sprintf("nodes=%d inbounds=%d clients=%d certs=%d", report.Nodes, report.Inbounds, report.Clients, report.Certificates), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.RestoreReport]{Success: true, Obj: report})
}

func (s *Server) handleGetBackupSettings(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	cfg, err := s.backupSvc.GetSettings()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.BackupSettings]{Success: true, Obj: cfg})
}

func (s *Server) handleUpdateBackupSettings(w http.ResponseWriter, r *http.Request, user *model.User) {
	var in service.BackupSettings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	cfg, err := s.backupSvc.UpdateSettings(in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "settings.backup", cfg.Target, fmt.Sprintf("enabled=%v schedule=%s", cfg.Enabled, cfg.Schedule), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.BackupSettings]{Success: true, Obj: cfg})
}

func (s *Server) handleRunBackupNow(w http.ResponseWriter, r *http.Request, user *model.User) {
	filename, err := s.backupSvc.RunRemoteBackup(r.Context())
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "backup.run", "remote", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "backup.run", filename, "remote backup uploaded", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]string]{Success: true, Obj: map[string]string{"file": filename}})
}

func (s *Server) handleImport3xUI(w http.ResponseWriter, r *http.Request, user *model.User) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid multipart upload: " + err.Error()})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	nodeIDVal, err := strconv.ParseUint(strings.TrimSpace(r.FormValue("nodeId")), 10, 32)
	if err != nil || nodeIDVal == 0 {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "valid nodeId is required"})
		return
	}
	coreType := proto.CoreType(strings.TrimSpace(r.FormValue("coreType")))
	if coreType == "" {
		coreType = proto.CoreXray
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "missing x-ui.db file field"})
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 64<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	report, err := s.backupSvc.Import3xUI(r.Context(), raw, uint(nodeIDVal), coreType)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "migration.3xui", fmt.Sprintf("node#%d", nodeIDVal), err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "migration.3xui", fmt.Sprintf("node#%d", nodeIDVal),
		fmt.Sprintf("inbounds=%d clients=%d bindings=%d", report.InboundsImported, report.ClientsImported, report.BindingsCreated), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*service.Import3xUIReport]{Success: true, Obj: report})
}

// --- Subscription Rate Limiter ---

func (s *Server) allowSubRequest(ip, subID string, limitPerMin int, now time.Time) bool {
	if limitPerMin <= 0 {
		return true
	}
	s.subRateMu.Lock()
	defer s.subRateMu.Unlock()
	if s.subRateLimits == nil {
		s.subRateLimits = make(map[string]loginWindow)
	}
	for k, w := range s.subRateLimits {
		if !now.Before(w.until) {
			delete(s.subRateLimits, k)
		}
	}
	keys := []string{"subip:" + ip, "subid:" + subID}
	for _, k := range keys {
		w := s.subRateLimits[k]
		if w.count >= limitPerMin {
			return false
		}
	}
	for _, k := range keys {
		w, ok := s.subRateLimits[k]
		if !ok {
			if len(s.subRateLimits) >= 8192 {
				for ek := range s.subRateLimits {
					delete(s.subRateLimits, ek)
					break
				}
			}
			w.until = now.Add(time.Minute)
		}
		w.count++
		s.subRateLimits[k] = w
	}
	return true
}
