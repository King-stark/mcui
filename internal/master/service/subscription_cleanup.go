package service

import (
	"slices"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

// Keep referenced groups even when their last inbound is removed. An empty
// group grants nothing and can be repopulated without editing every profile.
func detachGroupInbounds(tx *gorm.DB, ids []uint) error {
	var groups []model.SubscriptionGroup
	if err := tx.Where("EXISTS (SELECT 1 FROM json_each(inbound_ids) WHERE value IN ?)", ids).Find(&groups).Error; err != nil {
		return err
	}
	removed := make(map[uint]bool, len(ids))
	for _, id := range ids {
		removed[id] = true
	}
	for _, group := range groups {
		group.InboundIDs = slices.DeleteFunc(group.InboundIDs, func(id uint) bool { return removed[id] })
		if err := tx.Select("InboundIDs").Updates(&group).Error; err != nil {
			return err
		}
	}
	var profiles []model.SubscriptionProfile
	if err := tx.Where("EXISTS (SELECT 1 FROM json_each(inbound_ids) WHERE value IN ?)", ids).Find(&profiles).Error; err != nil {
		return err
	}
	for _, p := range profiles {
		p.InboundIDs = slices.DeleteFunc(p.InboundIDs, func(id uint) bool { return removed[id] })
		if err := tx.Select("InboundIDs").Updates(&p).Error; err != nil {
			return err
		}
	}
	return nil
}
