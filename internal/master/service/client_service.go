package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

type ClientService struct {
	db        *gorm.DB
	reconcile *ReconcileService
}

func NewClientService(gdb *gorm.DB, reconcile *ReconcileService) *ClientService {
	return &ClientService{db: gdb, reconcile: reconcile}
}

type ClientInput struct {
	Email           string          `json:"email"`
	SubID           string          `json:"subId"`
	UUID            string          `json:"uuid"`
	Password        string          `json:"password"`
	Flow            string          `json:"flow"`
	TotalBytes      int64           `json:"totalBytes"`
	ExpiryTime      int64           `json:"expiryTime"`
	TrafficReset    string          `json:"trafficReset"`
	TrafficResetDay int             `json:"trafficResetDay"`
	Enable          *bool           `json:"enable,omitempty"`
	Comment         string          `json:"comment"`
	InboundIDs      []uint          `json:"inboundIds"`
	FlowOverrides   map[uint]string `json:"flowOverrides,omitempty"`
}

func validateIdentifier(label, val string) error {
	if val == "" || val == "." || val == ".." {
		return fmt.Errorf("%s is required", label)
	}
	for _, r := range val {
		if r == '/' || r == '\\' || r < 0x20 || unicode.IsSpace(r) {
			return fmt.Errorf("%s contains invalid characters", label)
		}
	}
	return nil
}

func (s *ClientService) ListClients() ([]model.Client, error) {
	var clients []model.Client
	if err := s.db.Order("id ASC").Find(&clients).Error; err != nil {
		return nil, err
	}
	if len(clients) == 0 {
		return clients, nil
	}

	var links []model.ClientInbound
	if err := s.db.Order("inbound_id ASC").Find(&links).Error; err != nil {
		return nil, err
	}
	byClient := make(map[uint][]model.ClientInbound, len(clients))
	for _, lk := range links {
		byClient[lk.ClientID] = append(byClient[lk.ClientID], lk)
	}
	for i := range clients {
		attachBindings(&clients[i], byClient[clients[i].ID])
	}
	return clients, nil
}

func (s *ClientService) GetClient(id uint) (*model.Client, error) {
	var cl model.Client
	if err := s.db.First(&cl, id).Error; err != nil {
		return nil, err
	}
	var links []model.ClientInbound
	if err := s.db.Where("client_id = ?", cl.ID).Order("inbound_id ASC").Find(&links).Error; err != nil {
		return nil, err
	}
	attachBindings(&cl, links)
	return &cl, nil
}

func attachBindings(cl *model.Client, links []model.ClientInbound) {
	cl.InboundIDs = make([]uint, 0, len(links))
	for _, lk := range links {
		cl.InboundIDs = append(cl.InboundIDs, lk.InboundID)
		if lk.FlowOverride != "" {
			if cl.FlowOverrides == nil {
				cl.FlowOverrides = make(map[uint]string)
			}
			cl.FlowOverrides[lk.InboundID] = lk.FlowOverride
		}
		if lk.TunnelIP != "" {
			if cl.TunnelIPs == nil {
				cl.TunnelIPs = make(map[uint]string)
			}
			cl.TunnelIPs[lk.InboundID] = lk.TunnelIP
		}
	}
}

func (s *ClientService) CreateClient(ctx context.Context, in ClientInput) (*model.Client, error) {
	return s.createClient(ctx, in, true)
}

// CreateClientWithoutReconcile creates a client without immediately triggering node reconciliation.
// Batch importers (such as LDAP sync) can reconcile all affected nodes once after finishing.
func (s *ClientService) CreateClientWithoutReconcile(ctx context.Context, in ClientInput) (*model.Client, error) {
	return s.createClient(ctx, in, false)
}

func (s *ClientService) createClient(ctx context.Context, in ClientInput, reconcile bool) (*model.Client, error) {
	if err := validateClientInput(in); err != nil {
		return nil, err
	}
	email := strings.TrimSpace(in.Email)
	if err := validateIdentifier("email", email); err != nil {
		return nil, err
	}
	subID := strings.TrimSpace(in.SubID)
	if subID == "" {
		var err error
		subID, err = crypto.RandomHex(16)
		if err != nil {
			return nil, fmt.Errorf("generate subscription ID: %w", err)
		}
	}
	if err := validateIdentifier("subId", subID); err != nil {
		return nil, err
	}

	uid := strings.TrimSpace(in.UUID)
	if uid == "" {
		uid = uuid.NewString()
	}
	pwd := strings.TrimSpace(in.Password)
	if pwd == "" {
		var err error
		pwd, err = crypto.RandomHex(32)
		if err != nil {
			return nil, fmt.Errorf("generate client password: %w", err)
		}
	}
	enable := true
	if in.Enable != nil {
		enable = *in.Enable
	}

	inboundIDs := dedupeUints(in.InboundIDs)
	affectedNodes, err := s.resolveNodesForInbounds(inboundIDs)
	if err != nil {
		return nil, err
	}

	trafficReset, trafficResetDay := normalizeTrafficReset(in.TrafficReset, in.TrafficResetDay)
	cl := model.Client{
		Email:           email,
		SubID:           subID,
		UUID:            uid,
		Password:        pwd,
		Flow:            strings.TrimSpace(in.Flow),
		TotalBytes:      in.TotalBytes,
		ExpiryTime:      in.ExpiryTime,
		TrafficReset:    trafficReset,
		TrafficResetDay: trafficResetDay,
		Enable:          enable,
		Comment:         strings.TrimSpace(in.Comment),
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&cl).Error; err != nil {
			return err
		}
		for _, ibID := range inboundIDs {
			ov := strings.TrimSpace(in.FlowOverrides[ibID])
			if err := tx.Create(&model.ClientInbound{ClientID: cl.ID, InboundID: ibID, FlowOverride: ov}).Error; err != nil {
				return err
			}
		}
		if len(inboundIDs) == 0 {
			return nil
		}
		if err := validateSOCKSBindings(tx, "client_id", cl.ID); err != nil {
			return err
		}
		return ensureClientTunnels(tx, &cl)
	})
	if err != nil {
		return nil, err
	}
	cl.InboundIDs = inboundIDs
	if len(in.FlowOverrides) > 0 {
		cleanFlows := make(map[uint]string)
		for _, ibID := range inboundIDs {
			if ov := strings.TrimSpace(in.FlowOverrides[ibID]); ov != "" {
				cleanFlows[ibID] = ov
			}
		}
		if len(cleanFlows) > 0 {
			cl.FlowOverrides = cleanFlows
		}
	}

	if reconcile {
		syncResult := reconcileNodes(ctx, s.db, s.reconcile, affectedNodes)
		cl.SyncStatus = syncResult.SyncStatus
		cl.SyncErrors = syncResult.SyncErrors
	} else if len(affectedNodes) > 0 {
		_ = s.db.Model(&model.Node{}).Where("id IN ?", affectedNodes).Update("config_dirty", true).Error
	}
	return &cl, nil
}

func (s *ClientService) UpdateClient(ctx context.Context, id uint, in ClientInput) (*model.Client, error) {
	if err := validateClientInput(in); err != nil {
		return nil, err
	}
	var existing model.Client
	if err := s.db.WithContext(ctx).First(&existing, id).Error; err != nil {
		return nil, err
	}

	var prevInboundIDs []uint
	if err := s.db.Model(&model.ClientInbound{}).Where("client_id = ?", id).Pluck("inbound_id", &prevInboundIDs).Error; err != nil {
		return nil, err
	}
	prevNodes, err := s.resolveNodesForInbounds(prevInboundIDs)
	if err != nil {
		return nil, err
	}
	trafficReset, trafficResetDay := normalizeTrafficReset(in.TrafficReset, in.TrafficResetDay)
	updates := map[string]any{
		"flow":              strings.TrimSpace(in.Flow),
		"total_bytes":       in.TotalBytes,
		"expiry_time":       in.ExpiryTime,
		"traffic_reset":     trafficReset,
		"traffic_reset_day": trafficResetDay,
		"comment":           strings.TrimSpace(in.Comment),
	}
	if in.TotalBytes != existing.TotalBytes {
		used := existing.Up + existing.Down
		if in.TotalBytes <= 0 {
			updates["alerted80"] = false
			updates["alerted100"] = false
		} else {
			if used < in.TotalBytes {
				updates["alerted100"] = false
			}
			if float64(used) < float64(in.TotalBytes)*0.8 {
				updates["alerted80"] = false
			}
		}
	}

	if email := strings.TrimSpace(in.Email); email != "" {
		if err := validateIdentifier("email", email); err != nil {
			return nil, err
		}
		updates["email"] = email
	}
	if subID := strings.TrimSpace(in.SubID); subID != "" {
		if err := validateIdentifier("subId", subID); err != nil {
			return nil, err
		}
		updates["sub_id"] = subID
	}
	if uid := strings.TrimSpace(in.UUID); uid != "" {
		updates["uuid"] = uid
	}
	if pwd := strings.TrimSpace(in.Password); pwd != "" {
		updates["password"] = pwd
	}
	if in.Enable != nil {
		updates["enable"] = *in.Enable
	}

	nextInboundIDs := dedupeUints(in.InboundIDs)
	nextNodes, err := s.resolveNodesForInbounds(nextInboundIDs)
	if err != nil {
		return nil, err
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		updated := tx.Model(&model.Client{}).Where("id = ?", id).Updates(updates)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if in.InboundIDs != nil {
			var prevLinks []model.ClientInbound
			if err := tx.Where("client_id = ?", id).Find(&prevLinks).Error; err != nil {
				return err
			}
			previous := make(map[uint]model.ClientInbound, len(prevLinks))
			for _, lk := range prevLinks {
				previous[lk.InboundID] = lk
			}
			if err := tx.Where("client_id = ?", id).Delete(&model.ClientInbound{}).Error; err != nil {
				return err
			}
			for _, ibID := range nextInboundIDs {
				ov := previous[ibID].FlowOverride
				if in.FlowOverrides != nil {
					ov = strings.TrimSpace(in.FlowOverrides[ibID])
				}
				if err := tx.Create(&model.ClientInbound{ClientID: id, InboundID: ibID, FlowOverride: ov, TunnelIP: previous[ibID].TunnelIP}).Error; err != nil {
					return err
				}
			}
		} else if in.FlowOverrides != nil {
			for ibID, rawOv := range in.FlowOverrides {
				ov := strings.TrimSpace(rawOv)
				if err := tx.Model(&model.ClientInbound{}).
					Where("client_id = ? AND inbound_id = ?", id, ibID).
					Update("flow_override", ov).Error; err != nil {
					return err
				}
			}
		}
		if in.InboundIDs != nil || updates["email"] != nil || updates["password"] != nil {
			if err := validateSOCKSBindings(tx, "client_id", id); err != nil {
				return err
			}
		}
		if in.InboundIDs != nil || strings.TrimSpace(in.Password) != "" {
			return ensureClientTunnels(tx, &existing)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	allNodes := dedupeUints(append(prevNodes, nextNodes...))
	syncResult := reconcileNodes(ctx, s.db, s.reconcile, allNodes)
	cl, err := s.GetClient(id)
	if err != nil {
		return nil, err
	}
	cl.SyncStatus = syncResult.SyncStatus
	cl.SyncErrors = syncResult.SyncErrors
	return cl, nil
}

// RFC 1929 encodes each length in one byte. Check the effective bindings after
// edits (including protocol changes), counting UTF-8 bytes rather than runes.
func validateSOCKSBindings(tx *gorm.DB, column string, id uint) error {
	var invalid int64
	err := tx.Model(&model.ClientInbound{}).
		Joins("JOIN clients ON clients.id = client_inbounds.client_id").
		Joins("JOIN inbounds ON inbounds.id = client_inbounds.inbound_id").
		Where(map[string]any{column: id}).Where("inbounds.protocol = ?", proto.ProtocolSOCKS).
		Where("length(CAST(clients.email AS BLOB)) NOT BETWEEN 1 AND 255 OR length(CAST(clients.password AS BLOB)) NOT BETWEEN 1 AND 255").
		Count(&invalid).Error
	if err != nil {
		return err
	}
	if invalid != 0 {
		return errors.New("SOCKS5 username and password must each be 1-255 bytes")
	}
	return nil
}

func validateClientInput(in ClientInput) error {
	if in.TotalBytes < 0 || in.ExpiryTime < 0 {
		return errors.New("totalBytes and expiryTime must not be negative")
	}
	if tr := strings.ToLower(strings.TrimSpace(in.TrafficReset)); tr != "" {
		switch tr {
		case "never", "daily", "weekly", "monthly":
		default:
			return errors.New("trafficReset must be one of never, daily, weekly, monthly")
		}
	}
	if in.TrafficResetDay < 0 || in.TrafficResetDay > 31 {
		return errors.New("trafficResetDay must be between 1 and 31")
	}
	if value := strings.TrimSpace(in.UUID); value != "" {
		if _, err := uuid.Parse(value); err != nil || len(value) != 36 {
			return errors.New("uuid must be a valid UUID in canonical format")
		}
	}
	switch strings.TrimSpace(in.Flow) {
	case "", "xtls-rprx-vision", "xtls-rprx-vision-udp443":
	default:
		return fmt.Errorf("unsupported flow %q", in.Flow)
	}
	for _, rawOv := range in.FlowOverrides {
		switch strings.TrimSpace(rawOv) {
		case "", "none", "xtls-rprx-vision", "xtls-rprx-vision-udp443":
		default:
			return fmt.Errorf("unsupported flowOverride %q", rawOv)
		}
	}
	return nil
}

func normalizeTrafficReset(reset string, day int) (string, int) {
	tr := strings.ToLower(strings.TrimSpace(reset))
	switch tr {
	case "daily", "weekly", "monthly":
	default:
		tr = "never"
	}
	if day <= 0 {
		day = 1
	}
	if tr == "weekly" && day > 7 {
		day = 7
	} else if day > 31 {
		day = 31
	}
	return tr, day
}

// latestTrafficCycleStart returns the most recent UTC cycle boundary at or before now.
func latestTrafficCycleStart(now time.Time, reset string, day int) (time.Time, bool) {
	u := now.UTC()
	switch reset {
	case "daily":
		return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC), true
	case "weekly":
		if day < 1 || day > 7 {
			day = 1
		}
		// Go Weekday: Sunday=0, Monday=1..Saturday=6; map to 1=Mon..7=Sun
		curWD := int(u.Weekday())
		if curWD == 0 {
			curWD = 7
		}
		diff := curWD - day
		if diff < 0 {
			diff += 7
		}
		d := u.AddDate(0, 0, -diff)
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), true
	case "monthly":
		if day < 1 {
			day = 1
		}
		if day > 31 {
			day = 31
		}
		daysInMonth := func(y int, m time.Month) int {
			return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
		}
		targetDay := day
		if maxD := daysInMonth(u.Year(), u.Month()); targetDay > maxD {
			targetDay = maxD
		}
		boundary := time.Date(u.Year(), u.Month(), targetDay, 0, 0, 0, 0, time.UTC)
		if u.Before(boundary) {
			prev := time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
			prevDay := day
			if maxD := daysInMonth(prev.Year(), prev.Month()); prevDay > maxD {
				prevDay = maxD
			}
			boundary = time.Date(prev.Year(), prev.Month(), prevDay, 0, 0, 0, 0, time.UTC)
		}
		return boundary, true
	default:
		return time.Time{}, false
	}
}

// ResetDueClients resets traffic for clients whose scheduled reset boundary has passed.
func (s *ClientService) ResetDueClients(now time.Time) ([]uint, error) {
	var clients []model.Client
	if err := s.db.Where("traffic_reset <> '' AND traffic_reset <> 'never'").Find(&clients).Error; err != nil {
		return nil, err
	}
	if len(clients) == 0 {
		return nil, nil
	}
	nowMs := now.UTC().UnixMilli()
	var resetIDs []uint
	err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, cl := range clients {
			boundary, ok := latestTrafficCycleStart(now, cl.TrafficReset, cl.TrafficResetDay)
			if !ok {
				continue
			}
			boundaryMs := boundary.UnixMilli()
			lastMark := cl.LastTrafficResetAt
			if lastMark == 0 {
				lastMark = cl.CreatedAt
			}
			if boundaryMs <= lastMark {
				continue
			}
			updates := map[string]any{
				"up":                    0,
				"down":                  0,
				"alerted80":             false,
				"alerted100":            false,
				"last_traffic_reset_at": nowMs,
			}
			if cl.ExpiryTime == 0 || cl.ExpiryTime > nowMs {
				updates["enable"] = true
			}
			if err := tx.Model(&model.Client{}).Where("id = ?", cl.ID).Updates(updates).Error; err != nil {
				return err
			}
			resetIDs = append(resetIDs, cl.ID)
		}
		if len(resetIDs) == 0 {
			return nil
		}
		nodes := tx.Model(&model.Inbound{}).Select("inbounds.node_id").
			Joins("JOIN client_inbounds ON client_inbounds.inbound_id = inbounds.id").
			Where("client_inbounds.client_id IN ?", resetIDs)
		return tx.Model(&model.Node{}).Where("id IN (?)", nodes).Update("config_dirty", true).Error
	})
	if err != nil {
		return nil, err
	}
	return resetIDs, nil
}

func (s *ClientService) ResetClientSubID(ctx context.Context, id uint) (*model.Client, error) {
	var existing model.Client
	if err := s.db.WithContext(ctx).First(&existing, id).Error; err != nil {
		return nil, err
	}
	newSubID, err := crypto.RandomHex(16)
	if err != nil {
		return nil, fmt.Errorf("generate subscription ID: %w", err)
	}
	if err := s.db.WithContext(ctx).Model(&model.Client{}).Where("id = ?", id).Update("sub_id", newSubID).Error; err != nil {
		return nil, err
	}
	return s.GetClient(id)
}

func (s *ClientService) RenewClientByEmail(ctx context.Context, email string, days int) (*model.Client, error) {
	if days <= 0 || days > 3650 {
		return nil, errors.New("days must be between 1 and 3650")
	}
	var cl model.Client
	if err := s.db.WithContext(ctx).Where("email = ?", strings.TrimSpace(email)).First(&cl).Error; err != nil {
		return nil, err
	}
	base := time.Now().UTC()
	if cl.ExpiryTime > base.UnixMilli() {
		base = time.UnixMilli(cl.ExpiryTime).UTC()
	}
	nextExpiry := base.AddDate(0, 0, days).UnixMilli()
	if err := s.db.WithContext(ctx).Model(&cl).Updates(map[string]any{
		"expiry_time": nextExpiry,
		"enable":      true,
	}).Error; err != nil {
		return nil, err
	}
	var inboundIDs []uint
	_ = s.db.Model(&model.ClientInbound{}).Where("client_id = ?", cl.ID).Pluck("inbound_id", &inboundIDs).Error
	nodes, _ := s.resolveNodesForInbounds(inboundIDs)
	syncResult := reconcileNodes(ctx, s.db, s.reconcile, nodes)
	updated, err := s.GetClient(cl.ID)
	if err != nil {
		return nil, err
	}
	updated.SyncStatus = syncResult.SyncStatus
	updated.SyncErrors = syncResult.SyncErrors
	return updated, nil
}

// DisableExpired runs independently of traffic reports, including SS2022 single-user mode.
func (s *ClientService) DisableExpired(now int64) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var ids []uint
		if err := tx.Model(&model.Client{}).Where("enable = ? AND expiry_time > 0 AND expiry_time <= ?", true, now).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := tx.Model(&model.Client{}).Where("id IN ?", ids).Update("enable", false).Error; err != nil {
			return err
		}
		nodes := tx.Model(&model.Inbound{}).Select("inbounds.node_id").
			Joins("JOIN client_inbounds ON client_inbounds.inbound_id = inbounds.id").
			Where("client_inbounds.client_id IN ?", ids)
		return tx.Model(&model.Node{}).Where("id IN (?)", nodes).Update("config_dirty", true).Error
	})
}

func (s *ClientService) ResetClientTraffic(ctx context.Context, id uint) (*model.Client, error) {
	var existing model.Client
	if err := s.db.First(&existing, id).Error; err != nil {
		return nil, err
	}
	nowMs := time.Now().UTC().UnixMilli()
	updates := map[string]any{
		"up":                    0,
		"down":                  0,
		"alerted80":             false,
		"alerted100":            false,
		"last_traffic_reset_at": nowMs,
	}
	if existing.ExpiryTime == 0 || existing.ExpiryTime > nowMs {
		updates["enable"] = true
	}
	if err := s.db.Model(&model.Client{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}

	var inboundIDs []uint
	if err := s.db.Model(&model.ClientInbound{}).Where("client_id = ?", id).Pluck("inbound_id", &inboundIDs).Error; err != nil {
		return nil, err
	}
	nodes, err := s.resolveNodesForInbounds(inboundIDs)
	if err != nil {
		return nil, err
	}
	syncResult := reconcileNodes(ctx, s.db, s.reconcile, nodes)
	cl, err := s.GetClient(id)
	if err != nil {
		return nil, err
	}
	cl.SyncStatus = syncResult.SyncStatus
	cl.SyncErrors = syncResult.SyncErrors
	return cl, nil
}

func (s *ClientService) DeleteClient(ctx context.Context, id uint) (ConfigSyncResult, error) {
	var inboundIDs []uint
	if err := s.db.Model(&model.ClientInbound{}).Where("client_id = ?", id).Pluck("inbound_id", &inboundIDs).Error; err != nil {
		return ConfigSyncResult{}, err
	}
	nodes, err := s.resolveNodesForInbounds(inboundIDs)
	if err != nil {
		return ConfigSyncResult{}, err
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("client_id = ?", id).Delete(&model.ClientInbound{}).Error; err != nil {
			return err
		}
		if err := tx.Where("client_id = ?", id).Delete(&model.SubscriptionProfile{}).Error; err != nil {
			return err
		}
		res := tx.Delete(&model.Client{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		return ConfigSyncResult{}, err
	}
	return reconcileNodes(ctx, s.db, s.reconcile, nodes), nil
}

func (s *ClientService) resolveNodesForInbounds(inboundIDs []uint) ([]uint, error) {
	if len(inboundIDs) == 0 {
		return nil, nil
	}
	var inbounds []model.Inbound
	if err := s.db.Select("id, node_id").Where("id IN ?", inboundIDs).Find(&inbounds).Error; err != nil {
		return nil, err
	}
	if len(inbounds) != len(inboundIDs) {
		return nil, errors.New("one or more selected inbounds do not exist")
	}
	nodes := make([]uint, 0, len(inbounds))
	for _, ib := range inbounds {
		nodes = append(nodes, ib.NodeID)
	}
	return dedupeUints(nodes), nil
}

func dedupeUints(in []uint) []uint {
	seen := make(map[uint]struct{}, len(in))
	out := make([]uint, 0, len(in))
	for _, v := range in {
		if v == 0 {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
