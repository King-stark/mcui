package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ldapSettingsKey = "ldap_settings"

type LDAPSettings struct {
	Enabled             bool   `json:"enabled"`
	Host                string `json:"host"`
	Port                int    `json:"port"`
	UseTLS              bool   `json:"useTls"`
	StartTLS            bool   `json:"startTls"`
	InsecureSkipVerify  bool   `json:"insecureSkipVerify"`
	BindDN              string `json:"bindDn"`
	BindPassword        string `json:"bindPassword,omitempty"`
	ClearBindPassword   bool   `json:"clearBindPassword,omitempty"`
	BaseDN              string `json:"baseDn"`
	UserFilter          string `json:"userFilter"`          // e.g. "(objectClass=inetOrgPerson)"
	EmailAttr           string `json:"emailAttr"`           // e.g. "mail" or "uid"
	FlagAttr            string `json:"flagAttr,omitempty"`  // optional attribute controlling enable state
	TruthyValues        string `json:"truthyValues"`        // comma-separated values treated as enabled
	InvertFlag          bool   `json:"invertFlag"`          // invert flagAttr meaning
	SyncIntervalMinutes int    `json:"syncIntervalMinutes"` // 0 = manual only
	AutoCreate          bool   `json:"autoCreate"`
	AutoDisable         bool   `json:"autoDisable"` // disable LDAP-managed clients removed or flagged false
	DefaultTotalGB      int64  `json:"defaultTotalGB"`
	DefaultExpiryDays   int    `json:"defaultExpiryDays"`
	DefaultInboundIDs   []uint `json:"defaultInboundIds"`

	LastSyncAt      int64  `json:"lastSyncAt"`
	LastSyncError   string `json:"lastSyncError,omitempty"`
	LastSyncSummary string `json:"lastSyncSummary,omitempty"`
}

type LDAPTestResult struct {
	Matched int      `json:"matched"`
	Samples []string `json:"samples"`
}

type LDAPSyncReport struct {
	Scanned  int `json:"scanned"`
	Created  int `json:"created"`
	Enabled  int `json:"enabled"`
	Disabled int `json:"disabled"`
	Skipped  int `json:"skipped"`
}

type LDAPService struct {
	db        *gorm.DB
	clients   *ClientService
	reconcile *ReconcileService
	syncMu    sync.Mutex
}

func NewLDAPService(gdb *gorm.DB, clients *ClientService, reconcile *ReconcileService) *LDAPService {
	return &LDAPService{
		db:        gdb,
		clients:   clients,
		reconcile: reconcile,
	}
}

func defaultLDAPSettings() LDAPSettings {
	return LDAPSettings{
		Port:                389,
		UserFilter:          "(objectClass=inetOrgPerson)",
		EmailAttr:           "mail",
		TruthyValues:        "true,1,yes,active,enabled",
		SyncIntervalMinutes: 60,
		AutoCreate:          true,
		AutoDisable:         true,
		DefaultInboundIDs:   []uint{},
	}
}

func (s *LDAPService) loadRawSettings() (LDAPSettings, error) {
	cfg := defaultLDAPSettings()
	var row model.Setting
	err := s.db.Where("key = ?", ldapSettingsKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if strings.TrimSpace(row.Value) != "" {
		_ = json.Unmarshal([]byte(row.Value), &cfg)
	}
	if cfg.Port <= 0 {
		if cfg.UseTLS {
			cfg.Port = 636
		} else {
			cfg.Port = 389
		}
	}
	if strings.TrimSpace(cfg.UserFilter) == "" {
		cfg.UserFilter = "(objectClass=inetOrgPerson)"
	}
	if strings.TrimSpace(cfg.EmailAttr) == "" {
		cfg.EmailAttr = "mail"
	}
	if strings.TrimSpace(cfg.TruthyValues) == "" {
		cfg.TruthyValues = "true,1,yes,active,enabled"
	}
	if cfg.DefaultInboundIDs == nil {
		cfg.DefaultInboundIDs = []uint{}
	}
	return cfg, nil
}

func (s *LDAPService) saveRawSettings(cfg LDAPSettings) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&model.Setting{Key: ldapSettingsKey, Value: string(raw)}).Error
}

func (s *LDAPService) GetSettings() (LDAPSettings, error) {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return cfg, err
	}
	cfg.BindPassword = maskIfSet(cfg.BindPassword)
	return cfg, nil
}

func (s *LDAPService) UpdateSettings(in LDAPSettings) (LDAPSettings, error) {
	existing, err := s.loadRawSettings()
	if err != nil {
		return LDAPSettings{}, err
	}
	if in.Port < 0 || in.Port > 65535 {
		return LDAPSettings{}, errors.New("LDAP port must be between 1 and 65535")
	}
	if in.SyncIntervalMinutes < 0 || in.SyncIntervalMinutes > 10080 {
		return LDAPSettings{}, errors.New("syncIntervalMinutes must be between 0 and 10080")
	}
	if in.DefaultTotalGB < 0 || in.DefaultExpiryDays < 0 {
		return LDAPSettings{}, errors.New("defaultTotalGB and defaultExpiryDays must not be negative")
	}
	if strings.TrimSpace(in.UserFilter) != "" {
		if _, ferr := encodeLDAPFilter(in.UserFilter); ferr != nil {
			return LDAPSettings{}, fmt.Errorf("invalid LDAP filter: %w", ferr)
		}
	}

	if err := validateLDAPSecretReuse(existing, in, in.BindPassword, in.ClearBindPassword); err != nil {
		return LDAPSettings{}, err
	}

	next := in
	next.Host = strings.TrimSpace(in.Host)
	next.BindDN = strings.TrimSpace(in.BindDN)
	next.BaseDN = strings.TrimSpace(in.BaseDN)
	next.UserFilter = strings.TrimSpace(in.UserFilter)
	next.EmailAttr = strings.TrimSpace(in.EmailAttr)
	next.FlagAttr = strings.TrimSpace(in.FlagAttr)
	next.TruthyValues = strings.TrimSpace(in.TruthyValues)
	next.BindPassword = preserveSecretOrKeepBlank(in.BindPassword, existing.BindPassword, in.ClearBindPassword)
	next.ClearBindPassword = false
	next.DefaultInboundIDs = dedupeUints(in.DefaultInboundIDs)
	next.LastSyncAt = existing.LastSyncAt
	next.LastSyncError = existing.LastSyncError
	next.LastSyncSummary = existing.LastSyncSummary

	if err := s.saveRawSettings(next); err != nil {
		return LDAPSettings{}, err
	}
	return s.GetSettings()
}

func (s *LDAPService) fetchEntries(ctx context.Context, cfg LDAPSettings, limit int) ([]ldapEntry, error) {
	if strings.TrimSpace(cfg.Host) == "" {
		return nil, errors.New("LDAP host is required")
	}
	if strings.TrimSpace(cfg.BaseDN) == "" {
		return nil, errors.New("LDAP baseDN is required")
	}
	conn, err := dialLDAP(ctx, cfg.Host, cfg.Port, cfg.UseTLS, cfg.StartTLS, cfg.InsecureSkipVerify)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if err := conn.SimpleBind(cfg.BindDN, cfg.BindPassword); err != nil {
		return nil, err
	}
	attrs := []string{cfg.EmailAttr}
	if cfg.FlagAttr != "" {
		attrs = append(attrs, cfg.FlagAttr)
	}
	return conn.Search(cfg.BaseDN, cfg.UserFilter, attrs, limit)
}

func (s *LDAPService) TestConnection(ctx context.Context, in *LDAPSettings) (*LDAPTestResult, error) {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return nil, err
	}
	if in != nil {
		if err := validateLDAPSecretReuse(cfg, *in, in.BindPassword, in.ClearBindPassword); err != nil {
			return nil, err
		}
		merged := *in
		merged.BindPassword = preserveSecretOrKeepBlank(in.BindPassword, cfg.BindPassword, in.ClearBindPassword)
		merged.ClearBindPassword = false
		if merged.Port <= 0 {
			if merged.UseTLS {
				merged.Port = 636
			} else {
				merged.Port = 389
			}
		}
		if strings.TrimSpace(merged.UserFilter) == "" {
			merged.UserFilter = "(objectClass=inetOrgPerson)"
		}
		if strings.TrimSpace(merged.EmailAttr) == "" {
			merged.EmailAttr = "mail"
		}
		cfg = merged
	}
	entries, err := s.fetchEntries(ctx, cfg, 10)
	if err != nil {
		return nil, err
	}
	samples := make([]string, 0, len(entries))
	for _, e := range entries {
		if email := strings.TrimSpace(e.GetAttributeValue(cfg.EmailAttr)); email != "" {
			samples = append(samples, email)
		}
	}
	return &LDAPTestResult{Matched: len(entries), Samples: samples}, nil
}

func effectiveLDAPPort(cfg LDAPSettings) int {
	if cfg.Port > 0 {
		return cfg.Port
	}
	if cfg.UseTLS {
		return 636
	}
	return 389
}

func validateLDAPSecretReuse(existing, next LDAPSettings, incomingPassword string, clear bool) error {
	if !isBlankOrMaskedSecretReuse(incomingPassword, existing.BindPassword, clear) {
		return nil
	}
	if strings.TrimSpace(next.Host) == "" && strings.TrimSpace(incomingPassword) == "" {
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(next.Host), strings.TrimSpace(existing.Host)) ||
		effectiveLDAPPort(next) != effectiveLDAPPort(existing) ||
		strings.TrimSpace(next.BindDN) != strings.TrimSpace(existing.BindDN) ||
		(existing.UseTLS && !next.UseTLS) ||
		(!existing.UseTLS && existing.StartTLS && !next.UseTLS && !next.StartTLS) ||
		(!existing.InsecureSkipVerify && next.InsecureSkipVerify) {
		return errors.New("bindPassword must be re-entered when changing LDAP host, port, bindDN, or lowering TLS security")
	}
	return nil
}

func evaluateLDAPFlag(val, truthyCSV string, invert bool) bool {
	norm := strings.ToLower(strings.TrimSpace(val))
	matched := false
	for _, item := range strings.Split(truthyCSV, ",") {
		if strings.ToLower(strings.TrimSpace(item)) == norm && norm != "" {
			matched = true
			break
		}
	}
	if invert {
		return !matched
	}
	return matched
}

func (s *LDAPService) SyncNow(ctx context.Context) (*LDAPSyncReport, error) {
	if !s.syncMu.TryLock() {
		return nil, errors.New("LDAP sync is already in progress")
	}
	defer s.syncMu.Unlock()

	cfg, err := s.loadRawSettings()
	if err != nil {
		return nil, err
	}
	entries, err := s.fetchEntries(ctx, cfg, 0)
	if err != nil {
		cfg.LastSyncAt = time.Now().UnixMilli()
		cfg.LastSyncError = err.Error()
		_ = s.saveRawSettings(cfg)
		return nil, err
	}

	report := &LDAPSyncReport{Scanned: len(entries)}
	seenEmails := make(map[string]bool, len(entries))
	affectedNodes := make(map[uint]struct{})
	markClientNodes := func(clientID uint) {
		var ibIDs []uint
		_ = s.db.Model(&model.ClientInbound{}).Where("client_id = ?", clientID).Pluck("inbound_id", &ibIDs).Error
		if len(ibIDs) == 0 {
			return
		}
		var nodeIDs []uint
		_ = s.db.Model(&model.Inbound{}).Where("id IN ?", ibIDs).Distinct().Pluck("node_id", &nodeIDs).Error
		for _, nid := range nodeIDs {
			affectedNodes[nid] = struct{}{}
		}
	}

	var existingClients []model.Client
	if err := s.db.Find(&existingClients).Error; err != nil {
		return nil, err
	}
	byEmail := make(map[string]model.Client, len(existingClients))
	for _, cl := range existingClients {
		byEmail[strings.ToLower(cl.Email)] = cl
	}

	for _, entry := range entries {
		email := strings.TrimSpace(entry.GetAttributeValue(cfg.EmailAttr))
		if email == "" || validateIdentifier("email", email) != nil {
			report.Skipped++
			continue
		}
		key := strings.ToLower(email)
		desiredEnabled := true
		if cfg.FlagAttr != "" {
			desiredEnabled = evaluateLDAPFlag(entry.GetAttributeValue(cfg.FlagAttr), cfg.TruthyValues, cfg.InvertFlag)
		}
		seenEmails[key] = desiredEnabled

		existing, exists := byEmail[key]
		if !exists {
			if !cfg.AutoCreate || !desiredEnabled {
				report.Skipped++
				continue
			}
			var expiryMs int64
			if cfg.DefaultExpiryDays > 0 {
				expiryMs = time.Now().Add(time.Duration(cfg.DefaultExpiryDays) * 24 * time.Hour).UnixMilli()
			}
			en := true
			created, cerr := s.clients.CreateClientWithoutReconcile(ctx, ClientInput{
				Email:      email,
				TotalBytes: cfg.DefaultTotalGB * 1024 * 1024 * 1024,
				ExpiryTime: expiryMs,
				Enable:     &en,
				Comment:    "ldap",
				InboundIDs: cfg.DefaultInboundIDs,
			})
			if cerr != nil {
				slog.Warn("ldap create client failed", "email", email, "err", cerr)
				report.Skipped++
				continue
			}
			byEmail[key] = *created
			report.Created++
			markClientNodes(created.ID)
			continue
		}

		// Only toggle existing clients that are LDAP-managed or explicitly toggled by flagAttr.
		if strings.HasPrefix(strings.ToLower(existing.Comment), "ldap") || cfg.FlagAttr != "" {
			if !desiredEnabled && !cfg.AutoDisable || existing.LDAPDisabled == !desiredEnabled {
				continue
			}
			changed, err := setLDAPAccess(s.db.WithContext(ctx), existing.ID, desiredEnabled)
			if err != nil {
				slog.Warn("ldap update client failed", "email", email, "err", err)
				report.Skipped++
				continue
			}
			if changed {
				if desiredEnabled {
					report.Enabled++
				} else {
					report.Disabled++
				}
				markClientNodes(existing.ID)
			}
		}
	}

	if cfg.AutoDisable {
		for key, cl := range byEmail {
			if cl.LDAPDisabled || !strings.HasPrefix(strings.ToLower(cl.Comment), "ldap") {
				continue
			}
			if _, present := seenEmails[key]; !present {
				changed, err := setLDAPAccess(s.db.WithContext(ctx), cl.ID, false)
				if err != nil {
					slog.Warn("ldap disable removed client failed", "email", cl.Email, "err", err)
					continue
				}
				if changed {
					report.Disabled++
					markClientNodes(cl.ID)
				}
			}
		}
	}

	if len(affectedNodes) > 0 && s.reconcile != nil {
		nids := make([]uint, 0, len(affectedNodes))
		for nid := range affectedNodes {
			nids = append(nids, nid)
		}
		_ = reconcileNodes(ctx, s.db, s.reconcile, nids)
	}

	cfg.LastSyncAt = time.Now().UnixMilli()
	cfg.LastSyncError = ""
	cfg.LastSyncSummary = fmt.Sprintf("scanned=%d created=%d enabled=%d disabled=%d skipped=%d",
		report.Scanned, report.Created, report.Enabled, report.Disabled, report.Skipped)
	_ = s.saveRawSettings(cfg)
	return report, nil
}

func (s *LDAPService) RunScheduledIfDue(ctx context.Context) {
	cfg, err := s.loadRawSettings()
	if err != nil || !cfg.Enabled || cfg.SyncIntervalMinutes <= 0 {
		return
	}
	interval := time.Duration(cfg.SyncIntervalMinutes) * time.Minute
	if cfg.LastSyncAt > 0 && time.Since(time.UnixMilli(cfg.LastSyncAt)) < interval {
		return
	}
	if _, err := s.SyncNow(ctx); err != nil {
		slog.Warn("scheduled LDAP sync failed", "err", err)
	}
}
