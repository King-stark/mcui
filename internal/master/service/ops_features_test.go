package service

import (
	"context"
	"encoding/base32"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mcui.db")
	gdb, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return gdb, dir
}

func TestTOTPGenerateAndVerify(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if len(secret) < 16 {
		t.Fatalf("unexpected short secret: %q", secret)
	}
	uri := BuildTOTPURI("MCUI", "admin", secret)
	if uri == "" {
		t.Fatal("empty otpauth URI")
	}
	now := time.Unix(1700000000, 0).UTC()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatalf("decode secret: %v", err)
	}
	counter := uint64(now.UTC().Unix() / totpPeriod)
	validCode := computeTOTP(key, counter)
	if !VerifyTOTPCode(secret, validCode, now) {
		t.Fatalf("VerifyTOTPCode rejected valid code %q", validCode)
	}
	prevCode := computeTOTP(key, counter-1)
	if !VerifyTOTPCode(secret, prevCode, now) {
		t.Fatalf("VerifyTOTPCode rejected -1 step code %q", prevCode)
	}
	if VerifyTOTPCode(secret, "000000", now) && VerifyTOTPCode(secret, "111111", now) {
		t.Fatal("VerifyTOTPCode accepted two distinct invalid codes")
	}
}

func TestClientTrafficAutoResetAndSubIDReset(t *testing.T) {
	gdb, _ := openTestDB(t)
	clientSvc := NewClientService(gdb, nil)

	createdAt := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC).UnixMilli()
	cl := model.Client{
		Email:           "alice@test",
		SubID:           "sub-old-1234",
		UUID:            "11111111-1111-4111-8111-111111111111",
		Password:        "secret-pass",
		TotalBytes:      1024,
		Up:              600,
		Down:            600,
		TrafficReset:    "monthly",
		TrafficResetDay: 1,
		Enable:          false,
		DisableReason:   "quota",
		Alerted80:       true,
		Alerted100:      true,
		CreatedAt:       createdAt,
	}
	if err := gdb.Create(&cl).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	now := time.Date(2026, 2, 1, 0, 5, 0, 0, time.UTC)
	resetIDs, err := clientSvc.ResetDueClients(now)
	if err != nil {
		t.Fatalf("ResetDueClients: %v", err)
	}
	if len(resetIDs) != 1 || resetIDs[0] != cl.ID {
		t.Fatalf("expected client %d to reset, got %v", cl.ID, resetIDs)
	}

	var updated model.Client
	if err := gdb.First(&updated, cl.ID).Error; err != nil {
		t.Fatalf("reload client: %v", err)
	}
	if updated.Up != 0 || updated.Down != 0 || !updated.Enable || updated.Alerted80 || updated.Alerted100 {
		t.Fatalf("client not reset cleanly: %+v", updated)
	}

	// Second call in same cycle must be a no-op
	resetIDs2, err := clientSvc.ResetDueClients(now.Add(2 * time.Hour))
	if err != nil {
		t.Fatalf("second ResetDueClients: %v", err)
	}
	if len(resetIDs2) != 0 {
		t.Fatalf("expected no duplicate reset in same cycle, got %v", resetIDs2)
	}

	// Reset SubID
	rotated, err := clientSvc.ResetClientSubID(context.Background(), cl.ID)
	if err != nil {
		t.Fatalf("ResetClientSubID: %v", err)
	}
	if rotated.SubID == "" || rotated.SubID == "sub-old-1234" {
		t.Fatalf("expected rotated subId, got %q", rotated.SubID)
	}
}

func TestStatsAnalyticsAndUptime(t *testing.T) {
	gdb, _ := openTestDB(t)
	statsSvc := NewStatsService(gdb)

	node := model.Node{Name: "hk-01", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	cl := model.Client{
		Email: "bob@test", SubID: "sub-bob", UUID: "22222222-2222-4222-8222-222222222222",
		Password: "pwd", Enable: true,
	}
	if err := gdb.Create(&cl).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	now := time.Now().UTC()
	if err := RecordTraffic(gdb, now.UnixMilli(), node.ID, 1000, 2000, map[uint][2]int64{cl.ID: {400, 800}}); err != nil {
		t.Fatalf("RecordTraffic: %v", err)
	}
	if err := statsSvc.RecordUptimeSample(now, map[uint]bool{node.ID: true}); err != nil {
		t.Fatalf("RecordUptimeSample 1: %v", err)
	}
	if err := statsSvc.RecordUptimeSample(now, map[uint]bool{node.ID: false}); err != nil {
		t.Fatalf("RecordUptimeSample 2: %v", err)
	}

	ov, err := statsSvc.GetAnalytics("24h")
	if err != nil {
		t.Fatalf("GetAnalytics: %v", err)
	}
	if ov.TotalUp != 1000 || ov.TotalDown != 2000 {
		t.Fatalf("unexpected totals: up=%d down=%d", ov.TotalUp, ov.TotalDown)
	}
	if len(ov.TopNodes) != 1 || ov.TopNodes[0].UptimePct == nil || *ov.TopNodes[0].UptimePct != 50.0 {
		t.Fatalf("unexpected topNodes: %+v", ov.TopNodes)
	}
	if len(ov.TopClients) != 1 || ov.TopClients[0].Total != 1200 {
		t.Fatalf("unexpected topClients: %+v", ov.TopClients)
	}
}

func TestBackupExportAndEncryptedRestore(t *testing.T) {
	gdb, dataDir := openTestDB(t)
	acmeDir := filepath.Join(dataDir, "acme", "cert-1")
	if err := os.MkdirAll(acmeDir, 0o700); err != nil {
		t.Fatalf("mkdir acme: %v", err)
	}
	if err := os.WriteFile(filepath.Join(acmeDir, "account.key"), []byte("secret-key-material"), 0o600); err != nil {
		t.Fatalf("write acme file: %v", err)
	}

	if err := gdb.Create(&model.Node{Name: "jp-01", Enabled: true}).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}

	backupSvc := NewBackupService(gdb, dataDir)
	encBytes, filename, err := backupSvc.ExportSnapshot(context.Background(), "top-secret-pass")
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}
	if filepath.Ext(filename) != ".bak" {
		t.Fatalf("expected .bak filename, got %q", filename)
	}

	// Wrong passphrase must fail
	if _, err := backupSvc.RestoreSnapshot(context.Background(), encBytes, "wrong-pass"); err == nil {
		t.Fatal("expected decryption failure for wrong passphrase")
	}

	// Wipe node and acme file, then restore
	gdb.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Node{})
	_ = os.RemoveAll(filepath.Join(dataDir, "acme"))

	rep, err := backupSvc.RestoreSnapshot(context.Background(), encBytes, "top-secret-pass")
	if err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	if rep.Nodes != 1 || !rep.ACMERestored {
		t.Fatalf("unexpected restore report: %+v", rep)
	}
	restoredKey, err := os.ReadFile(filepath.Join(dataDir, "acme", "cert-1", "account.key"))
	if err != nil || string(restoredKey) != "secret-key-material" {
		t.Fatalf("acme file not restored: %v %q", err, string(restoredKey))
	}
}

func TestImport3xUI(t *testing.T) {
	gdb, dataDir := openTestDB(t)
	node := model.Node{Name: "sg-01", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}

	// Build a minimal 3x-ui x-ui.db fixture
	srcPath := filepath.Join(t.TempDir(), "x-ui.db")
	srcDB, err := gorm.Open(sqlite.Open(srcPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open fixture x-ui.db: %v", err)
	}
	if err := srcDB.Exec(`
		CREATE TABLE inbounds (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			up INTEGER, down INTEGER, remark TEXT, enable BOOLEAN,
			listen TEXT, port INTEGER, protocol TEXT, settings TEXT,
			stream_settings TEXT, tag TEXT, sniffing TEXT
		);
		CREATE TABLE client_traffics (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			inbound_id INTEGER, enable BOOLEAN, email TEXT,
			up INTEGER, down INTEGER, expiry_time INTEGER, total INTEGER, reset INTEGER
		);
	`).Error; err != nil {
		t.Fatalf("create fixture schema: %v", err)
	}
	settingsJSON, _ := json.Marshal(map[string]any{
		"decryption": "none",
		"clients": []map[string]any{
			{
				"id":      "33333333-3333-4333-8333-333333333333",
				"email":   "migrated@3xui",
				"flow":    "xtls-rprx-vision",
				"subId":   "xui-sub-01",
				"totalGB": 10737418240,
				"enable":  true,
			},
		},
	})
	if err := srcDB.Exec(`INSERT INTO inbounds (up, down, remark, enable, listen, port, protocol, settings, stream_settings, tag, sniffing) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		100, 200, "VLESS-443", true, "0.0.0.0", 443, "vless", string(settingsJSON), `{"network":"tcp","security":"none"}`, "inbound-443", `{"enabled":true}`).Error; err != nil {
		t.Fatalf("insert fixture inbound: %v", err)
	}
	if err := srcDB.Exec(`INSERT INTO client_traffics (inbound_id, enable, email, up, down, expiry_time, total, reset) VALUES (1, 1, 'migrated@3xui', 50, 150, 0, 10737418240, 30)`).Error; err != nil {
		t.Fatalf("insert fixture client traffic: %v", err)
	}
	if sqlDB, err := srcDB.DB(); err == nil {
		_ = sqlDB.Close()
	}

	raw, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read fixture bytes: %v", err)
	}

	backupSvc := NewBackupService(gdb, dataDir)
	rep, err := backupSvc.Import3xUI(context.Background(), raw, node.ID, proto.CoreXray)
	if err != nil {
		t.Fatalf("Import3xUI: %v", err)
	}
	if rep.InboundsImported != 1 || rep.ClientsImported != 1 || rep.BindingsCreated != 1 {
		t.Fatalf("unexpected import report: %+v", rep)
	}
	var cl model.Client
	if err := gdb.Where("email = ?", "migrated@3xui").First(&cl).Error; err != nil {
		t.Fatalf("find migrated client: %v", err)
	}
	if cl.Up != 50 || cl.Down != 150 || cl.TrafficReset != "monthly" {
		t.Fatalf("unexpected migrated client state: %+v", cl)
	}
}

func TestNormalizePanelBasePath(t *testing.T) {
	if got, err := NormalizePanelBasePath("panel-abc/"); err != nil || got != "/panel-abc" {
		t.Fatalf("expected /panel-abc, got %q err=%v", got, err)
	}
	if _, err := NormalizePanelBasePath("/api/secret"); err == nil {
		t.Fatal("expected reserved path /api/secret to be rejected")
	}
}

func TestNormalizeSubPathAndSecurityConflict(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"", DefaultSubPath, false},
		{"/", DefaultSubPath, false},
		{"sub", "/sub", false},
		{"s/feed/", "/s/feed", false},
		{"/api/sub", "", true},
		{"/assets/sub", "", true},
		{"/../sub", "", true},
		{"/sub?a=1", "", true},
	} {
		got, err := NormalizeSubPath(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Fatalf("NormalizeSubPath(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
		}
		if err == nil && got != tc.want {
			t.Fatalf("NormalizeSubPath(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	gdb, err := db.Open(filepath.Join(t.TempDir(), "sec.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	auditSvc := NewAuditService(gdb)
	defCfg, err := auditSvc.GetSecuritySettings()
	if err != nil {
		t.Fatalf("GetSecuritySettings: %v", err)
	}
	if defCfg.SubPath != DefaultSubPath {
		t.Fatalf("default SubPath = %q, want %q", defCfg.SubPath, DefaultSubPath)
	}

	updated, err := auditSvc.UpdateSecuritySettings(SecuritySettings{
		PanelBasePath:      "/panel-abc",
		SubPath:            "feed/v1/",
		SubBaseURL:         "https://sub.example.com:2096/",
		SubRateLimitPerMin: 60,
		SubLogEnabled:      true,
	})
	if err != nil {
		t.Fatalf("UpdateSecuritySettings: %v", err)
	}
	if updated.SubPath != "/feed/v1" || updated.SubBaseURL != "https://sub.example.com:2096" {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}

	if _, err := auditSvc.UpdateSecuritySettings(SecuritySettings{
		PanelBasePath: "/feed",
		SubPath:       "/feed/v1",
	}); err == nil {
		t.Fatal("expected conflicting panelBasePath and subPath to be rejected")
	}
}

func TestNotificationSettingsOfflineGracePeriod(t *testing.T) {
	gdb, _ := openTestDB(t)
	notifySvc := NewNotifyService(gdb)

	// Default grace period should be DefaultNodeOfflineGraceSec (60s).
	defCfg, err := notifySvc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if defCfg.NodeOfflineGraceSec != DefaultNodeOfflineGraceSec {
		t.Fatalf("default NodeOfflineGraceSec = %d, want %d", defCfg.NodeOfflineGraceSec, DefaultNodeOfflineGraceSec)
	}
	if got := notifySvc.GetNodeOfflineGraceDuration(); got != time.Duration(DefaultNodeOfflineGraceSec)*time.Second {
		t.Fatalf("GetNodeOfflineGraceDuration() = %v, want %ds", got, DefaultNodeOfflineGraceSec)
	}

	// Legacy stored settings without nodeOfflineGraceSec should fall back to default (60s).
	if err := gdb.Create(&model.Setting{
		Key:   notifySettingsKey,
		Value: `{"onNodeOffline":true,"smtpPort":587}`,
	}).Error; err != nil {
		t.Fatalf("seed legacy notify settings: %v", err)
	}
	legacyCfg, err := notifySvc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings(legacy): %v", err)
	}
	if legacyCfg.NodeOfflineGraceSec != DefaultNodeOfflineGraceSec {
		t.Fatalf("legacy NodeOfflineGraceSec = %d, want %d", legacyCfg.NodeOfflineGraceSec, DefaultNodeOfflineGraceSec)
	}

	// Explicit 0 must be preserved (immediate alert).
	zeroCfg, err := notifySvc.UpdateSettings(NotificationSettings{
		OnNodeOffline:       true,
		NodeOfflineGraceSec: 0,
	})
	if err != nil {
		t.Fatalf("UpdateSettings(0): %v", err)
	}
	if zeroCfg.NodeOfflineGraceSec != 0 {
		t.Fatalf("zero NodeOfflineGraceSec = %d, want 0", zeroCfg.NodeOfflineGraceSec)
	}
	if got := notifySvc.GetNodeOfflineGraceDuration(); got != 0 {
		t.Fatalf("GetNodeOfflineGraceDuration(0) = %v, want 0", got)
	}

	// Valid non-zero value should persist.
	customCfg, err := notifySvc.UpdateSettings(NotificationSettings{
		OnNodeOffline:       true,
		NodeOfflineGraceSec: 180,
	})
	if err != nil {
		t.Fatalf("UpdateSettings(180): %v", err)
	}
	if customCfg.NodeOfflineGraceSec != 180 {
		t.Fatalf("custom NodeOfflineGraceSec = %d, want 180", customCfg.NodeOfflineGraceSec)
	}
	if got := notifySvc.GetNodeOfflineGraceDuration(); got != 180*time.Second {
		t.Fatalf("GetNodeOfflineGraceDuration(180) = %v, want 180s", got)
	}

	// Out-of-range values must be rejected.
	for _, invalid := range []int{-1, MaxNodeOfflineGraceSec + 1} {
		if _, err := notifySvc.UpdateSettings(NotificationSettings{
			OnNodeOffline:       true,
			NodeOfflineGraceSec: invalid,
		}); err == nil {
			t.Fatalf("expected UpdateSettings(%d) to fail", invalid)
		}
	}
}
