package sub

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"gorm.io/gorm"
)

var ErrDefaultProfile = errors.New("unset or replace the client's default profile before deleting it")
var ErrGroupInUse = errors.New("group is assigned to a subscription profile; detach it before deleting")

// ProfileShareID binds the public identifier to the client's current subscription.
// Never store it: rotating the client's SubID must invalidate every prior link.
func ProfileShareID(p model.SubscriptionProfile, clientSubID string) string {
	if p.ID == 0 || p.Secret == "" || clientSubID == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(p.Secret))
	mac.Write([]byte(clientSubID))
	return fmt.Sprintf("%d-%x", p.ID, mac.Sum(nil))
}

func validateCatalogName(name string) error {
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, profileControl) >= 0 {
		return errors.New("name must contain 1 to 64 characters without control characters")
	}
	return nil
}

// SQLite cannot upgrade a stale read snapshot to a writer, even with
// busy_timeout. Reserve the writer before checking references so concurrent
// writes (including API token usage updates) wait rather than invalidate them.
func (s *Service) catalogWrite(ctx context.Context, change func(*gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE subscription_profiles SET id = id WHERE 0").Error; err != nil {
			return err
		}
		return change(tx)
	})
}

// Validate the set without reordering the slice used by the renderer.
func validateCatalogIDs(db *gorm.DB, table any, field string, ids []uint) error {
	if len(ids) == 0 {
		return fmt.Errorf("%s must not be empty", field)
	}
	seen := make(map[uint]bool, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			return fmt.Errorf("%s must contain unique positive IDs", field)
		}
		seen[id] = true
	}
	var count int64
	if err := db.Model(table).Where("id IN ?", ids).Count(&count).Error; err != nil {
		return err
	}
	if count != int64(len(ids)) {
		return fmt.Errorf("%s references a missing record", field)
	}
	return nil
}

func (s *Service) ListGroups(ctx context.Context) ([]model.SubscriptionGroup, error) {
	var groups []model.SubscriptionGroup
	err := s.db.WithContext(ctx).Order("id ASC").Find(&groups).Error
	return groups, err
}

func (s *Service) SaveGroup(ctx context.Context, g *model.SubscriptionGroup) error {
	g.Name = strings.TrimSpace(g.Name)
	if err := validateCatalogName(g.Name); err != nil {
		return err
	}
	if g.Region != "" && !isRegionCode(g.Region) {
		return errors.New("region must be a two-letter uppercase country code")
	}
	return s.catalogWrite(ctx, func(tx *gorm.DB) error {
		if err := validateCatalogIDs(tx, &model.Inbound{}, "inboundIds", g.InboundIDs); err != nil {
			return err
		}
		if g.ID == 0 {
			return tx.Create(g).Error
		}
		return catalogChange(tx.Select("Name", "InboundIDs", "Region").Updates(g))
	})
}

func (s *Service) DeleteGroup(ctx context.Context, id uint) error {
	return s.catalogWrite(ctx, func(tx *gorm.DB) error {
		var refs int64
		if err := tx.Model(&model.SubscriptionProfile{}).
			Where("EXISTS (SELECT 1 FROM json_each(group_ids) WHERE value = ?)", id).
			Count(&refs).Error; err != nil {
			return err
		}
		if refs != 0 {
			return ErrGroupInUse
		}
		return catalogChange(tx.Delete(&model.SubscriptionGroup{}, id))
	})
}

// ValidateProfile applies the same checks to unsaved previews and saved profiles.
func (s *Service) ValidateProfile(p *model.SubscriptionProfile) error {
	_, err := validateProfileRefs(s.db, p)
	return err
}

func validateProfileRefs(db *gorm.DB, p *model.SubscriptionProfile) (string, error) {
	p.Name = strings.TrimSpace(p.Name)
	if err := validateCatalogName(p.Name); err != nil {
		return "", err
	}
	if err := ValidateOptions(p.Options); err != nil {
		return "", err
	}
	if p.ClientID == 0 {
		return "", errors.New("clientId is required")
	}
	var client model.Client
	if err := db.Select("sub_id").First(&client, p.ClientID).Error; err != nil {
		return "", fmt.Errorf("clientId: %w", err)
	}
	if !p.FollowClient && len(p.GroupIDs)+len(p.InboundIDs)+len(p.RemoteIDs) == 0 {
		return "", errors.New("select at least one subscription source")
	}
	if len(p.RemoteIDs) > 8 {
		return "", errors.New("select at most 8 remote subscriptions")
	}
	for _, ref := range []struct {
		table any
		field string
		ids   []uint
	}{
		{&model.SubscriptionGroup{}, "groupIds", p.GroupIDs},
		{&model.Inbound{}, "inboundIds", p.InboundIDs},
		{&model.SubscriptionRemote{}, "remoteIds", p.RemoteIDs},
	} {
		if len(ref.ids) > 0 {
			if err := validateCatalogIDs(db, ref.table, ref.field, ref.ids); err != nil {
				return "", err
			}
		}
	}
	// JSON serializer maps nil to SQL NULL; group_ids is NOT NULL in older databases.
	if p.GroupIDs == nil {
		p.GroupIDs = []uint{}
	}
	if p.TemplateID != 0 {
		if err := db.Select("id").First(&model.SubscriptionTemplate{}, p.TemplateID).Error; err != nil {
			return "", fmt.Errorf("templateId: %w", err)
		}
	}
	return client.SubID, nil
}

func (s *Service) ListProfiles(ctx context.Context) ([]model.SubscriptionProfile, error) {
	// Inner join excludes orphaned profiles and reads the current SubID in one query.
	var rows []struct {
		model.SubscriptionProfile
		ClientSubID string
	}
	err := s.db.WithContext(ctx).Table("subscription_profiles").
		Select("subscription_profiles.*, clients.sub_id AS client_sub_id").
		Joins("JOIN clients ON clients.id = subscription_profiles.client_id").
		Order("subscription_profiles.id ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	profiles := make([]model.SubscriptionProfile, len(rows))
	for i, row := range rows {
		profiles[i] = row.SubscriptionProfile
		profiles[i].ShareID = ProfileShareID(profiles[i], row.ClientSubID)
	}
	return profiles, nil
}

func (s *Service) SaveProfile(ctx context.Context, p *model.SubscriptionProfile) error {
	return s.catalogWrite(ctx, func(tx *gorm.DB) error {
		subID, err := validateProfileRefs(tx, p)
		if err != nil {
			return err
		}
		if p.IsDefault {
			if err := tx.Model(&model.SubscriptionProfile{}).Where("client_id = ? AND is_default = 1 AND id <> ?", p.ClientID, p.ID).Update("is_default", false).Error; err != nil {
				return err
			}
		}
		if p.ID == 0 {
			p.Secret, err = crypto.RandomHex(24)
			if err != nil {
				return err
			}
			if err := tx.Create(p).Error; err != nil {
				return err
			}
		} else {
			var old model.SubscriptionProfile
			if err := tx.Select("client_id", "secret").First(&old, p.ID).Error; err != nil {
				return err
			}
			if p.ClientID != old.ClientID {
				return errors.New("clientId cannot be changed")
			}
			p.Secret = old.Secret
			if err := tx.Select("Name", "GroupIDs", "InboundIDs", "RemoteIDs", "FollowClient", "IsDefault", "Enabled", "Options", "TemplateID").Updates(p).Error; err != nil {
				return err
			}
		}
		p.ShareID = ProfileShareID(*p, subID)
		return nil
	})
}

func (s *Service) DeleteProfile(ctx context.Context, id uint) error {
	return s.catalogWrite(ctx, func(tx *gorm.DB) error {
		var p model.SubscriptionProfile
		if err := tx.Select("is_default").First(&p, id).Error; err != nil {
			return err
		}
		if p.IsDefault {
			return ErrDefaultProfile
		}
		return catalogChange(tx.Delete(&model.SubscriptionProfile{}, id))
	})
}

func catalogChange(result *gorm.DB) error {
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}
