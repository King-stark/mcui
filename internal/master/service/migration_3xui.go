package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Import3xUIReport struct {
	InboundsImported int      `json:"inboundsImported"`
	InboundsSkipped  int      `json:"inboundsSkipped"`
	ClientsImported  int      `json:"clientsImported"`
	ClientsMerged    int      `json:"clientsMerged"`
	BindingsCreated  int      `json:"bindingsCreated"`
	Warnings         []string `json:"warnings,omitempty"`
}

type xuiInboundRow struct {
	ID             int    `gorm:"column:id"`
	Up             int64  `gorm:"column:up"`
	Down           int64  `gorm:"column:down"`
	Remark         string `gorm:"column:remark"`
	Enable         bool   `gorm:"column:enable"`
	Listen         string `gorm:"column:listen"`
	Port           int    `gorm:"column:port"`
	Protocol       string `gorm:"column:protocol"`
	Settings       string `gorm:"column:settings"`
	StreamSettings string `gorm:"column:stream_settings"`
	Tag            string `gorm:"column:tag"`
	Sniffing       string `gorm:"column:sniffing"`
}

type xuiClientTrafficRow struct {
	InboundID  int    `gorm:"column:inbound_id"`
	Enable     bool   `gorm:"column:enable"`
	Email      string `gorm:"column:email"`
	Up         int64  `gorm:"column:up"`
	Down       int64  `gorm:"column:down"`
	ExpiryTime int64  `gorm:"column:expiry_time"`
	Total      int64  `gorm:"column:total"`
	Reset      int    `gorm:"column:reset"`
}

type xuiRawClient struct {
	ID         string `json:"id"`
	Password   string `json:"password"`
	Email      string `json:"email"`
	Flow       string `json:"flow"`
	SubID      string `json:"subId"`
	TotalGB    int64  `json:"totalGB"`
	ExpiryTime int64  `json:"expiryTime"`
	Enable     *bool  `json:"enable"`
	Comment    string `json:"comment"`
	Reset      int    `json:"reset"`
}

// Import3xUI imports inbounds and clients from a 3x-ui x-ui.db SQLite file onto a target MCUI node.
func (s *BackupService) Import3xUI(ctx context.Context, dbBytes []byte, nodeID uint, coreType proto.CoreType) (*Import3xUIReport, error) {
	if len(dbBytes) < 16 || string(dbBytes[:16]) != "SQLite format 3\x00" {
		return nil, errors.New("uploaded file is not a valid SQLite 3 database")
	}
	if nodeID == 0 {
		return nil, errors.New("target nodeId is required")
	}
	if coreType == "" {
		coreType = proto.CoreXray
	}
	if coreType != proto.CoreXray && coreType != proto.CoreSingbox {
		return nil, errors.New("coreType must be xray or sing-box")
	}

	var targetNode model.Node
	if err := s.db.WithContext(ctx).First(&targetNode, nodeID).Error; err != nil {
		return nil, fmt.Errorf("target node not found: %w", err)
	}

	tmpDir, err := os.MkdirTemp("", "mcui-3xui-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	dbPath := filepath.Join(tmpDir, "x-ui.db")
	if err := os.WriteFile(dbPath, dbBytes, 0o600); err != nil {
		return nil, err
	}

	srcDB, err := gorm.Open(sqlite.Open(dbPath+"?mode=ro"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open x-ui.db: %w", err)
	}
	if sqlDB, err := srcDB.DB(); err == nil {
		defer sqlDB.Close()
	}

	var xuiInbounds []xuiInboundRow
	if err := srcDB.Raw(`SELECT id, up, down, remark, enable, listen, port, protocol, settings, stream_settings, tag, sniffing FROM inbounds ORDER BY id ASC`).Scan(&xuiInbounds).Error; err != nil {
		return nil, fmt.Errorf("read 3x-ui inbounds table: %w", err)
	}

	trafficByEmail := make(map[string]xuiClientTrafficRow)
	var xuiTraffics []xuiClientTrafficRow
	if err := srcDB.Raw(`SELECT inbound_id, enable, email, up, down, expiry_time, total, reset FROM client_traffics`).Scan(&xuiTraffics).Error; err == nil {
		for _, ct := range xuiTraffics {
			email := strings.TrimSpace(ct.Email)
			if email == "" {
				continue
			}
			prev, exists := trafficByEmail[email]
			if !exists {
				trafficByEmail[email] = ct
			} else {
				prev.Up += ct.Up
				prev.Down += ct.Down
				if ct.Total > prev.Total {
					prev.Total = ct.Total
				}
				if ct.ExpiryTime > prev.ExpiryTime {
					prev.ExpiryTime = ct.ExpiryTime
				}
				trafficByEmail[email] = prev
			}
		}
	}

	report := &Import3xUIReport{}
	supportedProtocols := map[string]proto.ProtocolType{
		"vless":       proto.ProtocolVLESS,
		"vmess":       proto.ProtocolVMess,
		"trojan":      proto.ProtocolTrojan,
		"shadowsocks": proto.ProtocolShadowsocks,
	}

	err = inboundWrite(s.db.WithContext(ctx), func(tx *gorm.DB) error {
		inbounds := NewInboundService(tx, nil)
		for _, xib := range xuiInbounds {
			mappedProto, ok := supportedProtocols[strings.ToLower(strings.TrimSpace(xib.Protocol))]
			if !ok {
				report.InboundsSkipped++
				report.Warnings = append(report.Warnings, fmt.Sprintf("跳过不支持的协议入站 #%d (%s: %s)", xib.ID, xib.Remark, xib.Protocol))
				continue
			}
			if xib.Port < 1 || xib.Port > 65535 {
				report.InboundsSkipped++
				report.Warnings = append(report.Warnings, fmt.Sprintf("跳过无效端口入站 #%d (%s: port=%d)", xib.ID, xib.Remark, xib.Port))
				continue
			}

			if err := inbounds.checkPortConflicts(InboundInput{NodeID: nodeID, CoreType: coreType, Port: xib.Port}, 0); err != nil {
				if !errors.Is(err, errPortConflict) {
					return err
				}
				report.InboundsSkipped++
				report.Warnings = append(report.Warnings, fmt.Sprintf("跳过端口冲突入站 #%d (%s: port=%d 已被占用)", xib.ID, xib.Remark, xib.Port))
				continue
			}

			// Extract clients from settings JSON and strip clients array for MCUI inbound storage.
			var settingsMap map[string]any
			var rawClients []xuiRawClient
			if strings.TrimSpace(xib.Settings) != "" {
				if err := json.Unmarshal([]byte(xib.Settings), &settingsMap); err == nil {
					if rawArr, exists := settingsMap["clients"]; exists {
						if b, err := json.Marshal(rawArr); err == nil {
							_ = json.Unmarshal(b, &rawClients)
						}
						delete(settingsMap, "clients")
					}
				}
			}
			if settingsMap == nil {
				settingsMap = map[string]any{}
			}
			cleanedSettings, _ := json.Marshal(settingsMap)

			listen := strings.TrimSpace(xib.Listen)
			if listen == "" {
				listen = "0.0.0.0"
			}
			remark := strings.TrimSpace(xib.Remark)
			if remark == "" {
				remark = fmt.Sprintf("3xui-%s-%d", mappedProto, xib.Port)
			}
			tag := strings.TrimSpace(xib.Tag)
			if tag == "" {
				tag = fmt.Sprintf("in-%d-%d", nodeID, xib.Port)
			}
			// Ensure unique tag
			var tagExists int64
			_ = tx.Model(&model.Inbound{}).Where("tag = ?", tag).Count(&tagExists).Error
			if tagExists > 0 {
				suffix, _ := crypto.RandomHex(3)
				tag = fmt.Sprintf("%s-%s", tag, suffix)
			}

			streamSettings := strings.TrimSpace(xib.StreamSettings)
			if streamSettings == "" {
				streamSettings = "{}"
			}
			sniffing := strings.TrimSpace(xib.Sniffing)
			if sniffing == "" {
				sniffing = `{"enabled":true,"destOverride":["http","tls","quic"]}`
			}

			if err := validateInboundInput(InboundInput{
				NodeID:          nodeID,
				CoreType:        coreType,
				Remark:          remark,
				Listen:          listen,
				ConnectIPFamily: "ipv4",
				Port:            xib.Port,
				Protocol:        mappedProto,
				Settings:        json.RawMessage(cleanedSettings),
				StreamSettings:  json.RawMessage(streamSettings),
				Sniffing:        json.RawMessage(sniffing),
			}); err != nil {
				report.InboundsSkipped++
				report.Warnings = append(report.Warnings, fmt.Sprintf("跳过不兼容入站 #%d (%s): %v", xib.ID, remark, err))
				continue
			}

			ib := model.Inbound{
				NodeID:          nodeID,
				CoreType:        coreType,
				Tag:             tag,
				Remark:          remark,
				Enable:          xib.Enable,
				Listen:          listen,
				ConnectIPFamily: "ipv4",
				Port:            xib.Port,
				Protocol:        mappedProto,
				Settings:        string(cleanedSettings),
				StreamSettings:  streamSettings,
				Sniffing:        sniffing,
				Up:              maxInt64(0, xib.Up),
				Down:            maxInt64(0, xib.Down),
			}
			if err := tx.Create(&ib).Error; err != nil {
				return fmt.Errorf("create inbound %q: %w", remark, err)
			}
			report.InboundsImported++

			for idx, rc := range rawClients {
				email := strings.TrimSpace(rc.Email)
				if email == "" {
					email = fmt.Sprintf("xui-%d-user-%d", xib.ID, idx+1)
				}
				if err := validateIdentifier("email", email); err != nil {
					report.Warnings = append(report.Warnings, fmt.Sprintf("跳过非法客户端邮箱 %q", email))
					continue
				}

				var cl model.Client
				findErr := tx.Where("email = ?", email).First(&cl).Error
				if errors.Is(findErr, gorm.ErrRecordNotFound) {
					uid := strings.TrimSpace(rc.ID)
					if _, perr := uuid.Parse(uid); perr != nil || len(uid) != 36 {
						uid = uuid.NewString()
					}
					pwd := strings.TrimSpace(rc.Password)
					if pwd == "" {
						pwd, _ = crypto.RandomHex(16)
					}
					subID := strings.TrimSpace(rc.SubID)
					if subID == "" || validateIdentifier("subId", subID) != nil {
						subID, _ = crypto.RandomHex(16)
					} else {
						var subConflict int64
						_ = tx.Model(&model.Client{}).Where("sub_id = ?", subID).Count(&subConflict).Error
						if subConflict > 0 {
							subID, _ = crypto.RandomHex(16)
						}
					}

					enable := true
					if rc.Enable != nil {
						enable = *rc.Enable
					}
					totalBytes := maxInt64(0, rc.TotalGB)
					expiry := maxInt64(0, rc.ExpiryTime)
					var up, down int64
					if ct, ok := trafficByEmail[email]; ok {
						up = maxInt64(0, ct.Up)
						down = maxInt64(0, ct.Down)
						if ct.Total > totalBytes {
							totalBytes = ct.Total
						}
						if ct.ExpiryTime > expiry {
							expiry = ct.ExpiryTime
						}
					}
					resetMode := "never"
					if rc.Reset > 0 {
						resetMode = "monthly"
					}
					if ct, ok := trafficByEmail[email]; ok && ct.Reset > 0 {
						resetMode = "monthly"
					}

					cl = model.Client{
						Email:           email,
						SubID:           subID,
						UUID:            uid,
						Password:        pwd,
						Flow:            strings.TrimSpace(rc.Flow),
						TotalBytes:      totalBytes,
						Up:              up,
						Down:            down,
						ExpiryTime:      expiry,
						TrafficReset:    resetMode,
						TrafficResetDay: 1,
						Enable:          enable,
						Comment:         strings.TrimSpace(rc.Comment),
					}
					if ct, ok := trafficByEmail[email]; ok && !ct.Enable {
						cl.Enable = false
					}
					refreshClientAccess(&cl, time.Now().UnixMilli())
					if err := tx.Create(&cl).Error; err != nil {
						return fmt.Errorf("create client %q: %w", email, err)
					}
					report.ClientsImported++
				} else if findErr != nil {
					return findErr
				} else {
					report.ClientsMerged++
				}

				var existingLink int64
				_ = tx.Model(&model.ClientInbound{}).Where("client_id = ? AND inbound_id = ?", cl.ID, ib.ID).Count(&existingLink).Error
				if existingLink == 0 {
					if err := tx.Create(&model.ClientInbound{ClientID: cl.ID, InboundID: ib.ID}).Error; err != nil {
						return err
					}
					report.BindingsCreated++
				}
			}
		}

		if report.InboundsImported > 0 || report.BindingsCreated > 0 {
			if err := tx.Model(&model.Node{}).Where("id = ?", nodeID).Update("config_dirty", true).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
