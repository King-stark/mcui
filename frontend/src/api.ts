import { tr } from './i18n';

export type CoreType = 'xray' | 'sing-box' | 'mita' | 'tsubasa' | (string & {});
export type CoreState = 'uninstalled' | 'installing' | 'stopped' | 'running' | 'error';
export type ProtocolType =
  | 'vless'
  | 'vmess'
  | 'trojan'
  | 'shadowsocks'
  | 'socks'
  | 'hysteria2'
  | 'tuic'
  | 'anytls'
  | 'naive'
  | 'mieru'
  | 'tsubasa'
  | (string & {});
export type ConnectIPFamily = 'ipv4' | 'ipv6';

export interface User {
  id: number;
  username: string;
  totpEnabled?: boolean;
}

export interface NodeCore {
  id: number;
  nodeId: number;
  coreType: CoreType;
  installed: boolean;
  installedVersion: string;
  desiredVersion: string;
  state: CoreState;
  errorMsg: string;
  progressPct: number;
  configHash: string;
  v2rayApi?: boolean;
}

export interface NodeItem {
  id: number;
  name: string;
  publicHost: string;
  agentService?: string;
  remark: string;
  enabled: boolean;
  configDirty: boolean;
  online: boolean;
  lastSeenAt: number;
  agentVersion: string;
  latestAgentVersion?: string;
  agentUpdateAvailable?: boolean;
  agentCanSelfUpdate?: boolean;
  agentUpdateState?: 'updating' | 'failed' | '';
  agentUpdateError?: string;
  agentUpdateId?: string;
  agentUpdateQueued?: boolean;
  hostname: string;
  os: string;
  arch: string;
  publicIpv4: string;
  publicIpv6: string;
  cpuPercent: number;
  cpuCores: number;
  memUsed: number;
  memTotal: number;
  diskUsed: number;
  diskTotal: number;
  netUpRate: number;
  netDownRate: number;
  netUpTotal: number;
  netDownTotal: number;
  uptime: number;
  cores: NodeCore[];
}

export interface AgentUpdateSettings {
  agentUpdateCheckDev: boolean;
  latestAgentVersion?: string;
  checkedAt?: number;
  checkError?: string;
}

export interface ManagedCertificate {
  cloudflareCredentialId?: string;
  id: string;
  domains: string[];
  challenge: 'dns-01' | 'http-01';
  directory: string;
  email?: string;
  nodeIds: number[];
  nodePaths: Record<string, { certificateFile: string; privateKeyFile: string }>;
  status: string;
  lastError?: string;
  notAfter: number;
  createdAt: number;
  updatedAt: number;
}

export interface NodeWithEnroll {
  node: NodeItem;
  enrollToken: string;
}

export interface InboundItem {
  id: number;
  nodeId: number;
  nodeName?: string;
  coreType: CoreType;
  tag: string;
  remark: string;
  enable: boolean;
  sortOrder?: number;
  listen: string;
  connectIpFamily: ConnectIPFamily;
  port: number;
  protocol: ProtocolType;
  settings: string;
  streamSettings: string;
  sniffing: string;
  up: number;
  down: number;
  clientCount?: number;
  hostRuleCount?: number;
  syncStatus?: 'synced' | 'pending';
  syncErrors?: string[];
}

export interface ClientItem {
  id: number;
  email: string;
  subId: string;
  uuid: string;
  password: string;
  flow: string;
  totalBytes: number;
  up: number;
  down: number;
  expiryTime: number;
  trafficReset?: 'never' | 'daily' | 'weekly' | 'monthly';
  trafficResetDay?: number;
  lastTrafficResetAt?: number;
  enable: boolean;
  disableReason?: 'manual' | 'quota' | 'expired' | 'ldap' | 'unknown';
  comment: string;
  inboundIds: number[];
  tunnelIps?: Record<number, string>;
  flowOverrides?: Record<string, string>;
  syncStatus?: 'synced' | 'pending';
  syncErrors?: string[];
}

export interface InboundHostRule {
  id: number;
  inboundId: number;
  enable: boolean;
  sortOrder: number;
  remark: string;
  address: string;
  port: number;
  security: 'same' | 'tls' | 'reality' | 'none' | '';
  sni: string;
  hostHeader: string;
  path: string;
  alpn: string;
  fingerprint: string;
  allowInsecure: '' | 'true' | 'false';
  excludeSubTypes: string;
  createdAt?: number;
  updatedAt?: number;
}

export interface RealityWatchEvent {
  at: number;
  from: string;
  to?: string;
  reason: string;
}

export interface RealityProbeResult {
  target: string;
  serverName: string;
  ok: boolean;
  latencyMs: number;
  tlsVersion?: string;
  alpn?: string;
  certSubject?: string;
  certIssuer?: string;
  error?: string;
}

export interface RealityWatchView {
  inboundId: number;
  target: string;
  serverName: string;
  enabled: boolean;
  autoSwitch: boolean;
  spares: string[];
  failCount: number;
  lastOk: boolean;
  lastLatencyMs: number;
  lastReason?: string;
  lastCheckedAt: number;
  events: RealityWatchEvent[];
  probe?: RealityProbeResult;
}

export interface OutboundProbeResult {
  tag: string;
  mode: string;
  ok: boolean;
  latencyMs: number;
  statusCode?: number;
  target?: string;
  error?: string;
}

export interface APITokenItem {
  id: number;
  name: string;
  prefix: string;
  scope: 'admin' | 'readonly' | 'monitor';
  enabled: boolean;
  expiresAt: number;
  lastUsedAt: number;
  lastUsedIp?: string;
  createdAt: number;
}

export interface CreatedAPIToken {
  token: APITokenItem;
  plaintext: string;
}

export interface LDAPSettings {
  enabled: boolean;
  host: string;
  port: number;
  useTls: boolean;
  startTls: boolean;
  insecureSkipVerify: boolean;
  bindDn: string;
  bindPassword?: string;
  clearBindPassword?: boolean;
  baseDn: string;
  userFilter: string;
  emailAttr: string;
  flagAttr?: string;
  truthyValues: string;
  invertFlag: boolean;
  syncIntervalMinutes: number;
  autoCreate: boolean;
  autoDisable: boolean;
  defaultTotalGB: number;
  defaultExpiryDays: number;
  defaultInboundIds: number[];
  lastSyncAt: number;
  lastSyncError?: string;
  lastSyncSummary?: string;
}

export interface LDAPTestResult {
  matched: number;
  samples: string[];
}

export interface LDAPSyncReport {
  scanned: number;
  created: number;
  enabled: number;
  disabled: number;
  skipped: number;
}

export interface ConfigSyncResult {
  syncStatus?: 'synced' | 'pending';
  syncErrors?: string[];
}

export interface XrayOutbound {
  tag: string;
  protocol: string;
  sendThrough?: string;
  settings?: Record<string, any>;
  streamSettings?: Record<string, any>;
  mux?: Record<string, any>;
  [key: string]: any;
}

export interface XrayRoutingRule {
  type?: string;
  enabled?: boolean;
  comment?: string;
  ruleTag?: string;
  inboundTag?: string[];
  outboundTag?: string;
  balancerTag?: string;
  domain?: string[];
  ip?: string[];
  port?: string;
  sourcePort?: string;
  vlessRoute?: string;
  network?: string;
  source?: string[];
  sourceIP?: string[];
  user?: string[];
  protocol?: string[];
  attrs?: Record<string, string>;
  [key: string]: any;
}

export interface XrayRoutingBalancer {
  tag: string;
  selector: string[];
  fallbackTag?: string;
  strategy?: {
    type?: string;
    settings?: Record<string, any>;
  };
  [key: string]: any;
}

export interface XrayRoutingConfig {
  domainStrategy?: string;
  domainMatcher?: string;
  rules?: XrayRoutingRule[];
  balancers?: XrayRoutingBalancer[];
  [key: string]: any;
}

export interface XrayDnsServerObject {
  address: string;
  port?: number;
  domains?: string[];
  expectedIPs?: string[];
  unexpectedIPs?: string[];
  queryStrategy?: string;
  skipFallback?: boolean;
  disableCache?: boolean;
  finalQuery?: boolean;
  id?: string;
  tag?: string;
  clientIP?: string;
  serveStale?: boolean;
  serveExpiredTTL?: number;
  timeoutMs?: number;
  [key: string]: any;
}

export type XrayDnsServerEntry = string | XrayDnsServerObject;

export interface XrayDnsConfig {
  tag?: string;
  clientIp?: string;
  queryStrategy?: string;
  disableCache?: boolean;
  disableFallback?: boolean;
  disableFallbackIfMatch?: boolean;
  enableParallelQuery?: boolean;
  useSystemHosts?: boolean;
  serveStale?: boolean;
  serveExpiredTTL?: number;
  hosts?: Record<string, string | string[]>;
  servers?: XrayDnsServerEntry[];
  [key: string]: any;
}

export interface XrayFakeDnsEntry {
  ipPool: string;
  poolSize: number;
}

export interface NodeXrayConfigView extends ConfigSyncResult {
  nodeId: number;
  nodeName: string;
  isDefault: boolean;
  outbounds: XrayOutbound[];
  routing: XrayRoutingConfig;
  dns?: XrayDnsConfig;
  fakedns?: XrayFakeDnsEntry[];
  observatory?: Record<string, any>;
  burstObservatory?: Record<string, any>;
  reverse?: Record<string, any>;
  updatedAt?: number;
}

export interface NodeSingboxConfigView extends ConfigSyncResult {
  nodeId: number;
  nodeName: string;
  isDefault: boolean;
  endpoints: unknown[];
  outbounds: unknown[];
  route: Record<string, unknown>;
  dns: Record<string, unknown>;
  ruleSet: unknown[];
  updatedAt?: number;
}

export interface OverviewStats {
  totalNodes: number;
  onlineNodes: number;
  installedCores: number;
  runningCores: number;
  totalInbounds: number;
  totalClients: number;
  activeClients: number;
  netUpRate: number;
  netDownRate: number;
  totalTrafficUp: number;
  totalTrafficDn: number;
}

export interface TrafficPoint {
  timestamp: number;
  up: number;
  down: number;
}

export interface ClientTraffic {
  range: '24h' | '7d' | '30d';
  stepMs: number;
  asOf: number;
  totalUp: number;
  totalDown: number;
  series: TrafficPoint[];
  usedBytes: number;
  quotaBytes: number;
  lastTrafficResetAt: number;
}

export interface EntityTrafficRank {
  id: number;
  name: string;
  up: number;
  down: number;
  total: number;
  uptimePct?: number;
}

export interface AnalyticsOverview {
  range: '24h' | '7d' | '30d';
  stepMs: number;
  totalUp: number;
  totalDown: number;
  averageUptimePct: number;
  series: TrafficPoint[];
  topNodes: EntityTrafficRank[];
  topClients: EntityTrafficRank[];
}

export interface BackupSettings {
  enabled: boolean;
  schedule: 'off' | 'daily' | 'weekly';
  target: 's3' | 'webdav' | 'telegram';
  encryptPassphrase?: string;
  clearEncryptPassphrase?: boolean;
  s3Endpoint?: string;
  s3Region?: string;
  s3Bucket?: string;
  s3Prefix?: string;
  s3AccessKey?: string;
  s3SecretKey?: string;
  clearS3SecretKey?: boolean;
  s3PathStyle: boolean;
  webdavUrl?: string;
  webdavUsername?: string;
  webdavPassword?: string;
  clearWebdavPassword?: boolean;
  telegramBotToken?: string;
  clearTelegramBotToken?: boolean;
  telegramChatId?: string;
  lastBackupAt?: number;
  lastBackupError?: string;
  lastBackupFile?: string;
}

export interface RestoreReport {
  nodes: number;
  inbounds: number;
  clients: number;
  certificates: number;
  acmeRestored: boolean;
}

export interface Import3xUIReport {
  inboundsImported: number;
  inboundsSkipped: number;
  clientsImported: number;
  clientsMerged: number;
  bindingsCreated: number;
  warnings?: string[];
}

export interface NotificationSettings {
  telegramEnabled: boolean;
  telegramBotToken?: string;
  telegramChatIds?: string;
  telegramAllowedUserIds?: string;
  telegramBotOps: boolean;
  webhookEnabled: boolean;
  webhookUrl?: string;
  webhookSecret?: string;
  emailEnabled: boolean;
  smtpHost?: string;
  smtpPort: number;
  smtpUsername?: string;
  smtpPassword?: string;
  smtpFrom?: string;
  smtpTo?: string;
  smtpUseTls: boolean;
  onNodeOffline: boolean;
  nodeOfflineGraceSec: number;
  onCoreCrash: boolean;
  onNodeQuota: boolean;
  onNodeRenewal: boolean;
  onClientQuota: boolean;
  onCertExpiry: boolean;
  onLoginAlert: boolean;
  onRealityWatch?: boolean;
}

export interface SecuritySettings {
  panelBasePath: string;
  panelBasePathLocked?: boolean;
  dockerProxyMode?: 'none' | 'gateway' | 'subnet';
  readonly dockerGateway?: string;
  readonly dockerSubnet?: string;
  subPath: string;
  subPathLocked?: boolean;
  subBaseUrl: string;
  subRateLimitPerMin: number;
  subLogEnabled: boolean;
}

export interface AuditLogItem {
  id: number;
  username: string;
  ip: string;
  action: string;
  target: string;
  detail: string;
  success: boolean;
  createdAt: number;
}

export interface SubAccessLogItem {
  id: number;
  clientId: number;
  subId: string;
  clientEmail: string;
  ip: string;
  userAgent: string;
  format: string;
  statusCode: number;
  createdAt: number;
}

export interface ShareLinkItem {
  nodeId: number;
  nodeName: string;
  inboundId: number;
  inboundRemark: string;
  coreType?: CoreType;
  protocol: ProtocolType;
  port: number;
  link: string;
  clashConfig?: string;
  yamabikoConfig?: string;
}

export type PreviewResult = 'included' | 'unsupported' | 'excluded' | 'missing_address' | 'inbound_disabled' | 'node_unavailable' | 'invalid_host_rule';

export interface SubscriptionPreviewRow {
  inboundId: number;
  name: string;
  nodeName: string;
  protocol: ProtocolType;
  raw: PreviewResult;
  clash: PreviewResult;
  singbox: PreviewResult;
  surge: PreviewResult;
  loon: PreviewResult;
  qx: PreviewResult;
}

export interface SubscriptionBundle {
  preview?: {
    status: 'active' | 'disabled' | 'expired' | 'exhausted';
    rows: SubscriptionPreviewRow[];
  };
  client: ClientItem;
  links: string[];
  linkItems?: ShareLinkItem[];
  rawBase64: string;
}

interface APIEnvelope<T> {
  success: boolean;
  msg?: string;
  obj: T;
}

export function getBasePath(): string {
  const raw = (window as unknown as { __MCUI_BASE_PATH__?: string }).__MCUI_BASE_PATH__;
  if (!raw || raw === '/') return '';
  return raw.endsWith('/') ? raw.slice(0, -1) : raw;
}

export function withBasePath(path: string): string {
  const bp = getBasePath();
  if (!bp) return path;
  if (path.startsWith(bp + '/') || path === bp) return path;
  return `${bp}${path.startsWith('/') ? path : `/${path}`}`;
}

export class ApiError extends Error {
  status: number;
  obj?: unknown;
  constructor(message: string, status: number, obj?: unknown) {
    super(message);
    this.status = status;
    this.obj = obj;
  }
}

export async function apiRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(withBasePath(path), {
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });

  const body = (await res.json().catch(() => ({}))) as Partial<APIEnvelope<T>>;
  if (res.status === 401 && path !== '/api/auth/login' && path !== '/api/auth/me') {
    window.dispatchEvent(new CustomEvent('mcui:unauthorized'));
  }
  if (!res.ok || !body.success) {
    throw new ApiError(body.msg || `HTTP ${res.status}`, res.status, body.obj);
  }
  return body.obj as T;
}

export async function apiUpload<T>(path: string, formData: FormData): Promise<T> {
  const res = await fetch(withBasePath(path), {
    method: 'POST',
    credentials: 'same-origin',
    body: formData,
  });
  const body = (await res.json().catch(() => ({}))) as Partial<APIEnvelope<T>>;
  if (res.status === 401) {
    window.dispatchEvent(new CustomEvent('mcui:unauthorized'));
  }
  if (!res.ok || !body.success) {
    throw new ApiError(body.msg || `HTTP ${res.status}`, res.status, body.obj);
  }
  return body.obj as T;
}

export async function apiDownload(path: string, payload?: Record<string, unknown>): Promise<{ blob: Blob; filename: string }> {
  const res = await fetch(withBasePath(path), {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload ?? {}),
  });
  if (res.status === 401) {
    window.dispatchEvent(new CustomEvent('mcui:unauthorized'));
  }
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as Partial<APIEnvelope<unknown>>;
    throw new Error(body.msg || `HTTP ${res.status}`);
  }
  const cd = res.headers.get('Content-Disposition') || '';
  const match = cd.match(/filename="?([^"]+)"?/);
  const filename = match ? match[1] : 'mcui-backup.tar.gz';
  const blob = await res.blob();
  return { blob, filename };
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 2)} ${units[idx]}`;
}

export function formatSpeed(bytesPerSec: number): string {
  return `${formatBytes(bytesPerSec)}/s`;
}

export function formatUptime(sec: number): string {
  if (!sec) return '-';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

export function generateUUID(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes);
  } else {
    return '';
  }
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

export async function copyToClipboard(text: string): Promise<void> {
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Fall back to execCommand when clipboard API is blocked on plain HTTP origins.
    }
  }
  if (typeof document !== 'undefined') {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    ta.style.pointerEvents = 'none';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    if (ok) return;
  }
  throw new Error(tr('复制失败，请手动复制', 'Copy failed, please copy manually'));
}
