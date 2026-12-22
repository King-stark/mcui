package tsubasa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/hurried9326/mcui/pkg/proto"
)

func writeSecret(dir string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, ".tsubasa-*")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (d *Driver) revokeLocked() error {
	d.stopLocked()
	d.hash = ""
	// Even if unlink fails, Start, Restart and boot must ignore the old LKG.
	blockErr := os.WriteFile(d.lkgBlock(), []byte("revoked"), 0o600)
	if err := errors.Join(blockErr, removeIfPresent(d.lkg())); err != nil {
		return fmt.Errorf("revoke Tsubasa configuration: %w", err)
	}
	return nil
}

func (d *Driver) loadLocked() (*serverConfig, error) {
	if _, err := os.Stat(d.lkgBlock()); err == nil {
		return nil, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	raw, err := os.ReadFile(d.lkg())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ib proto.InboundSpec
	if err := json.Unmarshal(raw, &ib); err != nil {
		return nil, fmt.Errorf("read Tsubasa LKG: %w", err)
	}
	return render(ib)
}

func (d *Driver) RestoreLKG(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.restoreLocked(ctx, true)
}

func (d *Driver) restoreLocked(ctx context.Context, boot bool) error {
	if d.cmd != nil {
		return nil
	}
	if d.state == proto.CoreUninstalled {
		if boot {
			return nil
		}
		return errors.New("Tsubasa is not installed")
	}
	cfg, err := d.loadLocked()
	if err != nil {
		return d.failLocked(err)
	}
	if cfg == nil {
		if boot {
			return nil
		}
		return errors.New("Tsubasa configuration missing or revoked; re-apply desired state")
	}
	if err := d.launchLocked(ctx, cfg); err != nil {
		return d.failLocked(err)
	}
	return nil
}

func (d *Driver) ApplyState(ctx context.Context, spec proto.DesiredCoreSpec) (proto.ApplyStateResponse, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var result proto.ApplyStateResponse
	if d.state == proto.CoreUninstalled {
		return result, errors.New("Tsubasa is not installed")
	}
	if len(spec.Inbounds) > 1 {
		err := errors.New("Tsubasa supports only one inbound per node")
		return result, d.failLocked(errors.Join(err, d.revokeLocked()))
	}
	if len(spec.Inbounds) == 0 || len(spec.Inbounds[0].Users) == 0 {
		if err := d.revokeLocked(); err != nil {
			return result, d.failLocked(err)
		}
		d.hash = "empty"
		return proto.ApplyStateResponse{Applied: true, ConfigHash: d.hash}, nil
	}
	cfg, err := render(spec.Inbounds[0])
	if err == nil {
		err = cfg.settings.ValidateVersion(d.version)
	}
	if err != nil {
		// We cannot prove that a rejected candidate still grants the old access.
		return result, d.failLocked(errors.Join(err, d.revokeLocked()))
	}
	old, err := d.loadLocked()
	if err != nil {
		d.logs.Append("Discarding invalid Tsubasa LKG: " + err.Error())
	}
	wasRunning := d.cmd != nil
	if wasRunning && cfg.hash == d.hash && old != nil && cfg.hash == old.hash {
		d.errorMsg = ""
		return proto.ApplyStateResponse{Applied: true, HotApplied: true, ConfigHash: d.hash}, nil
	}
	// Block unsafe recovery before staging anything, including on disk errors
	// or an Agent crash between stopping the old and starting the new server.
	if !cfg.permits(old) || (wasRunning && d.hash != old.hash) {
		if err := d.revokeLocked(); err != nil {
			return result, d.failLocked(err)
		}
		old = nil
	}
	staged, err := writeSecret(d.dir, cfg.raw)
	if err != nil {
		return result, d.failLocked(err)
	}
	defer os.Remove(staged)
	d.stopLocked()
	if err = d.launchLocked(ctx, cfg); err == nil {
		err = os.Rename(staged, d.lkg())
	}
	if err != nil {
		d.stopLocked()
		d.hash = ""
		if old != nil && wasRunning {
			err = errors.Join(err, d.launchLocked(context.WithoutCancel(ctx), old))
		}
		return result, d.failLocked(err)
	}
	if err := removeIfPresent(d.lkgBlock()); err != nil {
		return result, d.failLocked(errors.Join(err, d.revokeLocked()))
	}
	return proto.ApplyStateResponse{Applied: true, ConfigHash: d.hash}, nil
}
