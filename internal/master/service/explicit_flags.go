package service

import (
	"slices"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

// GORM substitutes default:true for false on Create, including in the input
// slice. Keep the existing SQLite schema and correct explicit false values in
// the same transaction. Use UpdateColumn so snapshot timestamps don't change.
func insertFlags[T any](tx *gorm.DB, rows []T, column string, flag func(*T) (uint, *bool)) error {
	for batch := range slices.Chunk(rows, 200) {
		var off []int
		for i := range batch {
			if _, value := flag(&batch[i]); !*value {
				off = append(off, i)
			}
		}
		if err := tx.Create(&batch).Error; err != nil {
			return err
		}
		if len(off) == 0 {
			continue
		}
		ids := make([]uint, 0, len(off))
		for _, i := range off {
			id, value := flag(&batch[i])
			*value = false
			ids = append(ids, id)
		}
		if err := tx.Model(new(T)).Where("id IN ?", ids).UpdateColumn(column, false).Error; err != nil {
			return err
		}
	}
	return nil
}

func insertFlag[T any](db *gorm.DB, row *T, column string, flag func(*T) (uint, *bool)) error {
	if _, value := flag(row); *value {
		return db.Create(row).Error
	}
	rows := []T{*row}
	err := db.Transaction(func(tx *gorm.DB) error { return insertFlags(tx, rows, column, flag) })
	if err == nil {
		*row = rows[0]
	}
	return err
}

func hostRuleFlag(r *model.InboundHostRule) (uint, *bool) { return r.ID, &r.Enable }
func watchFlag(r *model.RealityWatch) (uint, *bool)       { return r.ID, &r.AutoSwitch }
func auditFlag(r *model.AuditLog) (uint, *bool)           { return r.ID, &r.Success }
