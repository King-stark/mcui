package proto

import "encoding/json"

type CoreType string

const (
	CoreXray    CoreType = "xray"
	CoreMita    CoreType = "mita"
	CoreSingbox CoreType = "sing-box"
	CoreTsubasa CoreType = "tsubasa"
)

type CoreState string

const (
	CoreUninstalled CoreState = "uninstalled"
	CoreInstalling  CoreState = "installing"
	CoreStopped     CoreState = "stopped"
	CoreRunning     CoreState = "running"
	CoreError       CoreState = "error"
)

type ProtocolType string

const (
	ProtocolMieru       ProtocolType = "mieru"
	ProtocolTsubasa     ProtocolType = "tsubasa"
	ProtocolVLESS       ProtocolType = "vless"
	ProtocolVMess       ProtocolType = "vmess"
	ProtocolTrojan      ProtocolType = "trojan"
	ProtocolShadowsocks ProtocolType = "shadowsocks"
	ProtocolSOCKS       ProtocolType = "socks"
	ProtocolHysteria2   ProtocolType = "hysteria2"
	ProtocolTUIC        ProtocolType = "tuic"
	ProtocolAnyTLS      ProtocolType = "anytls"
	ProtocolNaive       ProtocolType = "naive"
)

type SystemMetrics struct {
	Hostname     string  `json:"hostname"`
	OS           string  `json:"os"`
	Arch         string  `json:"arch"`
	PublicIPv4   string  `json:"publicIpv4,omitempty"`
	PublicIPv6   string  `json:"publicIpv6,omitempty"`
	CPUPercent   float64 `json:"cpuPercent"`
	CPUCores     int     `json:"cpuCores"`
	MemUsed      uint64  `json:"memUsed"`
	MemTotal     uint64  `json:"memTotal"`
	DiskUsed     uint64  `json:"diskUsed"`
	DiskTotal    uint64  `json:"diskTotal"`
	NetUpRate    uint64  `json:"netUpRate"`
	NetDownRate  uint64  `json:"netDownRate"`
	NetUpTotal   uint64  `json:"netUpTotal"`
	NetDownTotal uint64  `json:"netDownTotal"`
	Uptime       uint64  `json:"uptime"`
}

type CoreStatus struct {
	CoreType    CoreType  `json:"coreType"`
	Installed   bool      `json:"installed"`
	Version     string    `json:"version,omitempty"`
	State       CoreState `json:"state"`
	ErrorMsg    string    `json:"errorMsg,omitempty"`
	ProgressPct int       `json:"progressPct,omitempty"`
	ConfigHash  string    `json:"configHash,omitempty"`
	V2RayAPI    bool      `json:"v2rayApi,omitempty"`
}

type TrafficCounter struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// AgentReport is sent periodically by Agent over the reverse tunnel to Master.
type AgentReport struct {
	AgentVersion   string                    `json:"agentVersion"`
	CanSelfUpdate  bool                      `json:"canSelfUpdate,omitempty"`
	System         SystemMetrics             `json:"system"`
	Cores          []CoreStatus              `json:"cores"`
	UserTraffic    map[string]TrafficCounter `json:"userTraffic,omitempty"`
	InboundTraffic map[string]TrafficCounter `json:"inboundTraffic,omitempty"`
	Timestamp      int64                     `json:"timestamp"`
}

// AgentUpdateRequest instructs an online Agent to self-update via the reverse tunnel.
type AgentUpdateRequest struct {
	Version string `json:"version"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

type DeployCertificateRequest struct {
	ID             string `json:"id"`
	CertificatePEM string `json:"certificatePem"`
	PrivateKeyPEM  string `json:"privateKeyPem"`
}

type DeployCertificateResponse struct {
	CertificateFile string   `json:"certificateFile"`
	PrivateKeyFile  string   `json:"privateKeyFile"`
	Warnings        []string `json:"warnings,omitempty"`
}

// InstallCoreRequest instructs the Agent to download, verify, and install a proxy core.
type InstallCoreRequest struct {
	CoreType    CoreType `json:"coreType"`
	Version     string   `json:"version"`
	ArchiveURL  string   `json:"archiveUrl"`
	SHA256      string   `json:"sha256,omitempty"`
	ArchivePath string   `json:"-"`
}

type UninstallCoreRequest struct {
	CoreType CoreType `json:"coreType"`
}

type CoreActionRequest struct {
	CoreType CoreType `json:"coreType"`
	Action   string   `json:"action"` // "start" | "stop" | "restart"
}

type InboundUserSpec struct {
	Email    string `json:"email"`
	TunnelIP string `json:"tunnelIp,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	Password string `json:"password,omitempty"`
	Flow     string `json:"flow,omitempty"`
	Security string `json:"security,omitempty"`
}

type InboundSpec struct {
	Tag            string            `json:"tag"`
	Protocol       ProtocolType      `json:"protocol"`
	Listen         string            `json:"listen"`
	Port           int               `json:"port"`
	Settings       json.RawMessage   `json:"settings,omitempty"`
	StreamSettings json.RawMessage   `json:"streamSettings,omitempty"`
	Sniffing       json.RawMessage   `json:"sniffing,omitempty"`
	Users          []InboundUserSpec `json:"users"`
}

// DesiredCoreSpec represents the declarative state of a single Core on an Agent node.
type DesiredCoreSpec struct {
	CoreType         CoreType        `json:"coreType"`
	Inbounds         []InboundSpec   `json:"inbounds"`
	Endpoints        json.RawMessage `json:"endpoints,omitempty"`
	Outbounds        json.RawMessage `json:"outbounds,omitempty"`
	Routing          json.RawMessage `json:"routing,omitempty"`
	RuleSet          json.RawMessage `json:"ruleSet,omitempty"`
	DNS              json.RawMessage `json:"dns,omitempty"`
	FakeDNS          json.RawMessage `json:"fakedns,omitempty"`
	Observatory      json.RawMessage `json:"observatory,omitempty"`
	BurstObservatory json.RawMessage `json:"burstObservatory,omitempty"`
	Reverse          json.RawMessage `json:"reverse,omitempty"`
}

type ApplyStateResponse struct {
	Applied    bool   `json:"applied"`
	HotApplied bool   `json:"hotApplied"`
	ConfigHash string `json:"configHash"`
}

type EnrollRequest struct {
	EnrollToken string `json:"enrollToken"`
	Hostname    string `json:"hostname"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
}

type EnrollResponse struct {
	NodeID    uint   `json:"nodeId"`
	NodeName  string `json:"nodeName"`
	NodeToken string `json:"nodeToken"`
}

type APIEnvelope[T any] struct {
	Success bool   `json:"success"`
	Msg     string `json:"msg,omitempty"`
	Obj     T      `json:"obj,omitempty"`
}

// RealityProbeRequest instructs an Agent node to perform a real TLS 1.3 handshake probe
// against a REALITY camouflage target from the node's own network vantage point.
type RealityProbeRequest struct {
	Target     string `json:"target"`
	ServerName string `json:"serverName,omitempty"`
	TimeoutMs  int    `json:"timeoutMs,omitempty"`
}

type RealityProbeResponse struct {
	Target      string `json:"target"`
	ServerName  string `json:"serverName"`
	OK          bool   `json:"ok"`
	LatencyMs   int    `json:"latencyMs"`
	TLSVersion  string `json:"tlsVersion,omitempty"`
	ALPN        string `json:"alpn,omitempty"`
	CertSubject string `json:"certSubject,omitempty"`
	CertIssuer  string `json:"certIssuer,omitempty"`
	Error       string `json:"error,omitempty"`
}

// OutboundProbeRequest instructs an Agent node to test connectivity and latency
// for a specific Xray or sing-box outbound configuration.
type OutboundProbeRequest struct {
	CoreType  CoreType        `json:"coreType"`
	Tag       string          `json:"tag"`
	Outbound  json.RawMessage `json:"outbound"`
	Mode      string          `json:"mode,omitempty"`      // "tcp" (default) | "http"
	TargetURL string          `json:"targetUrl,omitempty"` // default: https://www.gstatic.com/generate_204
	TimeoutMs int             `json:"timeoutMs,omitempty"`
}

type OutboundProbeResponse struct {
	Tag        string `json:"tag"`
	Mode       string `json:"mode"`
	OK         bool   `json:"ok"`
	LatencyMs  int    `json:"latencyMs"`
	StatusCode int    `json:"statusCode,omitempty"`
	Target     string `json:"target,omitempty"`
	Error      string `json:"error,omitempty"`
}

// ACMEHTTP01ChallengeRequest registers or clears a temporary HTTP-01 challenge token on an Agent node.
type ACMEHTTP01ChallengeRequest struct {
	Token   string `json:"token"`
	KeyAuth string `json:"keyAuth"`
}

type ACMEHTTP01ChallengeResponse struct {
	Listening bool   `json:"listening"`
	Message   string `json:"message,omitempty"`
}
