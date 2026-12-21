import type { CoreState, CoreType, InboundItem, NodeCore, NodeItem, ProtocolType } from './api';
import { tr, type TxFn } from './i18n';

export type TransportType = 'tcp' | 'ws' | 'grpc' | 'xhttp' | 'httpupgrade' | (string & {});
export type SecurityType = 'none' | 'tls' | 'reality';

export interface CoreProtocolOption {
  value: ProtocolType;
  label: string;
  usesTransport: boolean;
  usesSecurity: boolean;
}

export interface CoreOption {
  value: string;
  label: string;
}

export interface CoreFeatures {
  vlessEncryption: boolean;
  reality: boolean;
  ss2022: boolean;
  ss2022SingleUserChaCha: boolean;
  realityKeyGen: boolean;
  ss2022KeyGen: boolean;
  structuredProtocols: string[];
}

export interface CoreDescriptor {
  type: CoreType;
  name: string;
  fullName: string;
  shortTag: string;
  description: string;
  awaitingConfigHint: string;
  accentColor: string;
  accentBg: string;
  tagColor: string;
  protocols: CoreProtocolOption[];
  transports: CoreOption[];
  securities: CoreOption[];
  features: CoreFeatures;
}

const STANDARD_PROTOCOLS: CoreProtocolOption[] = [
  { value: 'vless', label: 'VLESS', usesTransport: true, usesSecurity: true },
  { value: 'trojan', label: 'Trojan', usesTransport: true, usesSecurity: true },
  { value: 'vmess', label: 'VMess', usesTransport: true, usesSecurity: true },
  { value: 'shadowsocks', label: 'Shadowsocks', usesTransport: false, usesSecurity: false },
  { value: 'socks', label: 'SOCKS5', usesTransport: false, usesSecurity: false },
];

const SINGBOX_PROTOCOLS: CoreProtocolOption[] = [
  { value: 'hysteria2', label: 'Hysteria 2', usesTransport: false, usesSecurity: true },
  { value: 'tuic', label: 'TUIC v5', usesTransport: false, usesSecurity: true },
  { value: 'anytls', label: 'AnyTLS', usesTransport: false, usesSecurity: true },
  { value: 'vless', label: 'VLESS', usesTransport: true, usesSecurity: true },
  { value: 'shadowsocks', label: 'Shadowsocks', usesTransport: false, usesSecurity: false },
  { value: 'trojan', label: 'Trojan', usesTransport: true, usesSecurity: true },
  { value: 'vmess', label: 'VMess', usesTransport: true, usesSecurity: true },
  { value: 'naive', label: 'NaiveProxy', usesTransport: false, usesSecurity: true },
  { value: 'socks', label: 'SOCKS5', usesTransport: false, usesSecurity: false },
];

const CORE_ORDER: string[] = ['xray', 'sing-box', 'mita', 'tsubasa'];

export function getCoreDescriptor(coreType?: CoreType | null, tx: TxFn = tr): CoreDescriptor {
  const defaultHint = tx(
    '当前节点暂无启用中的入站配置，添加并启用入站后将自动启动',
    'No enabled inbound on this node yet; core will auto-start once an enabled inbound is added.',
  );
  const key = (coreType || '').trim();
  if (key === 'xray') {
    return {
      type: 'xray',
      name: 'Xray',
      fullName: 'Xray-core',
      shortTag: 'X',
      description: tx('XTLS / REALITY / XHTTP 全协议代理内核', 'Full-protocol proxy core (XTLS / REALITY / XHTTP)'),
      awaitingConfigHint: defaultHint,
      accentColor: '#2563eb',
      accentBg: 'rgba(37, 99, 235, 0.12)',
      tagColor: 'geekblue',
      protocols: STANDARD_PROTOCOLS,
      transports: [
        { value: 'tcp', label: 'TCP (Raw)' },
        { value: 'ws', label: 'WebSocket (WS)' },
        { value: 'grpc', label: 'gRPC' },
        { value: 'xhttp', label: 'XHTTP (SplitHTTP)' },
        { value: 'httpupgrade', label: 'HTTPUpgrade' },
      ],
      securities: [
        { value: 'reality', label: tx('REALITY (免证书推荐)', 'REALITY (Recommended, certless)') },
        { value: 'tls', label: 'TLS' },
        { value: 'none', label: tx('无加密 (None)', 'None') },
      ],
      features: {
        vlessEncryption: true,
        reality: true,
        ss2022: true,
        ss2022SingleUserChaCha: true,
        realityKeyGen: true,
        ss2022KeyGen: true,
        structuredProtocols: STANDARD_PROTOCOLS.map((p) => p.value),
      },
    };
  }
  if (key === 'sing-box') {
    return {
      type: 'sing-box',
      name: 'sing-box',
      fullName: 'sing-box',
      shortTag: 'S',
      description: tx('Hysteria 2 / TUIC / AnyTLS / REALITY 通用内核', 'Universal proxy core (Hysteria 2 / TUIC / AnyTLS / REALITY)'),
      awaitingConfigHint: defaultHint,
      accentColor: '#0891b2',
      accentBg: 'rgba(8, 145, 178, 0.12)',
      tagColor: 'cyan',
      protocols: SINGBOX_PROTOCOLS,
      transports: [
        { value: 'tcp', label: 'TCP' },
        { value: 'ws', label: 'WebSocket (WS)' },
        { value: 'grpc', label: 'gRPC' },
        { value: 'httpupgrade', label: 'HTTPUpgrade' },
      ],
      securities: [
        { value: 'reality', label: 'REALITY' },
        { value: 'tls', label: 'TLS' },
        { value: 'none', label: tx('无加密 (None)', 'None') },
      ],
      features: {
        vlessEncryption: false,
        reality: true,
        ss2022: true,
        ss2022SingleUserChaCha: true,
        realityKeyGen: true,
        ss2022KeyGen: true,
        structuredProtocols: SINGBOX_PROTOCOLS.map((p) => p.value),
      },
    };
  }
  if (key === 'mita') {
    return {
      type: 'mita',
      name: 'Mieru',
      fullName: 'Mieru (mita)',
      shortTag: 'M',
      description: tx('Mieru 高隐蔽传输代理内核', 'Mieru stealth transport proxy core'),
      awaitingConfigHint: tx(
        '当前节点暂无启用中的入站配置或活跃客户端，添加入站并绑定有效客户端后将自动启动',
        'No enabled inbound or active client on this node yet; core will auto-start once configured.',
      ),
      accentColor: '#7c3aed',
      accentBg: 'rgba(124, 58, 237, 0.12)',
      tagColor: 'purple',
      protocols: [{ value: 'mieru', label: 'Mieru', usesTransport: false, usesSecurity: false }],
      transports: [
        { value: 'tcp', label: 'TCP' },
        { value: 'udp', label: 'UDP' },
      ],
      securities: [{ value: 'none', label: tx('内置加密 (Native)', 'Native Encryption') }],
      features: {
        vlessEncryption: false,
        reality: false,
        ss2022: false,
        ss2022SingleUserChaCha: false,
        realityKeyGen: false,
        ss2022KeyGen: false,
        structuredProtocols: ['mieru'],
      },
    };
  }
  if (key === 'tsubasa') {
    return {
      type: 'tsubasa',
      name: 'Tsubasa',
      fullName: 'Tsubasa (tsubasa-tun)',
      shortTag: 'T',
      description: tx('基于 UDP 的多用户 IPv4 隧道', 'Multi-user IPv4 tunnel over UDP'),
      awaitingConfigHint: tx(
        '启用 Tsubasa 入站并绑定有效客户端后将自动启动',
        'Enable a Tsubasa inbound and bind an active client to start automatically.',
      ),
      accentColor: '#047857',
      accentBg: 'rgba(4, 120, 87, 0.12)',
      tagColor: 'green',
      protocols: [{ value: 'tsubasa', label: 'Tsubasa', usesTransport: false, usesSecurity: false }],
      transports: [{ value: 'udp', label: 'UDP' }],
      securities: [{ value: 'none', label: tx('内置加密 (Native)', 'Native Encryption') }],
      features: {
        vlessEncryption: false,
        reality: false,
        ss2022: false,
        ss2022SingleUserChaCha: false,
        realityKeyGen: false,
        ss2022KeyGen: false,
        structuredProtocols: ['tsubasa'],
      },
    };
  }
  const label = key || 'unknown';
  return {
    type: label,
    name: label,
    fullName: label,
    shortTag: label.slice(0, 1).toUpperCase() || 'C',
    description: tx('扩展代理内核插槽', 'Extended proxy core slot'),
    awaitingConfigHint: defaultHint,
    accentColor: '#6366f1',
    accentBg: 'rgba(99, 102, 241, 0.12)',
    tagColor: 'blue',
    protocols: STANDARD_PROTOCOLS,
    transports: [
      { value: 'tcp', label: 'TCP' },
      { value: 'ws', label: 'WebSocket (WS)' },
      { value: 'grpc', label: 'gRPC' },
    ],
    securities: [
      { value: 'tls', label: 'TLS' },
      { value: 'reality', label: 'REALITY' },
      { value: 'none', label: tx('无加密 (None)', 'None') },
    ],
    features: {
      vlessEncryption: false,
      reality: true,
      ss2022: true,
      ss2022SingleUserChaCha: false,
      realityKeyGen: true,
      ss2022KeyGen: true,
      structuredProtocols: STANDARD_PROTOCOLS.map((p) => p.value),
    },
  };
}

export interface CoreStateMeta {
  label: string;
  tagColor: string;
  dotClass: string;
}

export interface CoreDisplayState extends CoreStateMeta {
  awaitingConfig: boolean;
  hint?: string;
}

export function getCoreStateMeta(state?: CoreState, tx: TxFn = tr): CoreStateMeta {
  switch (state) {
    case 'running':
      return { label: tx('运行中', 'Running'), tagColor: 'success', dotClass: 'mcui-dot-online' };
    case 'stopped':
      return { label: tx('已停止', 'Stopped'), tagColor: 'default', dotClass: 'mcui-dot-offline' };
    case 'installing':
      return { label: tx('安装中', 'Installing'), tagColor: 'processing', dotClass: 'mcui-dot-processing' };
    case 'error':
      return { label: tx('异常', 'Error'), tagColor: 'error', dotClass: 'mcui-dot-error' };
    default:
      return { label: tx('未安装', 'Uninstalled'), tagColor: 'default', dotClass: 'mcui-dot-offline' };
  }
}

export function isCoreAwaitingConfig(
  core?: Pick<NodeCore, 'installed' | 'state' | 'errorMsg' | 'configHash'> | null,
): boolean {
  return Boolean(
    core?.installed &&
      core.state === 'stopped' &&
      !core.errorMsg &&
      (!core.configHash || core.configHash === 'empty'),
  );
}

export function getCoreDisplayState(
  core?: Pick<NodeCore, 'coreType' | 'installed' | 'state' | 'errorMsg' | 'configHash'> | null,
  tx: TxFn = tr,
): CoreDisplayState {
  if (core && isCoreAwaitingConfig(core)) {
    return {
      label: tx('待配置', 'Awaiting Config'),
      tagColor: 'warning',
      dotClass: 'mcui-dot-warn',
      awaitingConfig: true,
      hint: getCoreDescriptor(core.coreType, tx).awaitingConfigHint,
    };
  }
  return {
    ...getCoreStateMeta(core?.state, tx),
    awaitingConfig: false,
  };
}

export function compareCoreType(a: string, b: string): number {
  const ia = CORE_ORDER.indexOf(a);
  const ib = CORE_ORDER.indexOf(b);
  if (ia !== -1 && ib !== -1) return ia - ib;
  if (ia !== -1) return -1;
  if (ib !== -1) return 1;
  return a.localeCompare(b);
}

export function sortNodeCores(cores?: NodeCore[] | null): NodeCore[] {
  if (!cores?.length) return [];
  return [...cores].sort((a, b) => {
    const score = (c: NodeCore) => (c.installed ? 0 : c.state === 'installing' || c.state === 'error' ? 1 : 2);
    const diff = score(a) - score(b);
    return diff !== 0 ? diff : compareCoreType(a.coreType, b.coreType);
  });
}

export function getInstalledCores(node?: NodeItem | null): NodeCore[] {
  return sortNodeCores(node?.cores).filter((c) => c.installed);
}

export function getVisibleNodeCores(cores?: NodeCore[] | null): NodeCore[] {
  return sortNodeCores(cores).filter((c) => c.installed || c.state === 'installing' || c.state === 'error');
}

export function getKnownCoreTypes(nodes: NodeItem[], inbounds: InboundItem[]): CoreType[] {
  const set = new Set<string>();
  for (const n of nodes) {
    for (const c of n.cores ?? []) {
      if (c.coreType) set.add(c.coreType);
    }
  }
  for (const ib of inbounds) {
    if (ib.coreType) set.add(ib.coreType);
  }
  if (set.size === 0) {
    set.add('xray');
  }
  return Array.from(set).sort(compareCoreType);
}

export function formatInboundPort(ib: InboundItem): string {
  if (ib.coreType === 'mita' || ib.coreType === 'tsubasa') {
    try {
      const settings = JSON.parse(ib.settings || '{}');
      if (ib.coreType === 'mita' && settings.portRange) return String(settings.portRange);
      if (ib.coreType === 'tsubasa' && settings.portEnd > ib.port) return `${ib.port}-${settings.portEnd}`;
    } catch {
      // Historical records may not have valid settings; show the base port.
    }
  }
  return String(ib.port);
}

export function formatProtocolLabel(protocol: string): string {
  const map: Record<string, string> = {
    vless: 'VLESS',
    vmess: 'VMess',
    trojan: 'Trojan',
    shadowsocks: 'Shadowsocks',
    socks: 'SOCKS5',
    hysteria2: 'Hysteria2',
    tuic: 'TUIC',
    anytls: 'AnyTLS',
    naive: 'NaiveProxy',
    mieru: 'Mieru',
    tsubasa: 'Tsubasa',
  };
  return map[protocol.toLowerCase()] || protocol.toUpperCase();
}
