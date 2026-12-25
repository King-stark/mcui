package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/netutil"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	backupSettingsKey = "backup_settings"
	backupMagicHeader = "MCUIBAK1"
	maxRestoreBytes   = 256 << 20 // 256 MiB extracted cap
	secretMaskValue   = "********"
)

type BackupSettings struct {
	Enabled                bool   `json:"enabled"`
	Schedule               string `json:"schedule"` // off | daily | weekly
	Target                 string `json:"target"`   // s3 | webdav | telegram
	EncryptPassphrase      string `json:"encryptPassphrase,omitempty"`
	ClearEncryptPassphrase bool   `json:"clearEncryptPassphrase,omitempty"`

	S3Endpoint       string `json:"s3Endpoint,omitempty"`
	S3Region         string `json:"s3Region,omitempty"`
	S3Bucket         string `json:"s3Bucket,omitempty"`
	S3Prefix         string `json:"s3Prefix,omitempty"`
	S3AccessKey      string `json:"s3AccessKey,omitempty"`
	S3SecretKey      string `json:"s3SecretKey,omitempty"`
	ClearS3SecretKey bool   `json:"clearS3SecretKey,omitempty"`
	S3PathStyle      bool   `json:"s3PathStyle"`

	WebDAVURL           string `json:"webdavUrl,omitempty"`
	WebDAVUsername      string `json:"webdavUsername,omitempty"`
	WebDAVPassword      string `json:"webdavPassword,omitempty"`
	ClearWebDAVPassword bool   `json:"clearWebdavPassword,omitempty"`

	TelegramBotToken      string `json:"telegramBotToken,omitempty"`
	ClearTelegramBotToken bool   `json:"clearTelegramBotToken,omitempty"`
	TelegramChatID        string `json:"telegramChatId,omitempty"`

	LastBackupAt    int64  `json:"lastBackupAt"`
	LastBackupError string `json:"lastBackupError,omitempty"`
	LastBackupFile  string `json:"lastBackupFile,omitempty"`
}

type BackupManifest struct {
	FormatVersion int   `json:"formatVersion"`
	CreatedAt     int64 `json:"createdAt"`
	HasACME       bool  `json:"hasAcme"`
}

type RestoreReport struct {
	Nodes        int  `json:"nodes"`
	Inbounds     int  `json:"inbounds"`
	Clients      int  `json:"clients"`
	Certificates int  `json:"certificates"`
	ACMERestored bool `json:"acmeRestored"`
}

type BackupService struct {
	db               *gorm.DB
	dataDir          string
	mu               sync.Mutex
	schedMu          sync.Mutex
	schedRunning     bool
	lastSchedAttempt time.Time
	httpClient       *http.Client
}

func NewBackupService(gdb *gorm.DB, dataDir string) *BackupService {
	return &BackupService{
		db:         gdb,
		dataDir:    dataDir,
		httpClient: netutil.NewDynamicSafeHTTPClient(60*time.Second, netutil.IntegrationPolicy, false),
	}
}

func (s *BackupService) acmeDir() string {
	if strings.TrimSpace(s.dataDir) == "" {
		return filepath.Join("bin", "acme")
	}
	return filepath.Join(s.dataDir, "acme")
}

func (s *BackupService) loadRawSettings() (BackupSettings, error) {
	cfg := BackupSettings{
		Schedule: "off",
		Target:   "s3",
		S3Region: "us-east-1",
	}
	var row model.Setting
	err := s.db.Where("key = ?", backupSettingsKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if strings.TrimSpace(row.Value) != "" {
		_ = json.Unmarshal([]byte(row.Value), &cfg)
	}
	if cfg.Schedule == "" {
		cfg.Schedule = "off"
	}
	if cfg.Target == "" {
		cfg.Target = "s3"
	}
	if cfg.S3Region == "" {
		cfg.S3Region = "us-east-1"
	}
	return cfg, nil
}

func (s *BackupService) saveRawSettings(cfg BackupSettings) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&model.Setting{Key: backupSettingsKey, Value: string(raw)}).Error
}

func maskIfSet(val string) string {
	if strings.TrimSpace(val) == "" {
		return ""
	}
	return secretMaskValue
}

func preserveSecret(incoming, existing string) string {
	trimmed := strings.TrimSpace(incoming)
	if trimmed == secretMaskValue {
		return existing
	}
	return trimmed
}

func (s *BackupService) GetSettings() (BackupSettings, error) {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return cfg, err
	}
	cfg.EncryptPassphrase = maskIfSet(cfg.EncryptPassphrase)
	cfg.S3SecretKey = maskIfSet(cfg.S3SecretKey)
	cfg.WebDAVPassword = maskIfSet(cfg.WebDAVPassword)
	cfg.TelegramBotToken = maskIfSet(cfg.TelegramBotToken)
	return cfg, nil
}

func (s *BackupService) UpdateSettings(in BackupSettings) (BackupSettings, error) {
	existing, err := s.loadRawSettings()
	if err != nil {
		return BackupSettings{}, err
	}
	switch in.Schedule {
	case "", "off", "daily", "weekly":
		if in.Schedule == "" {
			in.Schedule = "off"
		}
	default:
		return BackupSettings{}, errors.New("schedule must be off, daily, or weekly")
	}
	switch in.Target {
	case "", "s3", "webdav", "telegram":
		if in.Target == "" {
			in.Target = "s3"
		}
	default:
		return BackupSettings{}, errors.New("target must be s3, webdav, or telegram")
	}

	if strings.TrimSpace(in.S3Endpoint) != "" {
		if _, uerr := netutil.ValidateHTTPURL(in.S3Endpoint, false); uerr != nil {
			return BackupSettings{}, errors.New("s3Endpoint must be a valid http or https URL")
		}
	}
	if strings.TrimSpace(in.WebDAVURL) != "" {
		if _, uerr := netutil.ValidateHTTPURL(in.WebDAVURL, false); uerr != nil {
			return BackupSettings{}, errors.New("webdavUrl must be a valid http or https URL")
		}
	}
	if isBlankOrMaskedSecretReuse(in.S3SecretKey, existing.S3SecretKey, in.ClearS3SecretKey) {
		if strings.TrimSpace(in.S3Endpoint) != "" || strings.TrimSpace(in.S3SecretKey) == secretMaskValue {
			if normalizedEndpointKey(in.S3Endpoint) != normalizedEndpointKey(existing.S3Endpoint) ||
				strings.TrimSpace(in.S3Bucket) != strings.TrimSpace(existing.S3Bucket) ||
				strings.TrimSpace(in.S3AccessKey) != strings.TrimSpace(existing.S3AccessKey) ||
				in.S3PathStyle != existing.S3PathStyle {
				return BackupSettings{}, errors.New("s3SecretKey must be re-entered when changing S3 endpoint, bucket, access key, or path style")
			}
		}
	}
	if isBlankOrMaskedSecretReuse(in.WebDAVPassword, existing.WebDAVPassword, in.ClearWebDAVPassword) {
		if strings.TrimSpace(in.WebDAVURL) != "" || strings.TrimSpace(in.WebDAVPassword) == secretMaskValue {
			if normalizedEndpointKey(in.WebDAVURL) != normalizedEndpointKey(existing.WebDAVURL) ||
				strings.TrimSpace(in.WebDAVUsername) != strings.TrimSpace(existing.WebDAVUsername) {
				return BackupSettings{}, errors.New("webdavPassword must be re-entered when changing WebDAV URL or username")
			}
		}
	}
	if !in.ClearTelegramBotToken && strings.TrimSpace(in.TelegramBotToken) != "" && strings.TrimSpace(in.TelegramBotToken) != secretMaskValue {
		if err := validateTelegramBotToken(in.TelegramBotToken); err != nil {
			return BackupSettings{}, err
		}
	}

	next := in
	next.EncryptPassphrase = preserveSecretOrKeepBlank(in.EncryptPassphrase, existing.EncryptPassphrase, in.ClearEncryptPassphrase)
	next.S3SecretKey = preserveSecretOrKeepBlank(in.S3SecretKey, existing.S3SecretKey, in.ClearS3SecretKey)
	next.WebDAVPassword = preserveSecretOrKeepBlank(in.WebDAVPassword, existing.WebDAVPassword, in.ClearWebDAVPassword)
	next.TelegramBotToken = preserveSecretOrKeepBlank(in.TelegramBotToken, existing.TelegramBotToken, in.ClearTelegramBotToken)
	next.ClearEncryptPassphrase = false
	next.ClearS3SecretKey = false
	next.ClearWebDAVPassword = false
	next.ClearTelegramBotToken = false
	next.LastBackupAt = existing.LastBackupAt
	next.LastBackupError = existing.LastBackupError
	next.LastBackupFile = existing.LastBackupFile

	if err := s.saveRawSettings(next); err != nil {
		return BackupSettings{}, err
	}
	return s.GetSettings()
}

// ExportSnapshot produces a consistent online SQLite VACUUM INTO snapshot + ACME directory archive.
// When passphrase is non-empty, the archive is encrypted using PBKDF2-SHA256 + AES-256-GCM.
func (s *BackupService) ExportSnapshot(ctx context.Context, passphrase string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tmpDir, err := os.MkdirTemp("", "mcui-backup-*")
	if err != nil {
		return nil, "", fmt.Errorf("create temp backup dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	dbSnapshotPath := filepath.Join(tmpDir, "mcui.db")
	escaped := strings.ReplaceAll(filepath.ToSlash(dbSnapshotPath), "'", "''")
	if err := s.db.WithContext(ctx).Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped)).Error; err != nil {
		return nil, "", fmt.Errorf("sqlite online backup (VACUUM INTO): %w", err)
	}

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	acmeRoot := s.acmeDir()
	hasACME := false
	if st, err := os.Stat(acmeRoot); err == nil && st.IsDir() {
		hasACME = true
	}

	manifestBytes, _ := json.Marshal(BackupManifest{
		FormatVersion: 1,
		CreatedAt:     time.Now().UTC().UnixMilli(),
		HasACME:       hasACME,
	})
	if err := writeTarBytes(tw, "manifest.json", manifestBytes, 0o600); err != nil {
		return nil, "", err
	}
	if err := writeTarFile(tw, "mcui.db", dbSnapshotPath, 0o600); err != nil {
		return nil, "", err
	}

	if hasACME {
		err = filepath.WalkDir(acmeRoot, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(acmeRoot, p)
			if err != nil {
				return err
			}
			tarName := path.Join("acme", filepath.ToSlash(rel))
			return writeTarFile(tw, tarName, p, 0o600)
		})
		if err != nil {
			return nil, "", fmt.Errorf("archive acme directory: %w", err)
		}
	}

	if err := tw.Close(); err != nil {
		return nil, "", err
	}
	if err := gz.Close(); err != nil {
		return nil, "", err
	}

	ts := time.Now().UTC().Format("20060102-150405")
	raw := buf.Bytes()
	if strings.TrimSpace(passphrase) != "" {
		enc, err := encryptBackupBytes(raw, passphrase)
		if err != nil {
			return nil, "", err
		}
		return enc, fmt.Sprintf("mcui-backup-%s.mcui.bak", ts), nil
	}
	return raw, fmt.Sprintf("mcui-backup-%s.tar.gz", ts), nil
}

// RestoreSnapshot validates and restores a previously exported backup archive into the live DB and ACME directory.
func (s *BackupService) RestoreSnapshot(ctx context.Context, raw []byte, passphrase string) (*RestoreReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(raw) == 0 {
		return nil, errors.New("backup payload is empty")
	}

	payload := raw
	if bytes.HasPrefix(raw, []byte(backupMagicHeader)) {
		if strings.TrimSpace(passphrase) == "" {
			return nil, errors.New("passphrase is required to decrypt this backup")
		}
		var err error
		payload, err = decryptBackupBytes(raw, passphrase)
		if err != nil {
			return nil, err
		}
	}

	tmpDir, err := os.MkdirTemp("", "mcui-restore-*")
	if err != nil {
		return nil, fmt.Errorf("create temp restore dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("invalid backup archive: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var totalExtracted int64
	var hasDB bool
	var hasACME bool

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read backup archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := path.Clean("/" + hdr.Name)
		clean = strings.TrimPrefix(clean, "/")
		if clean == "" || strings.HasPrefix(clean, "..") || strings.Contains(clean, "\\") {
			return nil, fmt.Errorf("unsafe archive entry path: %q", hdr.Name)
		}
		if hdr.Size < 0 || totalExtracted+hdr.Size > maxRestoreBytes {
			return nil, errors.New("backup archive exceeds maximum allowed size")
		}
		totalExtracted += hdr.Size

		destPath := filepath.Join(tmpDir, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
			return nil, err
		}
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, err
		}
		if _, err := io.Copy(out, io.LimitReader(tr, hdr.Size)); err != nil {
			_ = out.Close()
			return nil, err
		}
		_ = out.Close()

		if clean == "mcui.db" {
			hasDB = true
		}
		if strings.HasPrefix(clean, "acme/") {
			hasACME = true
		}
	}

	if !hasDB {
		return nil, errors.New("backup archive does not contain mcui.db")
	}

	snapDBPath := filepath.Join(tmpDir, "mcui.db")
	snapDB, err := gorm.Open(sqlite.Open(snapDBPath+"?mode=ro"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open snapshot sqlite: %w", err)
	}
	if sqlDB, err := snapDB.DB(); err == nil {
		defer sqlDB.Close()
	}

	var users []model.User
	if err := snapDB.Find(&users).Error; err != nil || len(users) == 0 {
		return nil, errors.New("snapshot database is missing valid admin users")
	}

	var (
		nodes          []model.Node
		nodeCores      []model.NodeCore
		inbounds       []model.Inbound
		clients        []model.Client
		clientInbounds []model.ClientInbound
		settings       []model.Setting
		xrayCfgs       []model.NodeXrayConfig
		singboxCfgs    []model.NodeSingboxConfig
		certs          []model.ManagedCertificate
		trafficStats   []model.TrafficStat
		uptimeStats    []model.NodeUptimeStat
		performance    []model.NodePerformance
		hostRules      []model.InboundHostRule
		realityWatches []model.RealityWatch
		apiTokens      []model.APIToken
		auditLogs      []model.AuditLog
		subLogs        []model.SubAccessLog
		subGroups      []model.SubscriptionGroup
		subTemplates   []model.SubscriptionTemplate
		subRemotes     []model.SubscriptionRemote
		subProfiles    []model.SubscriptionProfile
	)
	// Older snapshots may lack newer tables. Read every present table before
	// touching live data; a scan error must not turn into an empty restore.
	for _, rows := range []any{
		&subGroups, &subTemplates, &subRemotes, &subProfiles, &nodes, &nodeCores, &inbounds,
		&clients, &clientInbounds, &settings, &xrayCfgs, &singboxCfgs, &certs,
		&trafficStats, &uptimeStats, &performance, &hostRules, &realityWatches, &apiTokens,
		&auditLogs, &subLogs,
	} {
		if snapDB.Migrator().HasTable(rows) {
			if err := snapDB.Find(rows).Error; err != nil {
				return nil, fmt.Errorf("read snapshot %T: %w", rows, err)
			}
		}
	}

	for i := range clients {
		if !clients[i].Enable && clients[i].DisableReason == "" {
			clients[i].DisableReason = "unknown"
		}
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tables := []any{
			&model.SubscriptionProfile{},
			&model.SubscriptionRemote{},
			&model.SubscriptionTemplate{},
			&model.SubscriptionGroup{},
			&model.ClientInbound{},
			&model.InboundHostRule{},
			&model.RealityWatch{},
			&model.APIToken{},
			&model.NodeCore{},
			&model.NodeXrayConfig{},
			&model.NodeSingboxConfig{},
			&model.Inbound{},
			&model.Client{},
			&model.Node{},
			&model.ManagedCertificate{},
			&model.Setting{},
			&model.User{},
			&model.TrafficStat{},
			&model.NodeUptimeStat{},
			&model.NodePerformance{},
			&model.AuditLog{},
			&model.SubAccessLog{},
		}
		for _, tbl := range tables {
			if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(tbl).Error; err != nil {
				return err
			}
		}
		if len(users) > 0 {
			for i := range users {
				users[i].SessionEpoch++
			}
			if err := tx.Create(&users).Error; err != nil {
				return err
			}
		}
		if len(settings) > 0 {
			if err := tx.Create(&settings).Error; err != nil {
				return err
			}
		}
		if len(nodes) > 0 {
			for i := range nodes {
				nodes[i].ConfigDirty = true
			}
			if err := insertFlags(tx, nodes, "enabled", func(n *model.Node) (uint, *bool) { return n.ID, &n.Enabled }); err != nil {
				return err
			}
		}
		if len(nodeCores) > 0 {
			if err := tx.Create(&nodeCores).Error; err != nil {
				return err
			}
		}
		if len(inbounds) > 0 {
			if err := tx.Create(&inbounds).Error; err != nil {
				return err
			}
		}
		if len(clients) > 0 {
			if err := tx.Create(&clients).Error; err != nil {
				return err
			}
		}
		if len(clientInbounds) > 0 {
			if err := tx.Create(&clientInbounds).Error; err != nil {
				return err
			}
		}
		if len(subGroups) > 0 {
			if err := tx.CreateInBatches(&subGroups, 200).Error; err != nil {
				return err
			}
		}
		if len(subTemplates) > 0 {
			if err := tx.CreateInBatches(&subTemplates, 200).Error; err != nil {
				return err
			}
		}
		if len(subRemotes) > 0 {
			if err := tx.CreateInBatches(&subRemotes, 200).Error; err != nil {
				return err
			}
		}
		if len(subProfiles) > 0 {
			if err := tx.CreateInBatches(&subProfiles, 200).Error; err != nil {
				return err
			}
		}
		if len(xrayCfgs) > 0 {
			if err := tx.Create(&xrayCfgs).Error; err != nil {
				return err
			}
		}
		if len(singboxCfgs) > 0 {
			if err := tx.Create(&singboxCfgs).Error; err != nil {
				return err
			}
		}
		if len(certs) > 0 {
			if err := tx.Create(&certs).Error; err != nil {
				return err
			}
		}
		if len(trafficStats) > 0 {
			if err := tx.CreateInBatches(&trafficStats, 200).Error; err != nil {
				return err
			}
		}
		if len(performance) > 0 {
			if err := tx.CreateInBatches(&performance, 200).Error; err != nil {
				return err
			}
		}
		if len(uptimeStats) > 0 {
			if err := tx.CreateInBatches(&uptimeStats, 200).Error; err != nil {
				return err
			}
		}
		if err := insertFlags(tx, hostRules, "enable", hostRuleFlag); err != nil {
			return err
		}
		if err := insertFlags(tx, realityWatches, "auto_switch", watchFlag); err != nil {
			return err
		}
		if err := insertFlags(tx, apiTokens, "enabled", func(t *model.APIToken) (uint, *bool) { return t.ID, &t.Enabled }); err != nil {
			return err
		}
		if err := insertFlags(tx, auditLogs, "success", auditFlag); err != nil {
			return err
		}
		if len(subLogs) > 0 {
			if err := tx.CreateInBatches(&subLogs, 200).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("restore database tables: %w", err)
	}

	if hasACME {
		srcACME := filepath.Join(tmpDir, "acme")
		dstACME := s.acmeDir()
		parentDir := filepath.Dir(dstACME)
		if err := os.MkdirAll(parentDir, 0o700); err != nil {
			return nil, fmt.Errorf("prepare acme parent directory: %w", err)
		}
		stageACME, err := os.MkdirTemp(parentDir, ".acme-restore-*")
		if err != nil {
			return nil, fmt.Errorf("prepare acme staging directory: %w", err)
		}
		if err := copyDirTree(srcACME, stageACME); err != nil {
			_ = os.RemoveAll(stageACME)
			return nil, fmt.Errorf("stage acme directory: %w", err)
		}
		backupACME := ""
		if _, statErr := os.Stat(dstACME); statErr == nil {
			tmpOld, mkErr := os.MkdirTemp(parentDir, ".acme-backup-*")
			if mkErr != nil {
				_ = os.RemoveAll(stageACME)
				return nil, fmt.Errorf("prepare acme backup directory: %w", mkErr)
			}
			_ = os.RemoveAll(tmpOld)
			if err := os.Rename(dstACME, tmpOld); err != nil {
				_ = os.RemoveAll(stageACME)
				return nil, fmt.Errorf("backup existing acme directory: %w", err)
			}
			backupACME = tmpOld
		}
		if err := os.Rename(stageACME, dstACME); err != nil {
			if backupACME != "" {
				_ = os.Rename(backupACME, dstACME)
			}
			_ = os.RemoveAll(stageACME)
			return nil, fmt.Errorf("activate restored acme directory: %w", err)
		}
		if backupACME != "" {
			_ = os.RemoveAll(backupACME)
		}
	}

	return &RestoreReport{
		Nodes:        len(nodes),
		Inbounds:     len(inbounds),
		Clients:      len(clients),
		Certificates: len(certs),
		ACMERestored: hasACME,
	}, nil
}

func (s *BackupService) RunRemoteBackup(ctx context.Context) (string, error) {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return "", err
	}
	data, filename, err := s.ExportSnapshot(ctx, cfg.EncryptPassphrase)
	if err != nil {
		cfg.LastBackupError = err.Error()
		_ = s.saveRawSettings(cfg)
		return "", err
	}

	var uploadErr error
	switch cfg.Target {
	case "s3":
		uploadErr = s.uploadToS3(ctx, cfg, filename, data)
	case "webdav":
		uploadErr = s.uploadToWebDAV(ctx, cfg, filename, data)
	case "telegram":
		uploadErr = s.uploadToTelegram(ctx, cfg, filename, data)
	default:
		uploadErr = fmt.Errorf("unsupported backup target: %s", cfg.Target)
	}

	if uploadErr != nil {
		safeErr := sanitizeTelegramError(uploadErr)
		cfg.LastBackupError = safeErr.Error()
		_ = s.saveRawSettings(cfg)
		return "", safeErr
	}

	cfg.LastBackupAt = time.Now().UTC().UnixMilli()
	cfg.LastBackupError = ""
	cfg.LastBackupFile = filename
	_ = s.saveRawSettings(cfg)
	return filename, nil
}

func (s *BackupService) RunScheduledIfDue(ctx context.Context) {
	s.schedMu.Lock()
	if s.schedRunning || (!s.lastSchedAttempt.IsZero() && time.Since(s.lastSchedAttempt) < 15*time.Minute) {
		s.schedMu.Unlock()
		return
	}
	s.schedRunning = true
	s.schedMu.Unlock()
	defer func() {
		s.schedMu.Lock()
		s.schedRunning = false
		s.schedMu.Unlock()
	}()

	cfg, err := s.loadRawSettings()
	if err != nil || !cfg.Enabled || cfg.Schedule == "off" {
		return
	}
	var interval time.Duration
	switch cfg.Schedule {
	case "daily":
		interval = 24 * time.Hour
	case "weekly":
		interval = 7 * 24 * time.Hour
	default:
		return
	}
	if cfg.LastBackupAt > 0 && time.Since(time.UnixMilli(cfg.LastBackupAt)) < interval {
		return
	}
	s.schedMu.Lock()
	s.lastSchedAttempt = time.Now()
	s.schedMu.Unlock()
	_, _ = s.RunRemoteBackup(ctx)
}

func (s *BackupService) uploadToWebDAV(ctx context.Context, cfg BackupSettings, filename string, data []byte) error {
	base := strings.TrimRight(strings.TrimSpace(cfg.WebDAVURL), "/")
	if base == "" {
		return errors.New("WebDAV URL is required")
	}
	if _, err := netutil.ValidateHTTPURL(base, false); err != nil {
		return fmt.Errorf("invalid WebDAV URL: %w", err)
	}
	targetURL := base + "/" + url.PathEscape(filename)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if cfg.WebDAVUsername != "" {
		req.SetBasicAuth(cfg.WebDAVUsername, cfg.WebDAVPassword)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("WebDAV upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (s *BackupService) uploadToTelegram(ctx context.Context, cfg BackupSettings, filename string, data []byte) error {
	token := strings.TrimSpace(cfg.TelegramBotToken)
	chatID := strings.TrimSpace(cfg.TelegramChatID)
	if token == "" || chatID == "" {
		return errors.New("Telegram bot token and chat ID are required")
	}
	if err := validateTelegramBotToken(token); err != nil {
		return err
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("chat_id", chatID)
	_ = mw.WriteField("caption", fmt.Sprintf("MCUI 自动备份: %s", filename))
	fw, err := mw.CreateFormFile("document", filename)
	if err != nil {
		return err
	}
	if _, err := fw.Write(data); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}

	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendDocument", token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return sanitizeTelegramError(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return sanitizeTelegramError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("Telegram upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return nil
}

// uploadToS3 uploads using AWS Signature Version 4 (compatible with AWS S3, Cloudflare R2, MinIO, Backblaze B2).
func (s *BackupService) uploadToS3(ctx context.Context, cfg BackupSettings, filename string, data []byte) error {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.S3Endpoint), "/")
	bucket := strings.TrimSpace(cfg.S3Bucket)
	region := strings.TrimSpace(cfg.S3Region)
	if region == "" {
		region = "us-east-1"
	}
	if endpoint == "" || bucket == "" || cfg.S3AccessKey == "" || cfg.S3SecretKey == "" {
		return errors.New("S3 endpoint, bucket, access key, and secret key are required")
	}

	prefix := strings.Trim(strings.TrimSpace(cfg.S3Prefix), "/")
	objectKey := filename
	if prefix != "" {
		objectKey = prefix + "/" + filename
	}

	parsed, err := netutil.ValidateHTTPURL(endpoint, false)
	if err != nil {
		return errors.New("invalid S3 endpoint URL")
	}

	var targetURL string
	var canonicalURI string
	var hostHeader string
	if cfg.S3PathStyle {
		canonicalURI = "/" + bucket + "/" + objectKey
		targetURL = fmt.Sprintf("%s://%s%s", parsed.Scheme, parsed.Host, canonicalURI)
		hostHeader = parsed.Host
	} else {
		hostHeader = bucket + "." + parsed.Host
		canonicalURI = "/" + objectKey
		targetURL = fmt.Sprintf("%s://%s%s", parsed.Scheme, hostHeader, canonicalURI)
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(data)

	headers := map[string]string{
		"host":                 hostHeader,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	headerKeys := make([]string, 0, len(headers))
	for k := range headers {
		headerKeys = append(headerKeys, k)
	}
	sort.Strings(headerKeys)

	var canonicalHeaders strings.Builder
	for _, k := range headerKeys {
		canonicalHeaders.WriteString(k)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(headers[k])
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(headerKeys, ";")
	canonicalRequest := strings.Join([]string{
		http.MethodPut,
		canonicalURI,
		"",
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+cfg.S3SecretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	signature := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		cfg.S3AccessKey, credentialScope, signedHeaders, signature,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Host = hostHeader
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("Authorization", authHeader)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("S3 upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key, msg []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(msg)
	return mac.Sum(nil)
}

// pbkdf2SHA256 derives a 32-byte key from password and salt using RFC 2898 PBKDF2-HMAC-SHA256.
func pbkdf2SHA256(password, salt []byte, iter int) []byte {
	block := make([]byte, len(salt)+4)
	copy(block, salt)
	block[len(salt)+3] = 1
	u := hmacSHA256(password, block)
	out := make([]byte, len(u))
	copy(out, u)
	for i := 1; i < iter; i++ {
		u = hmacSHA256(password, u)
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}

func encryptBackupBytes(plain []byte, passphrase string) ([]byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key := pbkdf2SHA256([]byte(passphrase), salt, 100000)
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plain, []byte(backupMagicHeader))
	var out bytes.Buffer
	out.WriteString(backupMagicHeader)
	out.Write(salt)
	out.Write(nonce)
	out.Write(sealed)
	return out.Bytes(), nil
}

func decryptBackupBytes(enc []byte, passphrase string) ([]byte, error) {
	hdrLen := len(backupMagicHeader)
	if len(enc) < hdrLen+16+12+16 || string(enc[:hdrLen]) != backupMagicHeader {
		return nil, errors.New("invalid encrypted backup header")
	}
	salt := enc[hdrLen : hdrLen+16]
	nonce := enc[hdrLen+16 : hdrLen+28]
	ciphertext := enc[hdrLen+28:]
	key := pbkdf2SHA256([]byte(passphrase), salt, 100000)
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(backupMagicHeader))
	if err != nil {
		return nil, errors.New("failed to decrypt backup: invalid passphrase or corrupted file")
	}
	return plain, nil
}

func writeTarBytes(tw *tar.Writer, name string, data []byte, mode int64) error {
	if err := tw.WriteHeader(&tar.Header{
		Name:    name,
		Mode:    mode,
		Size:    int64(len(data)),
		ModTime: time.Now().UTC(),
	}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func writeTarFile(tw *tar.Writer, name, diskPath string, mode int64) error {
	info, err := os.Stat(diskPath)
	if err != nil {
		return err
	}
	f, err := os.Open(diskPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := tw.WriteHeader(&tar.Header{
		Name:    name,
		Mode:    mode,
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}
