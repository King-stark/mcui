package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	mcuiReleasesAPI            = "https://api.github.com/repos/hurried9326/mcui/releases"
	agentUpdateCheckDevKey     = "agent_update_check_dev"
	agentReleaseCacheTTL       = 15 * time.Minute
	maxAgentBinaryDownloadSize = 128 << 20 // 128 MiB
	agentUpdateTimeout         = 6 * time.Minute
)

type AgentUpdateSettings struct {
	CheckDev      bool   `json:"agentUpdateCheckDev"`
	LatestVersion string `json:"latestAgentVersion,omitempty"`
	CheckedAt     int64  `json:"checkedAt,omitempty"`
	CheckError    string `json:"checkError,omitempty"`
}

type AgentReleaseAsset struct {
	Arch   string
	URL    string
	SHA256 string
}

type AgentReleaseInfo struct {
	Version    string
	Prerelease bool
	Assets     map[string]AgentReleaseAsset // keyed by GOARCH ("amd64", "arm64")
}

type cachedBinaryFile struct {
	Path   string
	Size   int64
	SHA256 string
}

type nodeUpdateStatus struct {
	State         string
	Error         string
	TargetVersion string
	StartedAt     time.Time
}

type AgentUpdateService struct {
	db          *gorm.DB
	tunnels     *tunnel.Manager
	wsHub       *hub.Hub
	httpClient  *http.Client
	releasesURL string
	cacheDir    string

	mu            sync.RWMutex
	releases      []githubRelease
	fetchedAt     time.Time
	lastCheckErr  string
	refreshing    bool
	canSelfUpdate map[uint]bool
	nodeStates    map[uint]nodeUpdateStatus
	binaryCache   map[string]cachedBinaryFile // key: version + "/" + arch
}

func NewAgentUpdateService(gdb *gorm.DB, tunnels *tunnel.Manager, wsHub *hub.Hub, cacheDir string) *AgentUpdateService {
	if strings.TrimSpace(cacheDir) == "" {
		cacheDir = filepath.Join(os.TempDir(), "mcui-agent-cache")
	}
	return &AgentUpdateService{
		db:            gdb,
		tunnels:       tunnels,
		wsHub:         wsHub,
		httpClient:    &http.Client{Timeout: 30 * time.Second},
		releasesURL:   mcuiReleasesAPI,
		cacheDir:      cacheDir,
		canSelfUpdate: make(map[uint]bool),
		nodeStates:    make(map[uint]nodeUpdateStatus),
		binaryCache:   make(map[string]cachedBinaryFile),
	}
}

func (s *AgentUpdateService) SetReleasesURLForTest(u string) {
	s.mu.Lock()
	s.releasesURL = u
	s.fetchedAt = time.Time{}
	s.releases = nil
	s.mu.Unlock()
}

func (s *AgentUpdateService) SetHTTPClientForTest(c *http.Client) {
	s.mu.Lock()
	s.httpClient = c
	s.mu.Unlock()
}

func (s *AgentUpdateService) CheckDevEnabled() bool {
	var row model.Setting
	if err := s.db.Where("key = ?", agentUpdateCheckDevKey).First(&row).Error; err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(row.Value), "true")
}

func (s *AgentUpdateService) SetCheckDevEnabled(enabled bool) error {
	val := "false"
	if enabled {
		val = "true"
	}
	row := model.Setting{Key: agentUpdateCheckDevKey, Value: val}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&row).Error
}

func (s *AgentUpdateService) GetSettings(ctx context.Context, forceRefresh bool) (AgentUpdateSettings, error) {
	checkDev := s.CheckDevEnabled()
	rel, err := s.GetLatestRelease(ctx, checkDev, forceRefresh)
	s.mu.RLock()
	checkedAt := s.fetchedAt
	checkErr := s.lastCheckErr
	s.mu.RUnlock()

	out := AgentUpdateSettings{
		CheckDev: checkDev,
	}
	if !checkedAt.IsZero() {
		out.CheckedAt = checkedAt.UnixMilli()
	}
	if rel != nil {
		out.LatestVersion = rel.Version
	}
	if err != nil {
		out.CheckError = err.Error()
	} else if checkErr != "" {
		out.CheckError = checkErr
	}
	return out, nil
}

func (s *AgentUpdateService) UpdateSettings(ctx context.Context, checkDev bool) (AgentUpdateSettings, error) {
	if err := s.SetCheckDevEnabled(checkDev); err != nil {
		return AgentUpdateSettings{}, err
	}
	settings, err := s.GetSettings(ctx, false)
	s.broadcastAllNodesUpdated()
	return settings, err
}

func (s *AgentUpdateService) broadcastAllNodesUpdated() {
	if s.wsHub == nil {
		return
	}
	var nodes []model.Node
	if err := s.db.Preload("Cores").Order("id ASC").Find(&nodes).Error; err != nil {
		return
	}
	for i := range nodes {
		if s.tunnels != nil {
			nodes[i].Online = s.tunnels.IsOnline(nodes[i].ID)
		}
		s.EnrichNode(&nodes[i])
		s.wsHub.Broadcast("node.updated", &nodes[i])
	}
}

func (s *AgentUpdateService) RecordReport(nodeID uint, rep proto.AgentReport) {
	s.mu.Lock()
	s.canSelfUpdate[nodeID] = rep.CanSelfUpdate
	st := s.nodeStates[nodeID]
	if st.TargetVersion != "" && rep.AgentVersion == st.TargetVersion {
		// A delayed restart may succeed even after the timeout was displayed.
		delete(s.nodeStates, nodeID)
	} else {
		s.updateStatusLocked(nodeID)
	}
	shouldTriggerAsync := s.fetchedAt.IsZero() && !s.refreshing
	s.mu.Unlock()

	if shouldTriggerAsync {
		s.TriggerBackgroundRefresh()
	}
}

func (s *AgentUpdateService) TriggerBackgroundRefresh() {
	s.mu.Lock()
	if s.refreshing {
		s.mu.Unlock()
		return
	}
	s.refreshing = true
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			s.refreshing = false
			s.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		prev := s.currentLatestVersionLocked(s.CheckDevEnabled())
		_, err := s.GetLatestRelease(ctx, s.CheckDevEnabled(), false)
		if err != nil {
			slog.Debug("background agent release check failed", "err", err)
			return
		}
		cur := s.currentLatestVersionLocked(s.CheckDevEnabled())
		if cur != "" && cur != prev {
			s.broadcastAllNodesUpdated()
		}
	}()
}

func (s *AgentUpdateService) currentLatestVersionLocked(checkDev bool) string {
	s.mu.RLock()
	releases := s.releases
	s.mu.RUnlock()
	rel, err := selectLatestAgentRelease(releases, checkDev)
	if err != nil || rel == nil {
		return ""
	}
	return rel.Version
}

func (s *AgentUpdateService) RefreshIfStale(ctx context.Context) {
	s.mu.RLock()
	stale := s.fetchedAt.IsZero() || time.Since(s.fetchedAt) >= agentReleaseCacheTTL
	s.mu.RUnlock()
	if !stale {
		return
	}
	prev := s.currentLatestVersionLocked(s.CheckDevEnabled())
	if _, err := s.GetLatestRelease(ctx, s.CheckDevEnabled(), false); err == nil {
		cur := s.currentLatestVersionLocked(s.CheckDevEnabled())
		if cur != "" && cur != prev {
			s.broadcastAllNodesUpdated()
		}
	}
}

func (s *AgentUpdateService) GetLatestRelease(ctx context.Context, checkDev bool, forceRefresh bool) (*AgentReleaseInfo, error) {
	s.mu.RLock()
	cached := s.releases
	fetchedAt := s.fetchedAt
	releasesURL := s.releasesURL
	httpClient := s.httpClient
	s.mu.RUnlock()

	if !forceRefresh && len(cached) > 0 && time.Since(fetchedAt) < agentReleaseCacheTTL {
		return selectLatestAgentRelease(cached, checkDev)
	}

	releases, err := s.fetchReleases(ctx, httpClient, releasesURL)
	if err != nil {
		s.mu.Lock()
		s.lastCheckErr = err.Error()
		s.mu.Unlock()
		if !forceRefresh && len(cached) > 0 {
			return selectLatestAgentRelease(cached, checkDev)
		}
		return nil, err
	}

	s.mu.Lock()
	s.releases = releases
	s.fetchedAt = time.Now()
	s.lastCheckErr = ""
	s.mu.Unlock()

	return selectLatestAgentRelease(releases, checkDev)
}

func (s *AgentUpdateService) fetchReleases(ctx context.Context, httpClient *http.Client, releasesURL string) ([]githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mcui-master")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch mcui releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github releases HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxCoreReleasesBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxCoreReleasesBytes {
		return nil, fmt.Errorf("github releases response exceeds %d bytes", maxCoreReleasesBytes)
	}
	var releases []githubRelease
	if err := json.Unmarshal(raw, &releases); err != nil {
		return nil, err
	}
	return releases, nil
}

func selectLatestAgentRelease(releases []githubRelease, checkDev bool) (*AgentReleaseInfo, error) {
	var best *AgentReleaseInfo
	var bestVer parsedSemver

	for _, rel := range releases {
		if rel.Draft || rel.TagName == "" {
			continue
		}
		sv, ok := parseReleaseSemver(rel.TagName)
		if !ok {
			continue
		}
		if sv.preKind != "" || rel.Prerelease {
			if !checkDev || sv.preKind != "alpha" {
				continue
			}
		}

		assets := make(map[string]AgentReleaseAsset)
		for _, arch := range []string{"amd64", "arm64"} {
			expectedName := fmt.Sprintf("mcui-agent-linux-%s", arch)
			for _, a := range rel.Assets {
				if a.Name == expectedName && a.BrowserDownloadURL != "" {
					sum := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.Digest)), "sha256:")
					if len(sum) != 64 {
						sum = ""
					}
					assets[arch] = AgentReleaseAsset{
						Arch:   arch,
						URL:    a.BrowserDownloadURL,
						SHA256: sum,
					}
					break
				}
			}
		}
		if len(assets) == 0 {
			continue
		}

		if best == nil || compareSemver(sv, bestVer) > 0 {
			best = &AgentReleaseInfo{
				Version:    rel.TagName,
				Prerelease: rel.Prerelease || sv.preKind != "",
				Assets:     assets,
			}
			bestVer = sv
		}
	}

	if best == nil {
		if checkDev {
			return nil, errors.New("no stable or alpha agent releases found")
		}
		return nil, errors.New("no stable agent releases found")
	}
	return best, nil
}

type parsedSemver struct {
	major   int
	minor   int
	patch   int
	preKind string // "", "alpha", "beta", "rc"
	preNum  int
	hasPreN bool
}

func parseReleaseSemver(tag string) (parsedSemver, bool) {
	var out parsedSemver
	if len(tag) < 6 || tag[0] != 'v' {
		return out, false
	}
	corePart, prePart, hasPre := strings.Cut(tag[1:], "-")
	segs := strings.Split(corePart, ".")
	if len(segs) != 3 {
		return out, false
	}
	var nums [3]int
	for i, seg := range segs {
		if seg == "" {
			return out, false
		}
		n, err := strconv.Atoi(seg)
		if err != nil || n < 0 {
			return out, false
		}
		nums[i] = n
	}
	out.major, out.minor, out.patch = nums[0], nums[1], nums[2]
	if hasPre {
		kind, numStr, hasDot := strings.Cut(prePart, ".")
		switch kind {
		case "alpha", "beta", "rc":
			out.preKind = kind
		default:
			return out, false
		}
		if hasDot {
			if numStr == "" {
				return out, false
			}
			n, err := strconv.Atoi(numStr)
			if err != nil || n < 0 {
				return out, false
			}
			out.preNum = n
			out.hasPreN = true
		}
	}
	return out, true
}

func preKindRank(kind string) int {
	switch kind {
	case "":
		return 4
	case "rc":
		return 3
	case "beta":
		return 2
	case "alpha":
		return 1
	default:
		return 0
	}
}

func compareSemver(a, b parsedSemver) int {
	if a.major != b.major {
		if a.major > b.major {
			return 1
		}
		return -1
	}
	if a.minor != b.minor {
		if a.minor > b.minor {
			return 1
		}
		return -1
	}
	if a.patch != b.patch {
		if a.patch > b.patch {
			return 1
		}
		return -1
	}
	ra, rb := preKindRank(a.preKind), preKindRank(b.preKind)
	if ra != rb {
		if ra > rb {
			return 1
		}
		return -1
	}
	if a.preKind == "" {
		return 0
	}
	if a.hasPreN != b.hasPreN {
		if a.hasPreN {
			return 1
		}
		return -1
	}
	if a.preNum != b.preNum {
		if a.preNum > b.preNum {
			return 1
		}
		return -1
	}
	return 0
}

// IsAgentVersionOlder reports whether current is strictly older than target.
func IsAgentVersionOlder(current, target string) bool {
	targetSV, okTarget := parseReleaseSemver(strings.TrimSpace(target))
	if !okTarget {
		return false
	}
	cur := strings.TrimSpace(current)
	if cur == "" || cur == "dev" {
		return true
	}
	curSV, okCur := parseReleaseSemver(cur)
	if !okCur {
		return cur != strings.TrimSpace(target)
	}
	return compareSemver(targetSV, curSV) > 0
}

// updateStatusLocked also expires updates for offline nodes when the UI polls.
func (s *AgentUpdateService) updateStatusLocked(id uint) nodeUpdateStatus {
	st := s.nodeStates[id]
	if st.State == "updating" && !st.StartedAt.IsZero() && time.Since(st.StartedAt) > agentUpdateTimeout {
		st.State = "failed"
		st.Error = fmt.Sprintf("等待 Agent 上报 %s 超时，请检查服务日志；若已替换文件，请重启对应 Agent 服务", st.TargetVersion)
		s.nodeStates[id] = st
	}
	return st
}

func (s *AgentUpdateService) EnrichNode(node *model.Node) {
	if node == nil {
		return
	}
	checkDev := s.CheckDevEnabled()

	s.mu.Lock()
	releases := s.releases
	canSelf := s.canSelfUpdate[node.ID]
	st := s.updateStatusLocked(node.ID)
	s.mu.Unlock()

	node.AgentCanSelfUpdate = canSelf
	node.AgentUpdateState = st.State
	node.AgentUpdateError = st.Error

	rel, err := selectLatestAgentRelease(releases, checkDev)
	if err != nil || rel == nil {
		return
	}
	node.LatestAgentVersion = rel.Version

	if node.OS != "" && node.Arch != "" {
		if node.OS != "linux" {
			return
		}
		if _, ok := rel.Assets[node.Arch]; !ok {
			return
		}
	}
	if IsAgentVersionOlder(node.AgentVersion, rel.Version) {
		node.AgentUpdateAvailable = true
	}
}

func (s *AgentUpdateService) EnrichNodes(nodes []model.Node) {
	for i := range nodes {
		s.EnrichNode(&nodes[i])
	}
}

func (s *AgentUpdateService) TriggerNodeUpdate(ctx context.Context, nodeID uint) (*model.Node, error) {
	var node model.Node
	if err := s.db.Preload("Cores").First(&node, nodeID).Error; err != nil {
		return nil, err
	}
	if s.tunnels == nil || !s.tunnels.IsOnline(nodeID) {
		return nil, errors.New("agent node is offline")
	}
	if node.OS != "linux" || (node.Arch != "amd64" && node.Arch != "arm64") {
		return nil, fmt.Errorf("unsupported agent platform %s/%s", node.OS, node.Arch)
	}

	s.mu.Lock()
	if !s.canSelfUpdate[nodeID] {
		s.mu.Unlock()
		return nil, errors.New("当前 Agent 版本不支持远程一键更新，请先通过「操作命令」手动更新一次")
	}
	if s.updateStatusLocked(nodeID).State == "updating" {
		s.mu.Unlock()
		return nil, errors.New("agent update is already in progress")
	}
	s.mu.Unlock()

	checkDev := s.CheckDevEnabled()
	rel, err := s.GetLatestRelease(ctx, checkDev, true)
	if err != nil {
		return nil, err
	}
	asset, ok := rel.Assets[node.Arch]
	if !ok {
		return nil, fmt.Errorf("release %s does not include linux/%s binary", rel.Version, node.Arch)
	}
	if !IsAgentVersionOlder(node.AgentVersion, rel.Version) {
		return nil, fmt.Errorf("agent is already at %s (latest %s)", node.AgentVersion, rel.Version)
	}

	s.mu.Lock()
	// Release lookup above can race another request for the same node.
	if s.updateStatusLocked(nodeID).State == "updating" {
		s.mu.Unlock()
		return nil, errors.New("agent update is already in progress")
	}
	s.nodeStates[nodeID] = nodeUpdateStatus{
		State:         "updating",
		TargetVersion: rel.Version,
		StartedAt:     time.Now(),
	}
	s.mu.Unlock()
	s.broadcastNode(nodeID)

	cached, err := s.ensureBinaryCached(ctx, rel.Version, asset)
	if err != nil {
		s.setNodeFailed(nodeID, err.Error())
		return nil, err
	}

	reqBody := proto.AgentUpdateRequest{
		Version: rel.Version,
		Size:    cached.Size,
		SHA256:  cached.SHA256,
	}
	if err := s.tunnels.TriggerAgentUpdate(ctx, nodeID, reqBody); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "HTTP 404") {
			msg = "当前 Agent 版本不支持远程一键更新，请先通过「操作命令」手动更新一次"
		}
		s.setNodeFailed(nodeID, msg)
		return nil, errors.New(msg)
	}

	_ = s.db.Preload("Cores").First(&node, nodeID).Error
	if s.tunnels != nil {
		node.Online = s.tunnels.IsOnline(nodeID)
	}
	s.EnrichNode(&node)
	return &node, nil
}

func (s *AgentUpdateService) setNodeFailed(nodeID uint, msg string) {
	s.mu.Lock()
	st := s.nodeStates[nodeID]
	if st.State != "updating" {
		s.mu.Unlock()
		return
	}
	st.State, st.Error = "failed", msg
	s.nodeStates[nodeID] = st
	s.mu.Unlock()
	s.broadcastNode(nodeID)
}

func (s *AgentUpdateService) broadcastNode(nodeID uint) {
	if s.wsHub == nil {
		return
	}
	var node model.Node
	if err := s.db.Preload("Cores").First(&node, nodeID).Error; err != nil {
		return
	}
	if s.tunnels != nil {
		node.Online = s.tunnels.IsOnline(nodeID)
	}
	s.EnrichNode(&node)
	s.wsHub.Broadcast("node.updated", &node)
}

func (s *AgentUpdateService) ensureBinaryCached(ctx context.Context, version string, asset AgentReleaseAsset) (cachedBinaryFile, error) {
	key := version + "/" + asset.Arch
	s.mu.RLock()
	cached, ok := s.binaryCache[key]
	httpClient := s.httpClient
	releasesURL := s.releasesURL
	s.mu.RUnlock()
	if ok {
		if st, err := os.Stat(cached.Path); err == nil && st.Size() == cached.Size {
			return cached, nil
		}
	}

	expectedSHA := asset.SHA256
	if expectedSHA == "" {
		var err error
		expectedSHA, err = s.fetchSHA256FromSums(ctx, httpClient, releasesURL, version, fmt.Sprintf("mcui-agent-linux-%s", asset.Arch))
		if err != nil {
			return cachedBinaryFile{}, fmt.Errorf("resolve expected SHA-256: %w", err)
		}
	}

	cacheDir, err := s.prepareCacheDir()
	if err != nil {
		return cachedBinaryFile{}, fmt.Errorf("create cache dir: %w", err)
	}

	dlClient := &http.Client{
		Timeout:   5 * time.Minute,
		Transport: httpClient.Transport,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return cachedBinaryFile{}, err
	}
	req.Header.Set("User-Agent", "mcui-master")
	resp, err := dlClient.Do(req)
	if err != nil {
		return cachedBinaryFile{}, fmt.Errorf("download agent binary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return cachedBinaryFile{}, fmt.Errorf("download agent binary HTTP %d", resp.StatusCode)
	}

	targetPath := filepath.Join(cacheDir, fmt.Sprintf("mcui-agent-%s-linux-%s", version, asset.Arch))
	f, err := os.CreateTemp(cacheDir, fmt.Sprintf(".mcui-agent-%s-linux-%s-*.tmp", version, asset.Arch))
	if err != nil {
		return cachedBinaryFile{}, err
	}
	tmpPath := f.Name()

	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, maxAgentBinaryDownloadSize+1))
	var syncErr error
	if copyErr == nil {
		syncErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return cachedBinaryFile{}, copyErr
	}
	if syncErr != nil {
		_ = os.Remove(tmpPath)
		return cachedBinaryFile{}, syncErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return cachedBinaryFile{}, closeErr
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		_ = os.Remove(tmpPath)
		return cachedBinaryFile{}, err
	}
	if n > maxAgentBinaryDownloadSize {
		_ = os.Remove(tmpPath)
		return cachedBinaryFile{}, fmt.Errorf("agent binary exceeds %d bytes", maxAgentBinaryDownloadSize)
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualSHA, expectedSHA) {
		_ = os.Remove(tmpPath)
		return cachedBinaryFile{}, fmt.Errorf("agent binary sha256 mismatch: got %s want %s", actualSHA, expectedSHA)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return cachedBinaryFile{}, err
	}

	res := cachedBinaryFile{
		Path:   targetPath,
		Size:   n,
		SHA256: actualSHA,
	}
	s.mu.Lock()
	s.binaryCache[key] = res
	s.mu.Unlock()
	return res, nil
}

func (s *AgentUpdateService) prepareCacheDir() (string, error) {
	err := ensureWritableDir(s.cacheDir)
	if err == nil {
		return s.cacheDir, nil
	}
	fallbackDir := filepath.Join(os.TempDir(), "mcui-agent-cache")
	if s.cacheDir != fallbackDir {
		if ferr := ensureWritableDir(fallbackDir); ferr == nil {
			slog.Warn("agent update cache dir not writable, falling back to temp dir", "cacheDir", s.cacheDir, "fallbackDir", fallbackDir, "err", err)
			return fallbackDir, nil
		}
	}
	return "", err
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".mcui-write-probe-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

func (s *AgentUpdateService) fetchSHA256FromSums(ctx context.Context, httpClient *http.Client, releasesURL, version, assetName string) (string, error) {
	s.mu.RLock()
	releases := s.releases
	s.mu.RUnlock()

	var sumsURL string
	for _, rel := range releases {
		if rel.TagName == version {
			for _, a := range rel.Assets {
				if a.Name == "SHA256SUMS" && a.BrowserDownloadURL != "" {
					sumsURL = a.BrowserDownloadURL
					break
				}
			}
			break
		}
	}
	if sumsURL == "" {
		return "", errors.New("SHA256SUMS asset not found in release")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sumsURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "mcui-master")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("SHA256SUMS HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == assetName {
			return normalizeSHA256(fields[0])
		}
	}
	return "", fmt.Errorf("entry for %s not found in SHA256SUMS", assetName)
}

func (s *AgentUpdateService) OpenCachedBinary(version, arch string) (*os.File, int64, error) {
	key := version + "/" + arch
	s.mu.RLock()
	cached, ok := s.binaryCache[key]
	s.mu.RUnlock()
	if !ok {
		return nil, 0, os.ErrNotExist
	}
	f, err := os.Open(cached.Path)
	if err != nil {
		return nil, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, st.Size(), nil
}
