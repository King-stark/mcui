package sub

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

var (
	ErrTemplateInUse = errors.New("template is assigned to a subscription profile; detach it before deleting or changing format")
	templateName     = regexp.MustCompile(`^[\p{L}\p{N} _().-]{1,64}$`)
	templateGroup    = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,63}$`)
	// Only an HTTPS DNS name and simple path, never credentials, query, fragment or YAML syntax.
	templateURL = regexp.MustCompile(`^https://((?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+([a-zA-Z]{2,63}))(?:/[a-zA-Z0-9._~/-]*)?$`)
)

func DefaultSubscriptionTemplate(format string) model.SubscriptionTemplate {
	t := model.SubscriptionTemplate{Format: format, TestURL: "https://www.gstatic.com/generate_204"}
	switch format {
	case "clash":
		t.GroupName, t.MixedPort, t.IntervalSeconds = "Proxy", 7890, 300
	case "singbox":
		t.GroupName, t.MixedPort, t.IntervalSeconds = "proxy", 2080, 180
	}
	return t
}

func validateTemplateSettings(t model.SubscriptionTemplate) error {
	if t.Name != "" && !templateName.MatchString(t.Name) {
		return errors.New("name must contain 1–64 letters, numbers, spaces or _().-")
	}
	if t.Format != "clash" && t.Format != "singbox" {
		return errors.New("format must be clash or singbox")
	}
	if !templateGroup.MatchString(t.GroupName) || strings.TrimSpace(t.GroupName) != t.GroupName {
		return errors.New("groupName must start with a letter or number; use up to 64 letters, numbers, spaces, dots, underscores or hyphens")
	}
	switch strings.ToLower(t.GroupName) {
	case "auto", "direct", "reject", "reject-drop", "pass", "global", "compatible", "mixed-in", "block", "dns":
		return errors.New("groupName is reserved")
	}
	if t.MixedPort < 1 || t.MixedPort > 65535 {
		return errors.New("mixedPort must be 1–65535")
	}
	if t.IntervalSeconds < 30 || t.IntervalSeconds > 1800 {
		return errors.New("intervalSeconds must be 30–1800")
	}
	parts := templateURL.FindStringSubmatch(t.TestURL)
	if len(t.TestURL) > 512 || parts == nil || len(parts[1]) > 253 {
		return errors.New("testUrl must be an HTTPS domain with an optional simple path (max 512 characters)")
	}
	switch strings.ToLower(parts[2]) {
	case "local", "localhost", "internal", "lan", "home", "arpa", "onion":
		return errors.New("testUrl cannot use a local domain")
	}
	return nil
}

// Revalidate at render time too: a damaged or imported row must not inject configuration.
func renderTemplate(t *model.SubscriptionTemplate, format string, nodeNames []string) model.SubscriptionTemplate {
	defaults := DefaultSubscriptionTemplate(format)
	if t == nil || t.Format != format || validateTemplateSettings(*t) != nil {
		return defaults
	}
	settings := *t
	if settings.GroupName != defaults.GroupName {
		// Clash names are already serialized YAML scalars; sing-box tags are plain strings.
		for n := 2; ; n++ {
			name := settings.GroupName
			if format == "clash" {
				name = yamlString(name)
			}
			if !slices.Contains(nodeNames, name) {
				break
			}
			settings.GroupName = fmt.Sprintf("%s-%d", t.GroupName, n)
		}
	}
	return settings
}

// PreviewTemplate uses only synthetic data, with the same node and document renderers as delivery.
func PreviewTemplate(t model.SubscriptionTemplate) (string, error) {
	if err := validateTemplateSettings(t); err != nil {
		return "", err
	}
	bundle := &SubscriptionBundle{Template: &t}
	cl := model.Client{UUID: "11111111-1111-4111-8111-111111111111", Password: "sample-only"}
	for _, protocol := range []proto.ProtocolType{proto.ProtocolVLESS, proto.ProtocolTrojan} {
		ib := model.Inbound{Port: 443, Protocol: protocol, StreamSettings: `{"network":"tcp","security":"tls"}`}
		host, name := string(protocol)+".example.com", "Sample "+string(protocol)
		bundle.LinkItems = append(bundle.LinkItems, ShareLinkItem{Protocol: protocol, ClashConfig: buildClashConfig(ib, cl, host, "", name)})
		bundle.SingboxItems = append(bundle.SingboxItems, buildSingboxOutbounds(ib, cl, host, "", name)...)
	}
	if t.Format == "clash" {
		return BuildClashYAML(bundle, nil), nil
	}
	data, err := BuildSingboxConfig(bundle, nil)
	return string(data), err
}

func (s *Service) ListTemplates(ctx context.Context) ([]model.SubscriptionTemplate, error) {
	var rows []model.SubscriptionTemplate
	err := s.db.WithContext(ctx).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (s *Service) SaveTemplate(ctx context.Context, t *model.SubscriptionTemplate) error {
	t.Name = strings.Trim(t.Name, " ")
	if t.Name == "" {
		return errors.New("name must not be empty")
	}
	if err := validateTemplateSettings(*t); err != nil {
		return err
	}
	if t.ID == 0 {
		return s.db.WithContext(ctx).Create(t).Error
	}
	return s.changeTemplate(ctx, t.ID, t)
}

func (s *Service) DeleteTemplate(ctx context.Context, id uint) error {
	return s.changeTemplate(ctx, id, nil)
}

func (s *Service) changeTemplate(ctx context.Context, id uint, replacement *model.SubscriptionTemplate) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.SubscriptionTemplate
		if err := tx.First(&current, id).Error; err != nil {
			return err
		}
		if replacement == nil || replacement.Format != current.Format {
			var refs int64
			if err := tx.Model(&model.SubscriptionProfile{}).Where("template_id = ?", id).Count(&refs).Error; err != nil {
				return err
			}
			if refs != 0 {
				return ErrTemplateInUse
			}
		}
		if replacement == nil {
			return tx.Delete(&current).Error
		}
		return tx.Model(&current).Omit("id").Updates(replacement).Error
	})
}
