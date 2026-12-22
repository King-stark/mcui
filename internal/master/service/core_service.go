package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
	"github.com/hurried9326/mcui/pkg/tsubasa"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const mitaReleasesAPI = "https://api.github.com/repos/enfein/mieru/releases"

const tsubasaRepository = "AFK-in-RL/tsubasa"
const tsubasaMinVersion = "v1.0.0-rc.3" // first release with port ranges and max-rate

const xrayReleasesAPI = "https://api.github.com/repos/XTLS/Xray-core/releases"

const singboxDefaultRepository = "hurried9326/singbox_v2ray_api"
const singboxOfficialRepository = "SagerNet/sing-box"
const singboxReleasesAPI = "https://api.github.com/repos/hurried9326/singbox_v2ray_api/releases"

const singboxMinVersion = "v1.12.0"

const maxCoreReleasesBytes = 32 << 20

var githubRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,39}/[A-Za-z0-9_.-]{1,100}$`)
var singboxArchivePattern = regexp.MustCompile(`^[A-Za-z0-9_.+-]+\.tar\.gz$`)

type CoreService struct {
	db                *gorm.DB
	tunnels           *tunnel.Manager
	httpClient        *http.Client
	releasesURL       string
	mu                sync.Mutex
	cachedVersions    []string
	cachedAt          time.Time
	mitaURL           string
	mitaVersions      []string
	mitaCachedAt      time.Time
	tsubasaVersions   []string
	tsubasaCachedAt   time.Time
	singboxURL        string
	singboxTagURLFmt  string
	singboxVersions   []string
	singboxCachedAt   time.Time
	singboxAssets     map[string]map[string]githubReleaseAsset
	archiveURLForTest string
	sha256ForTest     string
	officialSingbox   *CoreService
}

func NewCoreService(gdb *gorm.DB, tunnels *tunnel.Manager) *CoreService {
	return &CoreService{
		db:               gdb,
		tunnels:          tunnels,
		httpClient:       &http.Client{Timeout: 20 * time.Second},
		releasesURL:      xrayReleasesAPI,
		mitaURL:          mitaReleasesAPI,
		singboxURL:       singboxReleasesAPI,
		singboxTagURLFmt: "https://api.github.com/repos/hurried9326/singbox_v2ray_api/releases/tags/%s",
		singboxAssets:    make(map[string]map[string]githubReleaseAsset),
		officialSingbox:  &CoreService{httpClient: &http.Client{Timeout: 20 * time.Second}, singboxURL: "https://api.github.com/repos/SagerNet/sing-box/releases", singboxTagURLFmt: "https://api.github.com/repos/SagerNet/sing-box/releases/tags/%s", singboxAssets: make(map[string]map[string]githubReleaseAsset)},
	}
}

func (s *CoreService) ListOfficialSingboxVersions(ctx context.Context, forceRefresh bool) ([]string, error) {
	return s.officialSingbox.ListAvailableVersions(ctx, proto.CoreSingbox, forceRefresh)
}

func (s *CoreService) SetReleasesURLForTest(url string) {
	s.releasesURL = url
}

func (s *CoreService) SetMitaReleasesURLForTest(url string) { s.mitaURL = url }

func (s *CoreService) SetSingboxReleasesURLForTest(url string) { s.singboxURL = url }

func (s *CoreService) SetSingboxTagURLFmtForTest(fmtStr string) { s.singboxTagURLFmt = fmtStr }

func (s *CoreService) SetArchiveURLForTest(url string) { s.archiveURLForTest = url }

func (s *CoreService) SetSHA256ForTest(sum string) { s.sha256ForTest = sum }

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubRelease struct {
	TagName    string               `json:"tag_name"`
	Prerelease bool                 `json:"prerelease"`
	Draft      bool                 `json:"draft"`
	Assets     []githubReleaseAsset `json:"assets"`
}

func (s *CoreService) ListAvailableVersions(ctx context.Context, coreType proto.CoreType, forceRefresh bool) ([]string, error) {
	s.mu.Lock()
	cachedVersions, cachedAt, releasesURL := s.cachedVersions, s.cachedAt, s.releasesURL
	switch coreType {
	case proto.CoreXray:
	case proto.CoreTsubasa:
		cachedVersions, cachedAt, releasesURL = s.tsubasaVersions, s.tsubasaCachedAt, "https://api.github.com/repos/"+tsubasaRepository+"/releases"
	case proto.CoreMita:
		cachedVersions, cachedAt, releasesURL = s.mitaVersions, s.mitaCachedAt, s.mitaURL
	case proto.CoreSingbox:
		cachedVersions, cachedAt, releasesURL = s.singboxVersions, s.singboxCachedAt, s.singboxURL
	default:
		s.mu.Unlock()
		return nil, fmt.Errorf("unsupported core type %q", coreType)
	}
	if !forceRefresh && len(cachedVersions) > 0 && time.Since(cachedAt) < 15*time.Minute {
		out := make([]string, len(cachedVersions))
		copy(out, cachedVersions)
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()

	versions, err := s.fetchAvailableVersions(ctx, coreType, releasesURL)
	if err != nil && !forceRefresh && len(cachedVersions) > 0 {
		log.Printf("core %s releases: serving cached versions after refresh failed: %v", coreType, err)
		return append([]string(nil), cachedVersions...), nil
	}
	return versions, err
}

func (s *CoreService) fetchAvailableVersions(ctx context.Context, coreType proto.CoreType, releasesURL string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mcui-master")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch core releases: %w", err)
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

	versions := make([]string, 0, len(releases))
	singboxAssets := make(map[string]map[string]githubReleaseAsset)
	for _, rel := range releases {
		if rel.Draft || rel.TagName == "" || (rel.Prerelease && coreType != proto.CoreTsubasa) {
			continue
		}
		if coreType == proto.CoreTsubasa && !supportedTsubasaVersion(rel.TagName) {
			continue
		}
		if coreType == proto.CoreSingbox && !coreVersionAtLeast(rel.TagName, singboxMinVersion) {
			continue
		}
		versions = append(versions, rel.TagName)
		if coreType == proto.CoreSingbox && len(rel.Assets) > 0 {
			byName := make(map[string]githubReleaseAsset, len(rel.Assets))
			for _, a := range rel.Assets {
				if a.Name != "" {
					byName[a.Name] = a
				}
			}
			singboxAssets[rel.TagName] = byName
		}
	}
	if len(versions) == 0 {
		if coreType == proto.CoreTsubasa {
			return nil, fmt.Errorf("no Tsubasa releases >= %s found", tsubasaMinVersion)
		}
		return nil, errors.New("no stable core releases found")
	}

	s.mu.Lock()
	switch coreType {
	case proto.CoreTsubasa:
		s.tsubasaVersions = append([]string(nil), versions...)
		s.tsubasaCachedAt = time.Now()
	case proto.CoreMita:
		s.mitaVersions = versions
		s.mitaCachedAt = time.Now()
	case proto.CoreSingbox:
		s.singboxVersions = versions
		s.singboxCachedAt = time.Now()
		if s.singboxAssets == nil {
			s.singboxAssets = make(map[string]map[string]githubReleaseAsset)
		}
		for ver, byName := range singboxAssets {
			s.singboxAssets[ver] = byName
		}
	default:
		s.cachedVersions = versions
		s.cachedAt = time.Now()
	}
	s.mu.Unlock()

	return versions, nil
}

// XrayAssetName maps Go's GOOS/GOARCH reported by the Agent to Xray's release zip filename.
func XrayAssetName(goos, goarch string) (string, error) {
	var osPart string
	switch goos {
	case "linux":
		osPart = "linux"
	case "darwin":
		osPart = "macos"
	case "windows":
		osPart = "windows"
	default:
		return "", fmt.Errorf("unsupported node OS %q", goos)
	}

	var archPart string
	switch goarch {
	case "amd64":
		archPart = "64"
	case "arm64":
		archPart = "arm64-v8a"
	case "386":
		archPart = "32"
	case "s390x":
		archPart = "s390x"
	default:
		return "", fmt.Errorf("unsupported node arch %q", goarch)
	}

	return fmt.Sprintf("Xray-%s-%s.zip", osPart, archPart), nil
}

func (s *CoreService) fetchXrayDGST(ctx context.Context, dgstURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dgstURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToUpper(line), "SHA2-256=") {
			return normalizeSHA256(strings.TrimSpace(line[len("SHA2-256="):]))
		}
	}
	return "", errors.New("SHA2-256 entry not found")
}

func normalizeSHA256(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) != 64 {
		return "", errors.New("must be 64 hexadecimal characters")
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", errors.New("must be 64 hexadecimal characters")
	}
	return strings.ToLower(value), nil
}

func validateCoreVersion(version string) error {
	if len(version) < 2 || len(version) > 64 || version[0] != 'v' {
		return errors.New("invalid core version format")
	}
	if strings.Contains(version, "..") {
		return errors.New("invalid core version format")
	}
	corePart, prePart, hasPre := strings.Cut(version[1:], "-")
	segments := strings.Split(corePart, ".")
	if len(segments) < 2 || len(segments) > 3 {
		return errors.New("invalid core version format")
	}
	for _, seg := range segments {
		if seg == "" {
			return errors.New("invalid core version format")
		}
		for i := 0; i < len(seg); i++ {
			if seg[i] < '0' || seg[i] > '9' {
				return errors.New("invalid core version format")
			}
		}
	}
	if hasPre {
		if prePart == "" || prePart[0] == '.' || prePart[len(prePart)-1] == '.' {
			return errors.New("invalid core version format")
		}
		for i := 0; i < len(prePart); i++ {
			c := prePart[i]
			ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-'
			if !ok {
				return errors.New("invalid core version format")
			}
		}
	}
	return nil
}

func MitaAssetName(goos, goarch, version string) (string, error) {
	if goos != "linux" || (goarch != "amd64" && goarch != "arm64") {
		return "", fmt.Errorf("unsupported mita platform %s/%s", goos, goarch)
	}
	return fmt.Sprintf("mita_%s_linux_%s.tar.gz", strings.TrimPrefix(version, "v"), goarch), nil
}

func supportedTsubasaVersion(version string) bool {
	if validateCoreVersion(version) != nil {
		return false
	}
	if tsubasa.IsGenerationTag(version) {
		return true
	}
	v, ok := parseReleaseSemver(version)
	minVersion, _ := parseReleaseSemver(tsubasaMinVersion)
	return ok && (v.preKind == "" || v.preKind == "rc") && compareSemver(v, minVersion) >= 0
}

func (s *CoreService) tsubasaArchive(ctx context.Context, goos, goarch, version string) (string, string, error) {
	if goos != "linux" || (goarch != "amd64" && goarch != "arm64") {
		return "", "", fmt.Errorf("unsupported tsubasa platform %s/%s", goos, goarch)
	}
	name := fmt.Sprintf("tsubasa-%s-linux-%s.tar.gz", strings.TrimPrefix(version, "v"), goarch)
	asset, err := s.resolveReleaseAsset(ctx, tsubasaRepository, version, name)
	if err != nil {
		return "", "", fmt.Errorf("fetch tsubasa release: %w", err)
	}
	digest, err := normalizeSHA256(strings.TrimPrefix(asset.Digest, "sha256:"))
	if err != nil {
		return "", "", fmt.Errorf("tsubasa checksum: %w", err)
	}
	return fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", tsubasaRepository, version, name), digest, nil
}

func SingboxAssetName(goos, goarch, version string) (string, error) {
	if (goos != "linux" && goos != "darwin") || (goarch != "amd64" && goarch != "arm64") {
		return "", fmt.Errorf("unsupported sing-box platform %s/%s", goos, goarch)
	}
	return fmt.Sprintf("sing-box-%s-%s-%s.tar.gz", strings.TrimPrefix(version, "v"), goos, goarch), nil
}

func coreVersionAtLeast(current, minimum string) bool {
	parse := func(v string) ([3]int, bool) {
		var out [3]int
		v = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
		corePart, _, _ := strings.Cut(v, "-")
		corePart, _, _ = strings.Cut(corePart, "+")
		segs := strings.Split(corePart, ".")
		if len(segs) != 3 {
			return out, false
		}
		for i, seg := range segs {
			n, err := strconv.Atoi(seg)
			if err != nil || n < 0 {
				return out, false
			}
			out[i] = n
		}
		return out, true
	}
	got, ok := parse(current)
	if !ok {
		return false
	}
	want, ok := parse(minimum)
	if !ok {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return got[i] > want[i]
		}
	}
	return true
}

func (s *CoreService) resolveSingboxAsset(ctx context.Context, version, assetName string) (githubReleaseAsset, error) {
	s.mu.Lock()
	if byName, ok := s.singboxAssets[version]; ok {
		if asset, ok := byName[assetName]; ok && asset.Digest != "" {
			s.mu.Unlock()
			return asset, nil
		}
	}
	tagURLFmt := s.singboxTagURLFmt
	s.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(tagURLFmt, version), nil)
	if err != nil {
		return githubReleaseAsset{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mcui-master")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return githubReleaseAsset{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return githubReleaseAsset{}, fmt.Errorf("github release %s HTTP %d", version, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return githubReleaseAsset{}, err
	}
	var rel githubRelease
	if err := json.Unmarshal(raw, &rel); err != nil {
		return githubReleaseAsset{}, err
	}
	byName := make(map[string]githubReleaseAsset, len(rel.Assets))
	for _, a := range rel.Assets {
		if a.Name != "" {
			byName[a.Name] = a
		}
	}
	s.mu.Lock()
	if s.singboxAssets == nil {
		s.singboxAssets = make(map[string]map[string]githubReleaseAsset)
	}
	s.singboxAssets[version] = byName
	s.mu.Unlock()

	asset, ok := byName[assetName]
	if !ok {
		return githubReleaseAsset{}, fmt.Errorf("sing-box release %s missing asset %s", version, assetName)
	}
	return asset, nil
}

func (s *CoreService) fetchMitaSHA256(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", errors.New("invalid SHA-256 checksum")
	}
	if _, err := hex.DecodeString(fields[0]); err != nil {
		return "", errors.New("invalid SHA-256 checksum")
	}
	return fields[0], nil
}

type InstallNodeCoreInput struct {
	CoreType         proto.CoreType `json:"coreType"`
	Version          string         `json:"version"`
	ArchiveURL       string         `json:"archiveUrl,omitempty"`
	SHA256           string         `json:"sha256,omitempty"`
	CustomRepository string         `json:"customRepository,omitempty"`
	CustomAsset      string         `json:"customAsset,omitempty"`
	CustomSHA256     string         `json:"customSha256,omitempty"`
}

func (s *CoreService) InstallOnNode(ctx context.Context, nodeID uint, in InstallNodeCoreInput) (proto.CoreStatus, error) {
	if in.CoreType == "" {
		in.CoreType = proto.CoreXray
	}
	if in.CoreType != proto.CoreXray && in.CoreType != proto.CoreMita && in.CoreType != proto.CoreSingbox && in.CoreType != proto.CoreTsubasa {
		return proto.CoreStatus{}, fmt.Errorf("unsupported core type %q", in.CoreType)
	}
	if in.CoreType != proto.CoreSingbox && (in.CustomRepository != "" || in.CustomAsset != "" || in.CustomSHA256 != "") {
		return proto.CoreStatus{}, errors.New("custom release settings are only supported for sing-box")
	}
	if in.CoreType == proto.CoreSingbox && strings.TrimSpace(in.CustomRepository) != "" {
		repository := strings.TrimSpace(in.CustomRepository)
		if !githubRepositoryPattern.MatchString(repository) || strings.Contains(repository, "..") {
			return proto.CoreStatus{}, errors.New("custom repository must be a GitHub owner/repository")
		}
		isBuiltInRepo := strings.EqualFold(repository, singboxDefaultRepository) || strings.EqualFold(repository, singboxOfficialRepository)
		if !isAllowedCustomSingboxRepository(repository) {
			return proto.CoreStatus{}, fmt.Errorf("custom repository %q is not in MCUI_ALLOWED_CUSTOM_REPOS allowlist", repository)
		}
		if !isBuiltInRepo && strings.TrimSpace(in.CustomSHA256) == "" {
			return proto.CoreStatus{}, errors.New("customSha256 is required when installing from a third-party repository")
		}
	}
	if in.ArchiveURL != "" || in.SHA256 != "" {
		return proto.CoreStatus{}, errors.New("archive URL overrides are not supported")
	}

	version := strings.TrimSpace(in.Version)
	if version != "" && version != "latest" {
		if !strings.HasPrefix(version, "v") {
			version = "v" + version
		}
		if err := validateCoreVersion(version); err != nil {
			return proto.CoreStatus{}, err
		}
		if in.CoreType == proto.CoreSingbox && !coreVersionAtLeast(version, singboxMinVersion) {
			return proto.CoreStatus{}, fmt.Errorf("sing-box version %s must be >= %s", version, singboxMinVersion)
		}
		if in.CoreType == proto.CoreTsubasa && !supportedTsubasaVersion(version) {
			return proto.CoreStatus{}, fmt.Errorf("Tsubasa requires a release or RC >= %s", tsubasaMinVersion)
		}
	}

	var node model.Node
	if err := s.db.First(&node, nodeID).Error; err != nil {
		return proto.CoreStatus{}, err
	}
	if s.tunnels == nil || !s.tunnels.IsOnline(nodeID) {
		return proto.CoreStatus{}, tunnel.ErrNodeOffline
	}

	if version == "" || version == "latest" {
		var vers []string
		var err error
		if in.CoreType == proto.CoreSingbox && strings.EqualFold(strings.TrimSpace(in.CustomRepository), singboxOfficialRepository) {
			vers, err = s.ListOfficialSingboxVersions(ctx, false)
		} else {
			vers, err = s.ListAvailableVersions(ctx, in.CoreType, false)
		}
		if err != nil {
			return proto.CoreStatus{}, err
		}
		version = vers[0]
		if !strings.HasPrefix(version, "v") {
			version = "v" + version
		}
		if err := validateCoreVersion(version); err != nil {
			return proto.CoreStatus{}, err
		}
	}

	if in.CoreType == proto.CoreTsubasa {
		// A downgrade must not strand an existing inbound, even if it has no active peers.
		var ib model.Inbound
		if err := s.db.Select("settings").Where("node_id = ? AND core_type = ?", nodeID, in.CoreType).Find(&ib).Error; err != nil {
			return proto.CoreStatus{}, err
		}
		cfg, err := tsubasa.Parse([]byte(ib.Settings))
		if err != nil {
			return proto.CoreStatus{}, err
		}
		if err := cfg.ValidateVersion(version); err != nil {
			return proto.CoreStatus{}, err
		}
	}

	archiveURL := strings.TrimSpace(in.ArchiveURL)
	sha256Hex := strings.TrimSpace(in.SHA256)
	if archiveURL == "" && s.archiveURLForTest != "" {
		archiveURL = s.archiveURLForTest
		if sha256Hex == "" {
			sha256Hex = strings.TrimSpace(s.sha256ForTest)
		}
	}
	if archiveURL == "" {
		// Official GitHub release downloads always fetch and enforce upstream checksums.
		sha256Hex = ""
		switch in.CoreType {
		case proto.CoreTsubasa:
			var err error
			archiveURL, sha256Hex, err = s.tsubasaArchive(ctx, node.OS, node.Arch, version)
			if err != nil {
				return proto.CoreStatus{}, err
			}
		case proto.CoreMita:
			asset, err := MitaAssetName(node.OS, node.Arch, version)
			if err != nil {
				return proto.CoreStatus{}, err
			}
			archiveURL = fmt.Sprintf("https://github.com/enfein/mieru/releases/download/%s/%s", version, asset)
			sha256Hex, err = s.fetchMitaSHA256(ctx, archiveURL+".sha256.txt")
			if err != nil {
				return proto.CoreStatus{}, fmt.Errorf("fetch mita checksum: %w", err)
			}
		case proto.CoreSingbox:
			assetName, err := SingboxAssetName(node.OS, node.Arch, version)
			if err != nil {
				return proto.CoreStatus{}, err
			}
			repository := strings.TrimSpace(in.CustomRepository)
			if repository == "" {
				repository = singboxDefaultRepository
			}
			if !githubRepositoryPattern.MatchString(repository) || strings.Contains(repository, "..") {
				return proto.CoreStatus{}, errors.New("custom repository must be a GitHub owner/repository")
			}
			if in.CustomAsset != "" {
				assetName = strings.TrimSpace(in.CustomAsset)
			}
			if !singboxArchivePattern.MatchString(assetName) || strings.Contains(assetName, "..") {
				return proto.CoreStatus{}, errors.New("sing-box asset must be a .tar.gz filename")
			}
			var asset githubReleaseAsset
			if strings.EqualFold(repository, singboxDefaultRepository) {
				asset, err = s.resolveSingboxAsset(ctx, version, assetName)
			} else {
				asset, err = s.resolveReleaseAsset(ctx, repository, version, assetName)
			}
			if err != nil {
				return proto.CoreStatus{}, fmt.Errorf("fetch sing-box release asset: %w", err)
			}
			archiveURL = strings.TrimSpace(asset.BrowserDownloadURL)
			if archiveURL == "" {
				archiveURL = fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repository, version, assetName)
			}
			digest := strings.TrimSpace(in.CustomSHA256)
			if digest == "" {
				digest = strings.TrimSpace(asset.Digest)
			}
			if strings.HasPrefix(strings.ToLower(digest), "sha256:") {
				digest = digest[len("sha256:"):]
			}
			sha256Hex = digest
		default:
			asset, err := XrayAssetName(node.OS, node.Arch)
			if err != nil {
				return proto.CoreStatus{}, err
			}
			archiveURL = fmt.Sprintf("https://github.com/XTLS/Xray-core/releases/download/%s/%s", version, asset)
			sha256Hex, err = s.fetchXrayDGST(ctx, archiveURL+".dgst")
			if err != nil {
				return proto.CoreStatus{}, fmt.Errorf("fetch xray checksum: %w", err)
			}
		}
	}
	normalizedSHA256, checksumErr := normalizeSHA256(sha256Hex)
	if checksumErr != nil {
		return proto.CoreStatus{}, fmt.Errorf("%s checksum: %w", in.CoreType, checksumErr)
	}
	sha256Hex = normalizedSHA256
	if in.CoreType == proto.CoreSingbox {
		archivePath, err := s.downloadVerifiedArchive(ctx, archiveURL, sha256Hex)
		if err != nil {
			return proto.CoreStatus{}, err
		}
		defer os.Remove(archivePath)
		st, err := s.tunnels.InstallCoreArchive(ctx, nodeID, version, sha256Hex, archivePath)
		if err != nil {
			return proto.CoreStatus{}, err
		}
		s.recordInstallState(nodeID, in.CoreType, version)
		return st, nil
	}

	st, err := s.tunnels.InstallCore(ctx, nodeID, proto.InstallCoreRequest{
		CoreType:   in.CoreType,
		Version:    version,
		ArchiveURL: archiveURL,
		SHA256:     sha256Hex,
	})
	if err != nil {
		return proto.CoreStatus{}, err
	}

	nc := model.NodeCore{
		NodeID:         nodeID,
		CoreType:       in.CoreType,
		DesiredVersion: version,
		State:          proto.CoreInstalling,
	}
	_ = s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "node_id"}, {Name: "core_type"}},
		DoUpdates: clause.AssignmentColumns([]string{"desired_version", "state", "updated_at"}),
	}).Create(&nc).Error

	// Mark node dirty so once installation finishes, any already-configured inbounds get reconciled onto it.
	_ = s.db.Model(&model.Node{}).Where("id = ?", nodeID).Update("config_dirty", true).Error

	return st, nil
}

func (s *CoreService) resolveReleaseAsset(ctx context.Context, repository, version, assetName string) (githubReleaseAsset, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://api.github.com/repos/%s/releases/tags/%s", repository, url.PathEscape(version)), nil)
	if err != nil {
		return githubReleaseAsset{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mcui-master")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return githubReleaseAsset{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return githubReleaseAsset{}, fmt.Errorf("GitHub release %s HTTP %d", version, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return githubReleaseAsset{}, err
	}
	var release githubRelease
	if err := json.Unmarshal(raw, &release); err != nil {
		return githubReleaseAsset{}, err
	}
	for _, asset := range release.Assets {
		if asset.Name == assetName {
			return asset, nil
		}
	}
	return githubReleaseAsset{}, fmt.Errorf("GitHub release %s missing asset %s", version, assetName)
}

func isAllowedCustomSingboxRepository(repository string) bool {
	if strings.EqualFold(repository, singboxDefaultRepository) || strings.EqualFold(repository, singboxOfficialRepository) {
		return true
	}
	raw := strings.TrimSpace(os.Getenv("MCUI_ALLOWED_CUSTOM_REPOS"))
	if raw == "" {
		return false
	}
	for _, entry := range strings.Split(raw, ",") {
		if strings.EqualFold(strings.TrimSpace(entry), repository) {
			return true
		}
	}
	return false
}

func (s *CoreService) downloadVerifiedArchive(ctx context.Context, archiveURL, expectedSHA256 string) (string, error) {
	if !isAllowedSingboxArchiveURL(archiveURL, s.archiveURLForTest) {
		return "", errors.New("sing-box release asset URL must use https://github.com")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	if err != nil {
		return "", err
	}
	client := netutil.NewSafeHTTPClient(5*time.Minute, netutil.StrictPolicy(), true)
	if strings.TrimSpace(s.archiveURLForTest) != "" && archiveURL == strings.TrimSpace(s.archiveURLForTest) {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download sing-box release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download sing-box release HTTP %d", resp.StatusCode)
	}
	const maxArchiveSize = 256 << 20
	if resp.ContentLength > maxArchiveSize {
		return "", errors.New("sing-box archive too large")
	}
	file, err := os.CreateTemp("", "mcui-sing-box-*.tar.gz")
	if err != nil {
		return "", err
	}
	path := file.Name()
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hasher), io.LimitReader(resp.Body, maxArchiveSize+1))
	if copyErr == nil && written > maxArchiveSize {
		copyErr = errors.New("sing-box archive too large")
	}
	if copyErr == nil && hex.EncodeToString(hasher.Sum(nil)) != expectedSHA256 {
		copyErr = errors.New("sing-box archive SHA-256 mismatch")
	}
	if copyErr == nil {
		copyErr = file.Sync()
	}
	closeErr := file.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(path)
		return "", copyErr
	}
	return path, nil
}

func isAllowedSingboxArchiveURL(archiveURL, testOverride string) bool {
	archiveURL = strings.TrimSpace(archiveURL)
	testOverride = strings.TrimSpace(testOverride)
	if testOverride != "" && archiveURL == testOverride {
		return true
	}
	parsed, err := url.Parse(archiveURL)
	return err == nil && parsed.Scheme == "https" && parsed.Host == "github.com" && parsed.User == nil
}

func (s *CoreService) recordInstallState(nodeID uint, coreType proto.CoreType, version string) {
	nc := model.NodeCore{NodeID: nodeID, CoreType: coreType, DesiredVersion: version, State: proto.CoreInstalling}
	_ = s.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "node_id"}, {Name: "core_type"}},
		DoUpdates: clause.Assignments(map[string]any{
			"desired_version": version,
			"state":           proto.CoreInstalling,
			"error_msg":       "",
			"progress_pct":    0,
		}),
	}).Create(&nc).Error
	_ = s.db.Model(&model.Node{}).Where("id = ?", nodeID).Update("config_dirty", true).Error
}

func (s *CoreService) UninstallOnNode(ctx context.Context, nodeID uint, coreType proto.CoreType) (proto.CoreStatus, error) {
	var inboundCount int64
	if err := s.db.Model(&model.Inbound{}).Where("node_id = ? AND core_type = ?", nodeID, coreType).Count(&inboundCount).Error; err != nil {
		return proto.CoreStatus{}, err
	}
	if inboundCount > 0 {
		return proto.CoreStatus{}, fmt.Errorf("cannot uninstall %s while %d inbound(s) still exist on this node", coreType, inboundCount)
	}
	return s.tunnels.UninstallCore(ctx, nodeID, coreType)
}

func (s *CoreService) ControlOnNode(ctx context.Context, nodeID uint, coreType proto.CoreType, action string) (proto.CoreStatus, error) {
	return s.tunnels.CoreAction(ctx, nodeID, coreType, action)
}

func (s *CoreService) GetLogs(ctx context.Context, nodeID uint, coreType proto.CoreType, lines int) ([]string, error) {
	if lines <= 0 {
		lines = 200
	}
	return s.tunnels.CoreLogs(ctx, nodeID, coreType, lines)
}
