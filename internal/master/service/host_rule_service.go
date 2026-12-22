package service

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"gorm.io/gorm"
)

type HostRuleService struct {
	db *gorm.DB
}

func NewHostRuleService(gdb *gorm.DB) *HostRuleService {
	return &HostRuleService{db: gdb}
}

type HostRuleInput struct {
	InboundID       uint   `json:"inboundId"`
	Enable          *bool  `json:"enable,omitempty"`
	SortOrder       *int   `json:"sortOrder,omitempty"`
	Remark          string `json:"remark"`
	Address         string `json:"address"`
	Port            int    `json:"port"`
	Security        string `json:"security"`
	SNI             string `json:"sni"`
	HostHeader      string `json:"hostHeader"`
	Path            string `json:"path"`
	ALPN            string `json:"alpn"`
	Fingerprint     string `json:"fingerprint"`
	AllowInsecure   string `json:"allowInsecure"`
	ExcludeSubTypes string `json:"excludeSubTypes"`
}

func normalizeHostRuleInput(in *HostRuleInput) error {
	addrLines := splitAddressEntries(in.Address)
	if len(addrLines) == 0 {
		return errors.New("address is required")
	}
	normalizedAddrs := make([]string, 0, len(addrLines))
	for _, entry := range addrLines {
		_, _, canonical, err := parseHostRuleAddressEntry(entry)
		if err != nil {
			return err
		}
		normalizedAddrs = append(normalizedAddrs, canonical)
	}
	in.Address = strings.Join(normalizedAddrs, "\n")
	if in.Port < 0 || in.Port > 65535 {
		return errors.New("port must be between 0 and 65535")
	}
	sec := strings.ToLower(strings.TrimSpace(in.Security))
	switch sec {
	case "", "same", "tls", "reality", "none":
		if sec == "" {
			sec = "same"
		}
		in.Security = sec
	default:
		return fmt.Errorf("unsupported security override %q", in.Security)
	}
	ai := strings.ToLower(strings.TrimSpace(in.AllowInsecure))
	switch ai {
	case "", "true", "false":
		in.AllowInsecure = ai
	default:
		return errors.New("allowInsecure must be empty, true, or false")
	}
	if strings.TrimSpace(in.ExcludeSubTypes) != "" {
		parts := strings.Split(in.ExcludeSubTypes, ",")
		clean := make([]string, 0, len(parts))
		seen := make(map[string]struct{}, len(parts))
		for _, p := range parts {
			k := strings.ToLower(strings.TrimSpace(p))
			if k == "" {
				continue
			}
			switch k {
			case "raw", "clash", "singbox", "surge", "loon", "qx":
			default:
				return fmt.Errorf("unsupported excludeSubTypes entry %q", p)
			}
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				clean = append(clean, k)
			}
		}
		in.ExcludeSubTypes = strings.Join(clean, ",")
	}
	in.Remark = strings.TrimSpace(in.Remark)
	in.SNI = strings.TrimSpace(in.SNI)
	in.HostHeader = strings.TrimSpace(in.HostHeader)
	in.Path = strings.TrimSpace(in.Path)
	in.ALPN = strings.TrimSpace(in.ALPN)
	in.Fingerprint = strings.TrimSpace(in.Fingerprint)
	return nil
}

func splitAddressEntries(raw string) []string {
	raw = strings.ReplaceAll(raw, ",", "\n")
	raw = strings.ReplaceAll(raw, ";", "\n")
	parts := strings.Split(raw, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseHostRuleAddressEntry(raw string) (host string, port int, canonical string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, "", errors.New("empty address entry")
	}
	if h, pStr, splitErr := net.SplitHostPort(trimmed); splitErr == nil {
		h = strings.TrimSpace(h)
		if h == "" {
			return "", 0, "", fmt.Errorf("address %q is missing host", raw)
		}
		p, pErr := strconv.Atoi(strings.TrimSpace(pStr))
		if pErr != nil || p < 1 || p > 65535 {
			return "", 0, "", fmt.Errorf("address %q has invalid port %q (must be 1-65535)", raw, pStr)
		}
		if ip := net.ParseIP(h); ip != nil {
			h = ip.String()
		}
		return h, p, net.JoinHostPort(h, strconv.Itoa(p)), nil
	}
	bare := strings.TrimSpace(strings.Trim(trimmed, "[]"))
	if ip := net.ParseIP(bare); ip != nil && ip.To4() == nil {
		return ip.String(), 0, ip.String(), nil
	}
	if strings.ContainsAny(trimmed, ":[]") {
		return "", 0, "", fmt.Errorf("invalid address entry %q (use host, host:port, or [ipv6]:port)", raw)
	}
	return trimmed, 0, trimmed, nil
}

func (s *HostRuleService) ListByInbound(inboundID uint) ([]model.InboundHostRule, error) {
	var rules []model.InboundHostRule
	q := s.db.Order("sort_order ASC, id ASC")
	if inboundID > 0 {
		q = q.Where("inbound_id = ?", inboundID)
	}
	if err := q.Find(&rules).Error; err != nil {
		return nil, err
	}
	return rules, nil
}

func (s *HostRuleService) Create(inboundID uint, in HostRuleInput) (*model.InboundHostRule, error) {
	if inboundID == 0 {
		inboundID = in.InboundID
	}
	if inboundID == 0 {
		return nil, errors.New("inboundId is required")
	}
	var ib model.Inbound
	if err := s.db.Select("id").First(&ib, inboundID).Error; err != nil {
		return nil, fmt.Errorf("inbound not found: %w", err)
	}
	if err := normalizeHostRuleInput(&in); err != nil {
		return nil, err
	}
	enable := true
	if in.Enable != nil {
		enable = *in.Enable
	}
	sortOrder := 0
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	} else {
		var maxOrder int
		_ = s.db.Model(&model.InboundHostRule{}).Where("inbound_id = ?", inboundID).Select("COALESCE(MAX(sort_order), -10)").Scan(&maxOrder).Error
		sortOrder = maxOrder + 10
	}

	rule := model.InboundHostRule{
		InboundID:       inboundID,
		Enable:          enable,
		SortOrder:       sortOrder,
		Remark:          in.Remark,
		Address:         in.Address,
		Port:            in.Port,
		Security:        in.Security,
		SNI:             in.SNI,
		HostHeader:      in.HostHeader,
		Path:            in.Path,
		ALPN:            in.ALPN,
		Fingerprint:     in.Fingerprint,
		AllowInsecure:   in.AllowInsecure,
		ExcludeSubTypes: in.ExcludeSubTypes,
	}
	if err := insertFlag(s.db, &rule, "enable", hostRuleFlag); err != nil {
		return nil, err
	}
	return &rule, nil
}

func (s *HostRuleService) Update(id uint, in HostRuleInput) (*model.InboundHostRule, error) {
	var existing model.InboundHostRule
	if err := s.db.First(&existing, id).Error; err != nil {
		return nil, err
	}
	if err := normalizeHostRuleInput(&in); err != nil {
		return nil, err
	}
	updates := map[string]any{
		"remark":            in.Remark,
		"address":           in.Address,
		"port":              in.Port,
		"security":          in.Security,
		"sni":               in.SNI,
		"host_header":       in.HostHeader,
		"path":              in.Path,
		"alpn":              in.ALPN,
		"fingerprint":       in.Fingerprint,
		"allow_insecure":    in.AllowInsecure,
		"exclude_sub_types": in.ExcludeSubTypes,
	}
	if in.Enable != nil {
		updates["enable"] = *in.Enable
	}
	if in.SortOrder != nil {
		updates["sort_order"] = *in.SortOrder
	}
	if err := s.db.Model(&model.InboundHostRule{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := s.db.First(&existing, id).Error; err != nil {
		return nil, err
	}
	return &existing, nil
}

func (s *HostRuleService) Delete(id uint) error {
	res := s.db.Delete(&model.InboundHostRule{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s *HostRuleService) Reorder(inboundID uint, orderedIDs []uint) error {
	if len(orderedIDs) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		for idx, id := range orderedIDs {
			q := tx.Model(&model.InboundHostRule{}).Where("id = ?", id)
			if inboundID > 0 {
				q = q.Where("inbound_id = ?", inboundID)
			}
			if err := q.Update("sort_order", idx*10).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
