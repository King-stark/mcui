package service

import (
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestBackupPreservesExplicitFlags(t *testing.T) {
	db, dir := openTestDB(t)
	svc := NewBackupService(db, dir)
	flags := []struct {
		row    any
		column string
	}{
		{&model.Node{ID: 1, Name: "offline"}, "enabled"},
		{&model.InboundHostRule{ID: 1, InboundID: 2, Address: "edge.example.org"}, "enable"},
		{&model.RealityWatch{ID: 1, InboundID: 2}, "auto_switch"},
		{&model.APIToken{ID: 1, Name: "inactive"}, "enabled"},
		{&model.AuditLog{ID: 1, Action: "test"}, "success"},
	}
	for _, f := range flags {
		if err := db.Create(f.row).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(f.row).UpdateColumn(f.column, false).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Node{ID: 2, Name: "online", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	raw, _, err := svc.ExportSnapshot(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RestoreSnapshot(t.Context(), raw, ""); err != nil {
		t.Fatal(err)
	}
	for _, f := range flags {
		var count int64
		if err := db.Model(f.row).Where("id = 1").Where(f.column+" = ?", false).Count(&count).Error; err != nil || count != 1 {
			t.Errorf("%T.%s not restored as false: count=%d err=%v", f.row, f.column, count, err)
		}
	}
	var node model.Node
	if err := db.First(&node, 2).Error; err != nil || !node.Enabled || !node.ConfigDirty {
		t.Fatalf("enabled node not queued for sync: %v", err)
	}
}

func TestAuditRecordPreservesFailure(t *testing.T) {
	db, _ := openTestDB(t)
	svc := NewAuditService(db)
	svc.Record("operator", "", "test", "", "", false)
	rows, _, err := svc.List(1, 0, "test")
	if err != nil || len(rows) != 1 || rows[0].Success {
		t.Fatalf("expected failed operation, got %v, %v", rows, err)
	}
}
