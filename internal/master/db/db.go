package db

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"github.com/hurried9326/mcui/internal/master/model"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(dbPath string) (*gorm.DB, error) {
	dbDir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	_ = os.Chmod(dbDir, 0o700)
	dsn := fmt.Sprintf("%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", dbPath)
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, statErr := os.Stat(p); statErr == nil {
			_ = os.Chmod(p, 0o600)
		}
	}

	if err := gdb.AutoMigrate(
		&model.User{},
		&model.Node{},
		&model.NodeCore{},
		&model.Inbound{},
		&model.Client{},
		&model.ClientInbound{},
		&model.SubscriptionGroup{},
		&model.SubscriptionTemplate{},
		&model.SubscriptionRemote{},
		&model.SubscriptionProfile{},
		&model.Setting{},
		&model.NodeXrayConfig{},
		&model.NodeSingboxConfig{},
		&model.ManagedCertificate{},
		&model.TrafficStat{},
		&model.NodePerformance{},
		&model.NodeUptimeStat{},
		&model.AuditLog{},
		&model.SubAccessLog{},
		&model.InboundHostRule{},
		&model.RealityWatch{},
		&model.APIToken{},
	); err != nil {
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	// A disabled legacy row has no reliable evidence of who disabled it.
	if err := gdb.Model(&model.Client{}).Where("enable = ? AND disable_reason = ''", false).
		UpdateColumn("disable_reason", "unknown").Error; err != nil {
		return nil, fmt.Errorf("migrate disabled clients: %w", err)
	}
	if err := migrateNodeTokenHashIndex(gdb); err != nil {
		return nil, err
	}

	if err := seedDefaultAdmin(gdb); err != nil {
		return nil, err
	}
	return gdb, nil
}

func migrateNodeTokenHashIndex(gdb *gorm.DB) error {
	// Older schemas used a full unique index, which only allowed one unregistered node
	// because every pending node has an empty token hash. Keep hashes unique once issued.
	if err := gdb.Exec(`DROP INDEX IF EXISTS idx_nodes_node_token_hash`).Error; err != nil {
		return fmt.Errorf("drop legacy node token index: %w", err)
	}
	if err := gdb.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_nodes_node_token_hash_nonempty
		ON nodes (node_token_hash) WHERE node_token_hash <> ''`).Error; err != nil {
		return fmt.Errorf("create node token hash index: %w", err)
	}
	return nil
}

func seedDefaultAdmin(gdb *gorm.DB) error {
	var count int64
	if err := gdb.Model(&model.User{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	initialUser := os.Getenv("MCUI_ADMIN_USER")
	if initialUser == "" {
		var err error
		initialUser, err = randomCredential(6)
		if err != nil {
			return fmt.Errorf("generate initial admin username: %w", err)
		}
	}
	initialPass := os.Getenv("MCUI_ADMIN_PASS")
	if initialPass == "" {
		var err error
		initialPass, err = randomCredential(9)
		if err != nil {
			return fmt.Errorf("generate initial admin password: %w", err)
		}
	}
	if len(initialPass) > 72 {
		return fmt.Errorf("MCUI_ADMIN_PASS must not exceed 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(initialPass), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := gdb.Create(&model.User{
		Username:     initialUser,
		PasswordHash: string(hash),
		SessionEpoch: 1,
	}).Error; err != nil {
		return err
	}
	slog.Info("initial administrator credentials", "username", initialUser, "password", initialPass)
	return nil
}

func randomCredential(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
