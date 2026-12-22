package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

const batchUpdateConcurrency = 5

// Only the Master chooses the release and download URLs. TargetVersion is the
// version the operator confirmed, not an instruction to install an arbitrary tag.
type AgentBatchUpdate struct {
	ID            string          `json:"id"`
	TargetVersion string          `json:"targetVersion"`
	Accepted      []uint          `json:"accepted"`
	Skipped       map[uint]string `json:"skipped"`
}

type agentUpdateTunnel interface {
	IsOnline(uint) bool
	TriggerAgentUpdate(context.Context, uint, proto.AgentUpdateRequest) error
}

func (s *AgentUpdateService) checkUpdateNode(node *model.Node) error {
	if s.tunnels == nil || !s.tunnels.IsOnline(node.ID) {
		return errors.New("agent node is offline")
	}
	if node.OS != "linux" || (node.Arch != "amd64" && node.Arch != "arm64") {
		return fmt.Errorf("unsupported agent platform %s/%s", node.OS, node.Arch)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.canSelfUpdate[node.ID] {
		return errors.New("当前 Agent 版本不支持远程一键更新，请先通过「操作命令」手动更新一次")
	}
	if s.updateStatusLocked(node.ID).State == "updating" {
		return errors.New("agent update is already in progress")
	}
	return nil
}

// Reserve before returning to the browser. A zero StartedAt means queued;
// download and queue time must not consume the Agent's reporting deadline.
func (s *AgentUpdateService) reserveUpdate(node *model.Node, rel *AgentReleaseInfo, id string) error {
	if _, ok := rel.Assets[node.Arch]; !ok {
		return fmt.Errorf("release %s does not include linux/%s binary", rel.Version, node.Arch)
	}
	if !IsAgentVersionOlder(node.AgentVersion, rel.Version) {
		return fmt.Errorf("agent is already at %s (latest %s)", node.AgentVersion, rel.Version)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.updateStatusLocked(node.ID).State == "updating" {
		return errors.New("agent update is already in progress")
	}
	s.nodeStates[node.ID] = nodeUpdateStatus{State: "updating", TargetVersion: rel.Version, AttemptID: id}
	return nil
}

func (s *AgentUpdateService) TriggerBatchUpdate(ctx context.Context, ids []uint, target string) (*AgentBatchUpdate, error) {
	if len(ids) == 0 || target == "" {
		return nil, errors.New("nodeIds and targetVersion are required")
	}
	seen := make(map[uint]bool, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			return nil, errors.New("invalid or duplicate node ID")
		}
		seen[id] = true
	}
	rel, err := s.GetLatestRelease(ctx, s.CheckDevEnabled(), true)
	if err != nil {
		return nil, err
	}
	if rel.Version != target {
		return nil, fmt.Errorf("最新版本已变更为 %s，请刷新后重新确认", rel.Version)
	}
	var nodes []model.Node
	if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&nodes).Error; err != nil {
		return nil, err
	}
	batch := &AgentBatchUpdate{ID: uuid.NewString(), TargetVersion: target, Accepted: []uint{}, Skipped: make(map[uint]string)}
	for _, id := range ids {
		batch.Skipped[id] = "node not found"
	}
	jobs := make(chan model.Node, len(nodes))
	for _, node := range nodes {
		err := s.checkUpdateNode(&node)
		if err == nil {
			err = s.reserveUpdate(&node, rel, batch.ID)
		}
		if err != nil {
			batch.Skipped[node.ID] = err.Error()
			continue
		}
		delete(batch.Skipped, node.ID)
		batch.Accepted = append(batch.Accepted, node.ID)
		jobs <- node
	}
	close(jobs)

	// Each architecture gets a single download (including failures) per batch.
	// The workers outlive the HTTP request; both downloads and RPCs are bounded.
	files := make(map[string]func() (cachedBinaryFile, error))
	for arch, asset := range rel.Assets {
		files[arch] = sync.OnceValues(func() (cachedBinaryFile, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
			defer cancel()
			return s.ensureBinaryCached(ctx, target, asset)
		})
	}
	for range min(batchUpdateConcurrency, len(batch.Accepted)) {
		go func() {
			for node := range jobs {
				s.dispatchUpdate(context.Background(), node, batch.ID, files[node.Arch])
			}
		}()
	}
	return batch, nil
}

func (s *AgentUpdateService) dispatchUpdate(ctx context.Context, node model.Node, id string, binary func() (cachedBinaryFile, error)) (err error) {
	defer func() {
		if err != nil {
			s.mu.Lock()
			st := s.nodeStates[node.ID]
			if st.AttemptID == id && st.State == "updating" {
				st.State, st.Error = "failed", err.Error()
				s.nodeStates[node.ID] = st
			}
			s.mu.Unlock()
			s.broadcastNode(node.ID)
		}
	}()
	cached, err := binary()
	if err != nil {
		return err
	}
	// The node may have reconnected, upgraded, or disappeared while queued.
	var current model.Node
	if err := s.db.WithContext(ctx).First(&current, node.ID).Error; err != nil {
		return err
	}
	s.mu.Lock()
	st := s.nodeStates[node.ID]
	if st.AttemptID != id || st.State != "updating" {
		s.mu.Unlock()
		return nil // already reported the target or superseded
	}
	canUpdate := s.canSelfUpdate[node.ID]
	st.StartedAt = time.Now()
	s.nodeStates[node.ID] = st
	s.mu.Unlock()
	if !canUpdate || current.OS != node.OS || current.Arch != node.Arch || !IsAgentVersionOlder(current.AgentVersion, st.TargetVersion) || !s.tunnels.IsOnline(node.ID) {
		return errors.New("node is no longer eligible for this update")
	}
	s.broadcastNode(node.ID)
	rpcCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = s.tunnels.TriggerAgentUpdate(rpcCtx, node.ID, proto.AgentUpdateRequest{
		Version: st.TargetVersion, Size: cached.Size, SHA256: cached.SHA256,
	})
	if err != nil && strings.Contains(err.Error(), "HTTP 404") {
		return errors.New("当前 Agent 版本不支持远程一键更新，请先通过「操作命令」手动更新一次")
	}
	return err
}
