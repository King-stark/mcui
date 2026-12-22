package sub

import (
	"crypto/hmac"
	"strconv"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

// A non-nil plan always limits the set of authorized inbounds. In particular an
// empty result is not an instruction to fall back to the client's full feed.
type profilePlan struct {
	groups       []model.SubscriptionGroup
	followClient bool
	remoteIDs    []uint
	options      model.SubscriptionOptions
	template     *model.SubscriptionTemplate
}

func (s *Service) loadPlan(p model.SubscriptionProfile) (*profilePlan, error) {
	var groups []model.SubscriptionGroup
	if err := s.db.Where("id IN ?", p.GroupIDs).Find(&groups).Error; err != nil {
		return nil, err
	}
	byID := make(map[uint]model.SubscriptionGroup, len(groups))
	for _, group := range groups {
		byID[group.ID] = group
	}
	plan := &profilePlan{options: p.Options, followClient: p.FollowClient, remoteIDs: p.RemoteIDs}
	for _, id := range p.GroupIDs {
		group, ok := byID[id]
		if !ok {
			return nil, gorm.ErrRecordNotFound
		}
		plan.groups = append(plan.groups, group)
	}
	// Empty after inbound deletion is a valid, intentionally empty plan.
	if len(p.InboundIDs) > 0 {
		plan.groups = append(plan.groups, model.SubscriptionGroup{InboundIDs: p.InboundIDs})
	}
	if p.TemplateID != 0 {
		var tpl model.SubscriptionTemplate
		if err := s.db.First(&tpl, p.TemplateID).Error; err != nil {
			return nil, err
		}
		plan.template = &tpl
	}
	return plan, nil
}

// BuildDraft renders an unsaved profile as enabled, without changing client status.
func (s *Service) BuildDraft(p model.SubscriptionProfile) (*SubscriptionBundle, error) {
	return s.buildProfile(p, "", false, true, true)
}

// BuildDelivery accepts only a legacy ID or an explicit p/<shareId> path. A
// profile link never contains the original SubID, including on its HTML page.
func (s *Service) BuildDelivery(key, format string, appendNode bool) (*SubscriptionBundle, error) {
	lists := format == "surge" || format == "loon" || format == "qx"
	if shareID, ok := strings.CutPrefix(key, "p/"); ok {
		return s.buildProfile(model.SubscriptionProfile{}, shareID, appendNode, lists, false)
	}
	return s.buildBySubID(key, appendNode, nil, lists)
}

func (s *Service) buildProfile(p model.SubscriptionProfile, shareID string, appendNode, lists, draft bool) (*SubscriptionBundle, error) {
	var bundle *SubscriptionBundle
	err := s.db.Transaction(func(tx *gorm.DB) error {
		reader := NewService(tx)
		var preview *SubscriptionPreview
		if draft {
			if err := reader.ValidateProfile(&p); err != nil {
				return err
			}
			preview = &SubscriptionPreview{Status: "active", Rows: []PreviewEntry{}}
		} else {
			part, digest, ok := strings.Cut(shareID, "-")
			id, err := strconv.ParseUint(part, 10, 32)
			if !ok || len(digest) != 64 || err != nil || id == 0 {
				return gorm.ErrRecordNotFound
			}
			if err := tx.Where("enabled = ?", true).First(&p, id).Error; err != nil {
				return err
			}
		}
		var client model.Client
		if err := tx.First(&client, p.ClientID).Error; err != nil {
			return err
		}
		if !draft && !hmac.Equal([]byte(ProfileShareID(p, client.SubID)), []byte(shareID)) {
			return gorm.ErrRecordNotFound
		}
		client.SubID = shareID
		plan, err := reader.loadPlan(p)
		if err != nil {
			return err
		}
		bundle, err = reader.buildForClient(client, appendNode, preview, lists, plan)
		return err
	})
	return bundle, err
}

// RenderFormat is shared by the draft preview and the public download path.
func RenderFormat(bundle *SubscriptionBundle, format string, skip map[string]bool) ([]byte, error) {
	switch format {
	case "raw":
		return []byte(strings.Join(bundle.Links, "\n")), nil
	case "clash", "mihomo":
		return []byte(BuildClashYAML(bundle, skip)), nil
	case "singbox", "sing-box":
		return BuildSingboxConfig(bundle, skip)
	case "surge", "loon", "qx":
		return []byte(BuildClientList(bundle, format, skip)), nil
	default:
		return []byte(bundle.RawB64), nil
	}
}
