package service

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	securitySettingsKey = "security_settings"
	DefaultSubPath      = "/sub"

	DockerProxyNone    = "none"
	DockerProxyGateway = "gateway"
	DockerProxySubnet  = "subnet"
)

type SecuritySettings struct {
	PanelBasePath       string `json:"panelBasePath"`
	PanelBasePathLocked bool   `json:"panelBasePathLocked,omitempty"`
	SubPath             string `json:"subPath"`
	SubPathLocked       bool   `json:"subPathLocked,omitempty"`
	SubBaseURL          string `json:"subBaseUrl"`
	SubRateLimitPerMin  int    `json:"subRateLimitPerMin"`
	SubLogEnabled       bool   `json:"subLogEnabled"`
	DockerProxyMode     string `json:"dockerProxyMode,omitempty"`
}

type AuditService struct {
	db *gorm.DB
}

func NewAuditService(gdb *gorm.DB) *AuditService {
	return &AuditService{db: gdb}
}

func (s *AuditService) Record(username, ip, action, target, detail string, success bool) {
	if s == nil || s.db == nil {
		return
	}
	entry := model.AuditLog{
		Username: strings.TrimSpace(username),
		IP:       strings.TrimSpace(ip),
		Action:   strings.TrimSpace(action),
		Target:   strings.TrimSpace(target),
		Detail:   strings.TrimSpace(detail),
		Success:  success,
	}
	_ = insertFlag(s.db, &entry, "success", auditFlag)
}

func (s *AuditService) List(limit, offset int, action string) ([]model.AuditLog, int64, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	q := s.db.Model(&model.AuditLog{})
	if act := strings.TrimSpace(action); act != "" {
		q = q.Where("action = ?", act)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]model.AuditLog, 0)
	if err := q.Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	if rows == nil {
		rows = []model.AuditLog{}
	}
	return rows, total, nil
}

func (s *AuditService) RecordSubAccess(clientID uint, subID, email, ip, ua, format string, statusCode int) {
	if s == nil || s.db == nil {
		return
	}
	if len(ua) > 250 {
		ua = ua[:250]
	}
	row := model.SubAccessLog{
		ClientID:    clientID,
		SubID:       subID,
		ClientEmail: email,
		IP:          ip,
		UserAgent:   ua,
		Format:      format,
		StatusCode:  statusCode,
	}
	_ = s.db.Create(&row).Error
}

func (s *AuditService) ListSubAccessLogs(clientID uint, limit int) ([]model.SubAccessLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := s.db.Model(&model.SubAccessLog{})
	if clientID > 0 {
		q = q.Where("client_id = ?", clientID)
	}
	rows := make([]model.SubAccessLog, 0)
	if err := q.Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []model.SubAccessLog{}
	}
	return rows, nil
}

func (s *AuditService) PruneOldLogs(retentionDays int) {
	if retentionDays <= 0 {
		retentionDays = 90
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).UnixMilli()
	_ = s.db.Where("created_at < ?", cutoff).Delete(&model.AuditLog{}).Error
	_ = s.db.Where("created_at < ?", cutoff).Delete(&model.SubAccessLog{}).Error
}

func defaultSecuritySettings() SecuritySettings {
	return SecuritySettings{
		SubPath:            DefaultSubPath,
		SubRateLimitPerMin: 30,
		SubLogEnabled:      true,
		DockerProxyMode:    DockerProxyGateway,
	}
}

func validDockerProxyMode(mode string) bool {
	return mode == DockerProxyNone || mode == DockerProxyGateway || mode == DockerProxySubnet
}

func NormalizeSubPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" || p == "/" {
		return DefaultSubPath, nil
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return DefaultSubPath, nil
	}
	if strings.Contains(p, "..") || strings.Contains(p, "//") || strings.ContainsAny(p, " \t\r\n?#\\") {
		return "", errors.New("subPath contains invalid characters")
	}
	lower := strings.ToLower(p)
	for _, reserved := range []string{"/api", "/dl", "/install-agent.sh", "/.well-known", "/assets"} {
		if lower == reserved || strings.HasPrefix(lower, reserved+"/") {
			return "", errors.New("subPath conflicts with reserved system path")
		}
	}
	return p, nil
}

func PathsConflict(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	la := strings.ToLower(strings.TrimRight(a, "/"))
	lb := strings.ToLower(strings.TrimRight(b, "/"))
	return la == lb || strings.HasPrefix(la, lb+"/") || strings.HasPrefix(lb, la+"/")
}

var safePanelBasePathPattern = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)

func NormalizePanelBasePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" || p == "/" {
		return "", nil
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "", nil
	}
	if !safePanelBasePathPattern.MatchString(p) {
		return "", errors.New("panelBasePath contains invalid characters")
	}
	for _, seg := range strings.Split(strings.TrimPrefix(p, "/"), "/") {
		if seg == "." || seg == ".." {
			return "", errors.New("panelBasePath contains invalid path segment")
		}
	}
	lower := strings.ToLower(p)
	for _, reserved := range []string{"/api", "/sub", "/dl", "/install-agent.sh", "/.well-known", "/assets"} {
		if lower == reserved || strings.HasPrefix(lower, reserved+"/") {
			return "", errors.New("panelBasePath conflicts with reserved system path")
		}
	}
	return p, nil
}

func (s *AuditService) GetSecuritySettings() (SecuritySettings, error) {
	cfg := defaultSecuritySettings()
	var row model.Setting
	err := s.db.Where("key = ?", securitySettingsKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if strings.TrimSpace(row.Value) != "" {
		if err := json.Unmarshal([]byte(row.Value), &cfg); err != nil {
			// Corrupt settings must not implicitly enable proxy trust.
			cfg.DockerProxyMode = DockerProxyNone
		}
	}
	if normBase, berr := NormalizePanelBasePath(cfg.PanelBasePath); berr == nil {
		cfg.PanelBasePath = normBase
	} else {
		cfg.PanelBasePath = ""
	}
	if normSub, serr := NormalizeSubPath(cfg.SubPath); serr == nil {
		cfg.SubPath = normSub
	} else {
		cfg.SubPath = DefaultSubPath
	}
	if cfg.SubRateLimitPerMin < 0 {
		cfg.SubRateLimitPerMin = 0
	}
	if !validDockerProxyMode(cfg.DockerProxyMode) {
		cfg.DockerProxyMode = DockerProxyNone
	}
	return cfg, nil
}

func (s *AuditService) UpdateSecuritySettings(in SecuritySettings) (SecuritySettings, error) {
	normBase, err := NormalizePanelBasePath(in.PanelBasePath)
	if err != nil {
		return SecuritySettings{}, err
	}
	normSub, err := NormalizeSubPath(in.SubPath)
	if err != nil {
		return SecuritySettings{}, err
	}
	if PathsConflict(normBase, normSub) {
		return SecuritySettings{}, errors.New("panelBasePath conflicts with subPath")
	}
	subBase := strings.TrimRight(strings.TrimSpace(in.SubBaseURL), "/")
	if subBase != "" {
		u, err := url.Parse(subBase)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return SecuritySettings{}, errors.New("subBaseUrl must be a valid http(s):// origin")
		}
	}
	rateLimit := in.SubRateLimitPerMin
	if rateLimit < 0 || rateLimit > 10000 {
		return SecuritySettings{}, errors.New("subRateLimitPerMin must be between 0 and 10000")
	}
	if in.DockerProxyMode == "" {
		// Older clients omit this setting. Keep any explicit opt-out.
		prev, err := s.GetSecuritySettings()
		if err != nil {
			return SecuritySettings{}, err
		}
		in.DockerProxyMode = prev.DockerProxyMode
	}
	if !validDockerProxyMode(in.DockerProxyMode) {
		return SecuritySettings{}, errors.New("dockerProxyMode must be none, gateway or subnet")
	}

	next := SecuritySettings{
		PanelBasePath:      normBase,
		SubPath:            normSub,
		SubBaseURL:         subBase,
		SubRateLimitPerMin: rateLimit,
		SubLogEnabled:      in.SubLogEnabled,
		DockerProxyMode:    in.DockerProxyMode,
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return SecuritySettings{}, err
	}
	if err := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&model.Setting{Key: securitySettingsKey, Value: string(raw)}).Error; err != nil {
		return SecuritySettings{}, err
	}
	return next, nil
}
