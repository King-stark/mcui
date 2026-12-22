package service

import (
	"errors"
	"fmt"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"github.com/hurried9326/mcui/pkg/tsubasa"
	"gorm.io/gorm"
)

// Run after the client and its links have been written, under the same SQLite
// writer lock. Password-only edits must validate all retained bindings too.
func ensureClientTunnels(tx *gorm.DB, cl *model.Client) error {
	var inbounds []model.Inbound
	if err := tx.Select("id, settings").Where("core_type = ? AND id IN (?)", proto.CoreTsubasa,
		tx.Model(&model.ClientInbound{}).Select("inbound_id").Where("client_id = ?", cl.ID)).Find(&inbounds).Error; err != nil {
		return err
	}
	for _, ib := range inbounds {
		cfg, err := tsubasa.Parse([]byte(ib.Settings))
		if err != nil {
			return err
		}
		if err := ensureTsubasaBindings(tx, ib.ID, cfg); err != nil {
			return err
		}
	}
	if len(inbounds) == 0 {
		return nil
	}
	var links []model.ClientInbound
	if err := tx.Where("client_id = ? AND tunnel_ip <> ''", cl.ID).Find(&links).Error; err != nil {
		return err
	}
	cl.TunnelIPs = make(map[uint]string, len(links))
	for _, lk := range links {
		cl.TunnelIPs[lk.InboundID] = lk.TunnelIP
	}
	return nil
}

func ensureTsubasaBindings(tx *gorm.DB, id uint, cfg tsubasa.Settings) error {
	pool := cfg.ClientIPs()
	var peers []struct {
		ClientID uint
		Password string
		TunnelIP string
	}
	if err := tx.Model(&model.ClientInbound{}).Select("client_id, tunnel_ip, clients.password").
		Joins("JOIN clients ON clients.id = client_inbounds.client_id").
		Where("inbound_id = ?", id).Order("client_id").Limit(len(pool) + 1).Scan(&peers).Error; err != nil {
		return err
	}
	if len(peers) > len(pool) {
		return fmt.Errorf("Tsubasa subnet supports at most %d clients", len(pool))
	}
	// Reserve every valid existing lease (including disabled/expired accounts)
	// before assigning any new one. A subnet change only moves invalid leases.
	free := make(map[string]bool, len(pool))
	for _, ip := range pool {
		free[ip] = true
	}
	passwords := make(map[string]bool, len(peers))
	for i, peer := range peers {
		if err := tsubasa.ValidatePassword(peer.Password); err != nil {
			return err
		}
		if passwords[peer.Password] {
			return errors.New("Tsubasa clients on the same inbound must use distinct passwords")
		}
		passwords[peer.Password] = true
		if free[peer.TunnelIP] {
			delete(free, peer.TunnelIP)
		} else {
			peers[i].TunnelIP = ""
		}
	}
	for _, peer := range peers {
		if peer.TunnelIP != "" {
			continue
		}
		for !free[pool[0]] {
			pool = pool[1:]
		}
		if err := tx.Model(&model.ClientInbound{}).Where("inbound_id = ? AND client_id = ?", id, peer.ClientID).
			Update("tunnel_ip", pool[0]).Error; err != nil {
			return err
		}
		pool = pool[1:]
	}
	return nil
}
