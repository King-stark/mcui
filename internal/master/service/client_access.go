package service

import (
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

// Recompute automatic restrictions from current data. Manual and legacy holds
// are sticky: neither a full quota nor an alert proves why an old account was
// disabled. LDAP can overlap either hold, so remember its decision separately.
func refreshClientAccess(cl *model.Client, now int64) {
	switch {
	case !cl.Enable && cl.DisableReason == "manual":
		return
	case !cl.Enable && cl.DisableReason != "quota" && cl.DisableReason != "expired" && cl.DisableReason != "ldap":
		cl.DisableReason = "unknown"
		return
	case cl.LDAPDisabled:
		cl.DisableReason = "ldap"
	case cl.ExpiryTime > 0 && cl.ExpiryTime <= now:
		cl.DisableReason = "expired"
	case cl.TotalBytes > 0 && cl.Up >= cl.TotalBytes-cl.Down:
		cl.DisableReason = "quota"
	default:
		cl.DisableReason = ""
	}
	cl.Enable = cl.DisableReason == ""
}

func setAdminAccess(cl *model.Client, enable bool) {
	cl.Enable = enable
	cl.DisableReason = ""
	if !enable {
		cl.DisableReason = "manual"
	}
}

// Use the same transaction for reading restrictions and persisting the result.
func resetClientUsage(tx *gorm.DB, cl model.Client, now int64) error {
	cl.Up, cl.Down = 0, 0
	refreshClientAccess(&cl, now)
	return tx.Model(&cl).Updates(map[string]any{
		"up": 0, "down": 0, "alerted80": false, "alerted100": false,
		"last_traffic_reset_at": now, "enable": cl.Enable, "disable_reason": cl.DisableReason,
	}).Error
}

func setLDAPAccess(db *gorm.DB, id uint, allowed bool) (bool, error) {
	var changed bool
	err := db.Transaction(func(tx *gorm.DB) error {
		var cl model.Client
		if err := tx.First(&cl, id).Error; err != nil {
			return err
		}
		if cl.LDAPDisabled == !allowed {
			return nil
		}
		wasEnabled := cl.Enable
		cl.LDAPDisabled = !allowed
		refreshClientAccess(&cl, time.Now().UnixMilli())
		changed = wasEnabled != cl.Enable
		return tx.Model(&cl).Updates(map[string]any{
			"ldap_disabled": cl.LDAPDisabled, "enable": cl.Enable, "disable_reason": cl.DisableReason,
		}).Error
	})
	return changed, err
}
