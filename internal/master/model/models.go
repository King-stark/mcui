package model

import "github.com/hurried9326/mcui/pkg/proto"

type User struct {
	ID                 uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Username           string `json:"username" gorm:"uniqueIndex;size:64;not null"`
	PasswordHash       string `json:"-" gorm:"not null"`
	SessionEpoch       int64  `json:"-" gorm:"default:1"`
	TOTPSecret         string `json:"-" gorm:"size:128"`
	TOTPEnabled        bool   `json:"totpEnabled" gorm:"default:false"`
	TOTPLastStep       int64  `json:"-" gorm:"default:0"`
	TOTPRecoveryHashes string `json:"-" gorm:"type:text"`
	CreatedAt          int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt          int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

type Node struct {
	ID              uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Name            string `json:"name" gorm:"uniqueIndex;size:128;not null"`
	PublicHost      string `json:"publicHost" gorm:"size:255"`
	AgentService    string `json:"agentService,omitempty" gorm:"size:64;default:''"`
	Remark          string `json:"remark" gorm:"size:255"`
	Enabled         bool   `json:"enabled" gorm:"default:true"`
	EnrollTokenHash string `json:"-" gorm:"index;size:64"`
	EnrollExpiresAt int64  `json:"enrollExpiresAt"`
	NodeTokenHash   string `json:"-" gorm:"index:idx_nodes_node_token_hash_lookup;size:64"`
	ConfigDirty     bool   `json:"configDirty" gorm:"default:false"`

	// Excluded from monitor APIs, tunnel messages and WebSocket node snapshots.
	AssetJSON     string `json:"-" gorm:"type:text"`
	UsageMonth    string `json:"-" gorm:"size:7"`
	UsageBaseline bool   `json:"-"`
	MonthUp       int64  `json:"-"`
	MonthDown     int64  `json:"-"`
	RenewalNotice string `json:"-"`
	QuotaNotice   string `json:"-"`

	Online               bool    `json:"online" gorm:"-"`
	LastSeenAt           int64   `json:"lastSeenAt"`
	AgentVersion         string  `json:"agentVersion" gorm:"size:32"`
	LatestAgentVersion   string  `json:"latestAgentVersion,omitempty" gorm:"-"`
	AgentUpdateAvailable bool    `json:"agentUpdateAvailable" gorm:"-"`
	AgentCanSelfUpdate   bool    `json:"agentCanSelfUpdate" gorm:"-"`
	AgentUpdateID        string  `json:"agentUpdateId,omitempty" gorm:"-"`
	AgentUpdateQueued    bool    `json:"agentUpdateQueued,omitempty" gorm:"-"`
	AgentUpdateState     string  `json:"agentUpdateState,omitempty" gorm:"-"`
	AgentUpdateError     string  `json:"agentUpdateError,omitempty" gorm:"-"`
	Hostname             string  `json:"hostname" gorm:"size:128"`
	OS                   string  `json:"os" gorm:"size:32"`
	Arch                 string  `json:"arch" gorm:"size:32"`
	PublicIPv4           string  `json:"publicIpv4" gorm:"size:64"`
	PublicIPv6           string  `json:"publicIpv6" gorm:"size:128"`
	CPUPercent           float64 `json:"cpuPercent"`
	CPUCores             int     `json:"cpuCores"`
	MemUsed              uint64  `json:"memUsed"`
	MemTotal             uint64  `json:"memTotal"`
	DiskUsed             uint64  `json:"diskUsed"`
	DiskTotal            uint64  `json:"diskTotal"`
	NetUpRate            uint64  `json:"netUpRate"`
	NetDownRate          uint64  `json:"netDownRate"`
	NetUpTotal           uint64  `json:"netUpTotal"`
	NetDownTotal         uint64  `json:"netDownTotal"`
	Uptime               uint64  `json:"uptime"`

	Cores     []NodeCore `json:"cores" gorm:"foreignKey:NodeID;constraint:OnDelete:CASCADE"`
	CreatedAt int64      `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt int64      `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

type NodeCore struct {
	ID               uint            `json:"id" gorm:"primaryKey;autoIncrement"`
	NodeID           uint            `json:"nodeId" gorm:"uniqueIndex:idx_node_core,priority:1;not null"`
	CoreType         proto.CoreType  `json:"coreType" gorm:"uniqueIndex:idx_node_core,priority:2;size:32;not null"`
	Installed        bool            `json:"installed" gorm:"default:false"`
	InstalledVersion string          `json:"installedVersion" gorm:"size:64"`
	DesiredVersion   string          `json:"desiredVersion" gorm:"size:64"`
	State            proto.CoreState `json:"state" gorm:"size:32;default:'uninstalled'"`
	ErrorMsg         string          `json:"errorMsg"`
	ProgressPct      int             `json:"progressPct"`
	ConfigHash       string          `json:"configHash" gorm:"size:64"`
	V2RayAPI         bool            `json:"v2rayApi" gorm:"column:v2ray_api;default:false"`
	UpdatedAt        int64           `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

type Inbound struct {
	ID              uint               `json:"id" gorm:"primaryKey;autoIncrement"`
	NodeID          uint               `json:"nodeId" gorm:"index;not null;uniqueIndex:idx_node_port,priority:1"`
	CoreType        proto.CoreType     `json:"coreType" gorm:"size:32;not null;default:'xray'"`
	Tag             string             `json:"tag" gorm:"uniqueIndex;size:128;not null"`
	Remark          string             `json:"remark" gorm:"size:128;not null"`
	Enable          bool               `json:"enable" gorm:"not null"`
	SortOrder       int                `json:"sortOrder" gorm:"default:0;index"`
	Listen          string             `json:"listen" gorm:"size:64;default:'0.0.0.0'"`
	ConnectIPFamily string             `json:"connectIpFamily" gorm:"size:8;not null;default:'ipv4'"`
	Port            int                `json:"port" gorm:"not null;uniqueIndex:idx_node_port,priority:2"`
	Protocol        proto.ProtocolType `json:"protocol" gorm:"size:32;not null"`
	Settings        string             `json:"settings" gorm:"type:text"`
	StreamSettings  string             `json:"streamSettings" gorm:"type:text"`
	Sniffing        string             `json:"sniffing" gorm:"type:text"`
	Up              int64              `json:"up" gorm:"default:0"`
	Down            int64              `json:"down" gorm:"default:0"`

	NodeName      string   `json:"nodeName,omitempty" gorm:"-"`
	ClientCount   int      `json:"clientCount" gorm:"-"`
	HostRuleCount int      `json:"hostRuleCount" gorm:"-"`
	CreatedAt     int64    `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt     int64    `json:"updatedAt" gorm:"autoUpdateTime:milli"`
	SyncStatus    string   `json:"syncStatus,omitempty" gorm:"-"`
	SyncErrors    []string `json:"syncErrors,omitempty" gorm:"-"`
}

// Client is defined centrally on Master and attached to Inbounds across any Node.
type Client struct {
	ID                 uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Email              string `json:"email" gorm:"uniqueIndex;size:128;not null"`
	SubID              string `json:"subId" gorm:"uniqueIndex;size:64;not null"`
	UUID               string `json:"uuid" gorm:"size:64;not null"`
	Password           string `json:"password" gorm:"size:128;not null"`
	Flow               string `json:"flow" gorm:"size:64"`
	TotalBytes         int64  `json:"totalBytes" gorm:"default:0"` // 0 = unlimited
	Up                 int64  `json:"up" gorm:"default:0"`
	Down               int64  `json:"down" gorm:"default:0"`
	ExpiryTime         int64  `json:"expiryTime" gorm:"default:0"` // unix ms; 0 = never
	TrafficReset       string `json:"trafficReset" gorm:"size:16;default:'never'"`
	TrafficResetDay    int    `json:"trafficResetDay" gorm:"default:1"`
	LastTrafficResetAt int64  `json:"lastTrafficResetAt" gorm:"default:0"`
	Alerted80          bool   `json:"-" gorm:"default:false"`
	Alerted100         bool   `json:"-" gorm:"default:false"`
	Enable             bool   `json:"enable" gorm:"not null"`
	DisableReason      string `json:"disableReason,omitempty" gorm:"size:16;not null;default:''"`
	LDAPDisabled       bool   `json:"-" gorm:"not null;default:false"`
	Comment            string `json:"comment" gorm:"size:255"`

	InboundIDs    []uint          `json:"inboundIds" gorm:"-"`
	FlowOverrides map[uint]string `json:"flowOverrides,omitempty" gorm:"-"`
	TunnelIPs     map[uint]string `json:"tunnelIps,omitempty" gorm:"-"`
	CreatedAt     int64           `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt     int64           `json:"updatedAt" gorm:"autoUpdateTime:milli"`
	SyncStatus    string          `json:"syncStatus,omitempty" gorm:"-"`
	SyncErrors    []string        `json:"syncErrors,omitempty" gorm:"-"`
}

type ClientInbound struct {
	ClientID     uint   `json:"clientId" gorm:"primaryKey"`
	InboundID    uint   `json:"inboundId" gorm:"primaryKey;index"`
	FlowOverride string `json:"flowOverride" gorm:"size:64"`
	TunnelIP     string `json:"tunnelIp,omitempty" gorm:"size:45"`
	CreatedAt    int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
}

type Setting struct {
	Key   string `json:"key" gorm:"primaryKey;size:64"`
	Value string `json:"value" gorm:"type:text"`
}

// NodeXrayConfig stores per-node Xray outbounds, routing, DNS, and observatory overrides.
type NodeXrayConfig struct {
	ID               uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	NodeID           uint   `json:"nodeId" gorm:"uniqueIndex;not null"`
	Outbounds        string `json:"-" gorm:"type:text;not null"`
	Routing          string `json:"-" gorm:"type:text;not null"`
	DNS              string `json:"-" gorm:"type:text"`
	FakeDNS          string `json:"-" gorm:"type:text"`
	Observatory      string `json:"-" gorm:"type:text"`
	BurstObservatory string `json:"-" gorm:"type:text"`
	Reverse          string `json:"-" gorm:"type:text"`
	UpdatedAt        int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

type NodeSingboxConfig struct {
	ID        uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	NodeID    uint   `json:"nodeId" gorm:"uniqueIndex;not null"`
	Endpoints string `json:"-" gorm:"type:text"`
	Outbounds string `json:"-" gorm:"type:text;not null"`
	Route     string `json:"-" gorm:"type:text;not null"`
	DNS       string `json:"-" gorm:"type:text"`
	RuleSet   string `json:"-" gorm:"type:text"`
	UpdatedAt int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

// ManagedCertificate stores ACME metadata only. Account keys, DNS provider
// credentials, certificate private keys, and issued certificate material live
// in a mode-0700 directory under the Master data directory.
type ManagedCertificate struct {
	CloudflareCredentialID string `json:"-" gorm:"size:36;index"`
	ID                     string `json:"id" gorm:"primaryKey;size:36"`
	Domains                string `json:"domains" gorm:"type:text;not null"`
	Challenge              string `json:"challenge" gorm:"size:16;not null"`
	DirectoryURL           string `json:"directoryUrl" gorm:"size:255;not null"`
	Email                  string `json:"email" gorm:"size:255"`
	NodeIDs                string `json:"-" gorm:"type:text"`
	NodePaths              string `json:"-" gorm:"type:text"`
	Status                 string `json:"status" gorm:"size:24;not null;default:'pending'"`
	LastError              string `json:"lastError,omitempty" gorm:"type:text"`
	NotAfter               int64  `json:"notAfter"`
	UpdatedAt              int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
	CreatedAt              int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
}

// TrafficStat stores hourly aggregated traffic deltas per node or client.
type TrafficStat struct {
	ID          uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	BucketStart int64  `json:"bucketStart" gorm:"uniqueIndex:idx_traffic_stat_bucket,priority:1;index;index:idx_traffic_entity_time,priority:3;not null"`
	EntityType  string `json:"entityType" gorm:"uniqueIndex:idx_traffic_stat_bucket,priority:2;index:idx_traffic_entity_time,priority:1;size:16;not null"` // "node" or "client"
	EntityID    uint   `json:"entityId" gorm:"uniqueIndex:idx_traffic_stat_bucket,priority:3;index:idx_traffic_entity_time,priority:2;not null"`
	Up          int64  `json:"up" gorm:"default:0"`
	Down        int64  `json:"down" gorm:"default:0"`
}

// NodePerformance stores hourly sums, not means. Larger windows combine sample counts.
type NodePerformance struct {
	NodeID        uint  `gorm:"primaryKey;autoIncrement:false"`
	BucketStart   int64 `gorm:"primaryKey;autoIncrement:false;index"`
	Samples       int
	CPU           float64
	Memory        float64
	MemorySamples int
	Disk          float64
	DiskSamples   int
	Upload        float64
	Download      float64
}

// NodeUptimeStat stores hourly online/total heartbeat sample counts per node.
type NodeUptimeStat struct {
	ID            uint  `json:"id" gorm:"primaryKey;autoIncrement"`
	BucketStart   int64 `json:"bucketStart" gorm:"uniqueIndex:idx_node_uptime_bucket,priority:1;index;not null"`
	NodeID        uint  `json:"nodeId" gorm:"uniqueIndex:idx_node_uptime_bucket,priority:2;not null"`
	OnlineSamples int   `json:"onlineSamples" gorm:"default:0"`
	TotalSamples  int   `json:"totalSamples" gorm:"default:0"`
}

// AuditLog records authentication and security-sensitive administrative actions.
type AuditLog struct {
	ID        uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Username  string `json:"username" gorm:"size:64;index"`
	IP        string `json:"ip" gorm:"size:64"`
	Action    string `json:"action" gorm:"size:64;index;not null"`
	Target    string `json:"target" gorm:"size:128"`
	Detail    string `json:"detail" gorm:"type:text"`
	Success   bool   `json:"success" gorm:"default:true"`
	CreatedAt int64  `json:"createdAt" gorm:"index;autoCreateTime:milli"`
}

// SubAccessLog records subscription endpoint fetches for auditing and abuse detection.
type SubAccessLog struct {
	ID          uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	ClientID    uint   `json:"clientId" gorm:"index"`
	SubID       string `json:"subId" gorm:"size:64;index"`
	ClientEmail string `json:"clientEmail" gorm:"size:128"`
	IP          string `json:"ip" gorm:"size:64"`
	UserAgent   string `json:"userAgent" gorm:"size:255"`
	Format      string `json:"format" gorm:"size:32"`
	StatusCode  int    `json:"statusCode"`
	CreatedAt   int64  `json:"createdAt" gorm:"index;autoCreateTime:milli"`
}

// InboundHostRule defines per-inbound subscription & CDN/relay host override entries.
// When an inbound has one or more enabled host rules, subscription generation expands
// those rules (instead of emitting a single default node PublicHost entry).
type InboundHostRule struct {
	ID              uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	InboundID       uint   `json:"inboundId" gorm:"index;not null"`
	Enable          bool   `json:"enable" gorm:"not null;default:true"`
	SortOrder       int    `json:"sortOrder" gorm:"default:0"`
	Remark          string `json:"remark" gorm:"size:128"`
	Address         string `json:"address" gorm:"type:text;not null"` // single host/IP or comma/newline-separated list
	Port            int    `json:"port" gorm:"default:0"`             // 0 = inherit inbound port
	Security        string `json:"security" gorm:"size:16"`           // "" | "same" | "tls" | "reality" | "none"
	SNI             string `json:"sni" gorm:"size:255"`
	HostHeader      string `json:"hostHeader" gorm:"size:255"`
	Path            string `json:"path" gorm:"size:255"`
	ALPN            string `json:"alpn" gorm:"size:128"`
	Fingerprint     string `json:"fingerprint" gorm:"size:64"`
	AllowInsecure   string `json:"allowInsecure" gorm:"size:16"`   // "" (inherit) | "true" | "false"
	ExcludeSubTypes string `json:"excludeSubTypes" gorm:"size:64"` // comma-separated: raw,clash,singbox,surge,loon,qx
	CreatedAt       int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt       int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

// RealityWatch stores automated REALITY camouflage target probing & failover settings per inbound.
type RealityWatch struct {
	ID            uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	InboundID     uint   `json:"inboundId" gorm:"uniqueIndex;not null"`
	Enabled       bool   `json:"enabled" gorm:"not null;default:false"`
	AutoSwitch    bool   `json:"autoSwitch" gorm:"not null;default:true"`
	Spares        string `json:"-" gorm:"type:text"` // JSON []string
	FailCount     int    `json:"failCount" gorm:"default:0"`
	LastOK        bool   `json:"lastOk" gorm:"default:false"`
	LastLatencyMs int    `json:"lastLatencyMs" gorm:"default:0"`
	LastReason    string `json:"lastReason" gorm:"type:text"`
	LastCheckedAt int64  `json:"lastCheckedAt" gorm:"default:0"`
	Events        string `json:"-" gorm:"type:text"` // JSON []RealityWatchEvent
	UpdatedAt     int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

// APIToken stores SHA-256 hashed scoped Bearer API tokens for automation and read-only monitoring.
type APIToken struct {
	ID         uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Name       string `json:"name" gorm:"size:128;not null"`
	Prefix     string `json:"prefix" gorm:"size:24;not null"`
	TokenHash  string `json:"-" gorm:"uniqueIndex;size:64;not null"`
	Scope      string `json:"scope" gorm:"size:24;not null;default:'readonly'"` // admin | readonly | monitor
	Enabled    bool   `json:"enabled" gorm:"not null;default:true"`
	ExpiresAt  int64  `json:"expiresAt" gorm:"default:0"` // unix ms; 0 = never
	LastUsedAt int64  `json:"lastUsedAt" gorm:"default:0"`
	LastUsedIP string `json:"lastUsedIp" gorm:"size:64"`
	CreatedAt  int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt  int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}
