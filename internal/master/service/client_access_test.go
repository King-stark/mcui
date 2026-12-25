package service

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
)

func TestClientAccessResets(t *testing.T) {
	gdb, _ := openTestDB(t)
	svc := NewClientService(gdb, nil)
	now := time.Now().UTC()
	for _, tc := range []struct {
		name, reason, cycle string
		used, expiry        int64
		want                string
	}{
		{"manual", "manual", "monthly", 10, 0, "manual"},
		{"manual-full", "manual", "weekly", 100, 0, "manual"},
		{"legacy", "unknown", "daily", 100, 0, "unknown"},
		{"quota", "quota", "monthly", 100, 0, ""},
		{"both", "quota", "weekly", 100, 1, "expired"},
		{"ldap", "ldap", "daily", 100, 0, "ldap"},
		{"normal", "", "monthly", 10, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, scheduled := range []bool{true, false} {
				key := tc.name
				if scheduled {
					key += "-scheduled"
				}
				cl := model.Client{Email: key, SubID: key, TotalBytes: 100, Up: tc.used, ExpiryTime: tc.expiry,
					Enable: tc.reason == "", DisableReason: tc.reason, LDAPDisabled: tc.reason == "ldap",
					CreatedAt: now.AddDate(0, -2, 0).UnixMilli(), TrafficReset: tc.cycle, TrafficResetDay: 1}
				if err := gdb.Create(&cl).Error; err != nil {
					t.Fatal(err)
				}
				if scheduled {
					ids, err := svc.ResetDueClients(now)
					if err != nil || len(ids) != 1 || ids[0] != cl.ID {
						t.Fatalf("reset IDs %v: %v", ids, err)
					}
				} else if _, err := svc.ResetClientTraffic(t.Context(), cl.ID); err != nil {
					t.Fatal(err)
				}
				got, err := svc.GetClient(cl.ID)
				if err != nil || got.Enable != (tc.want == "") || got.DisableReason != tc.want || got.Up != 0 || got.LastTrafficResetAt == 0 {
					t.Fatalf("%s after reset: %+v, %v", key, got, err)
				}
			}
		})
	}
}

func TestClientHoldsOverlap(t *testing.T) {
	gdb, _ := openTestDB(t)
	svc := NewClientService(gdb, nil)
	ctx := t.Context()
	off, on := false, true
	in := ClientInput{Email: "held", TotalBytes: 100, Enable: &off}
	cl, err := svc.CreateClient(ctx, in)
	if err != nil || cl.DisableReason != "manual" {
		t.Fatalf("create: %+v %v", cl, err)
	}
	if _, err := setLDAPAccess(gdb, cl.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.RenewClientByEmail(ctx, cl.Email, 7); err != nil || got.Enable || got.DisableReason != "manual" {
		t.Fatalf("renew: %+v %v", got, err)
	}
	in.Enable = &on
	if got, err := svc.UpdateClient(ctx, cl.ID, in); err != nil || got.Enable || got.DisableReason != "ldap" {
		t.Fatalf("manual release: %+v %v", got, err)
	}
	if err := gdb.Model(cl).Updates(map[string]any{"down": 100, "expiry_time": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if changed, err := setLDAPAccess(gdb, cl.ID, true); err != nil || changed {
		t.Fatalf("LDAP release: %v %v", changed, err)
	}
	if got, err := svc.RenewClientByEmail(ctx, cl.Email, 7); err != nil || got.Enable || got.DisableReason != "quota" {
		t.Fatalf("expired + exhausted: %+v %v", got, err)
	}
	in.Enable, in.TotalBytes = nil, 200
	if got, err := svc.UpdateClient(ctx, cl.ID, in); err != nil || !got.Enable || got.DisableReason != "" {
		t.Fatalf("increase quota: %+v %v", got, err)
	}
}

func TestLegacyClientMigrationAndRestore(t *testing.T) {
	gdb, dir := openTestDB(t)
	rows := []model.Client{{Email: "active", SubID: "a", Enable: true}, {Email: "held", SubID: "b", TotalBytes: 10, Up: 10, Alerted100: true}}
	if err := gdb.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"disable_reason", "ldap_disabled"} {
		if err := gdb.Exec("ALTER TABLE clients DROP COLUMN " + field).Error; err != nil {
			t.Fatal(err)
		}
	}
	snapshot, _, err := NewBackupService(gdb, dir).ExportSnapshot(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		conn, err := gdb.DB()
		if err != nil || conn.Close() != nil {
			t.Fatal("close database")
		}
		gdb, err = db.Open(filepath.Join(dir, "mcui.db"))
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			defer func() { sql, _ := gdb.DB(); _ = sql.Close() }()
			if _, err := NewBackupService(gdb, dir).RestoreSnapshot(t.Context(), snapshot, ""); err != nil {
				t.Fatal(err)
			}
		}
		svc := NewClientService(gdb, nil)
		got, err := svc.ListClients()
		if err != nil || len(got) != 2 || !got[0].Enable || got[0].DisableReason != "" || got[1].Enable || got[1].DisableReason != "unknown" || got[1].Up != 10 {
			t.Fatalf("iteration %d: %+v %v", i, got, err)
		}
	}
}
