import { useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Collapse,
  Dropdown,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  ClusterOutlined,
  CodeOutlined,
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  GlobalOutlined,
  KeyOutlined,
  MinusCircleOutlined,
  MoreOutlined,
  PlusOutlined,
  SafetyOutlined,
  SearchOutlined,
  SwapOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  apiRequest,
  formatBytes,
  type ConfigSyncResult,
  type ConnectIPFamily,
  type CoreType,
  type InboundItem,
  type ManagedCertificate,
  type NodeCore,
  type NodeItem,
  type ProtocolType,
  type RealityWatchView,
} from './api';
import { CoreSlotEmblem } from './CoreWidgets';
import {
  formatInboundPort,
  formatProtocolLabel,
  getCoreDescriptor,
  getInstalledCores,
  getKnownCoreTypes,
  type CoreDescriptor,
  type SecurityType,
  type TransportType,
} from './cores';
import { tr, useI18n } from './i18n';
import InboundHostRulesDrawer from './InboundHostRulesDrawer';
import InboundRealityWatchModal from './InboundRealityWatchModal';
import TsubasaFields, { tsubasaGeneration, tsubasaSettings } from './TsubasaFields';

function showInboundSyncResult(result: ConfigSyncResult, savedMessage: string, pendingMessage: string) {
  if (result.syncStatus === 'pending') {
    const details = result.syncErrors?.join(tr('；', '; '));
    message.warning(`${pendingMessage}${details ? `${tr('：', ': ')}${details}` : ''}`, 8);
    return;
  }
  message.success(savedMessage);
}

interface InboundFormValues {
  nodeId: number;
  coreType: CoreType;
  remark: string;
  protocol: ProtocolType;
  listen: string;
  connectIpFamily: ConnectIPFamily;
  port: number;
  enable: boolean;
  network: TransportType;
  security: SecurityType;
  tsubasa?: ReturnType<typeof tsubasaSettings>;
  mieruPortRange?: string;
  mieruProfile?: MieruProfile;
  mieruMtu?: number;
  mieruMultiplexing?: string;
  mieruHandshakeMode?: string;
  mieruLoggingLevel?: string;
  mieruDualStack?: string;
  mieruTrafficPattern?: string;
  mieruClientTrafficPattern?: string;
  ssMethod?: string;
  ssPassword?: string;
  socksUdp?: boolean;
  vlessDecryption?: string;
  vlessEncryption?: string;
  wsPath?: string;
  wsHost?: string;
  grpcServiceName?: string;
  xhttpPath?: string;
  httpupgradePath?: string;
  httpupgradeHost?: string;
  tlsServerName?: string;
  tlsCertFile?: string;
  tlsKeyFile?: string;
  tlsManagedCertificateId?: string;
  tlsInsecure?: boolean;
  tlsSelfSigned?: boolean;
  hy2UpMbps?: number;
  hy2DownMbps?: number;
  hy2ObfsType?: string;
  hy2ObfsPassword?: string;
  hy2HopPorts?: string;
  hy2ManageHopPorts?: boolean;
  hy2IgnoreClientBandwidth?: boolean;
  tuicCongestionControl?: string;
  tuicUdpRelayMode?: string;
  tuicZeroRtt?: boolean;
  tuicHeartbeat?: string;
  anytlsPaddingScheme?: string;
  ssShadowtlsEnabled?: boolean;
  ssShadowtlsHandshakeServer?: string;
  ssShadowtlsHandshakePort?: number;
  ssShadowtlsStrictMode?: boolean;
  realityDest?: string;
  realityServerName?: string;
  realityPrivateKey?: string;
  realityPublicKey?: string;
  realityShortIds?: string[];
  realityShow?: boolean;
  realityFingerprint?: string;
  realityMaxTimeDiff?: number;
  realitySpiderX?: string;
  sniffingEnabled?: boolean;
  sniffingDestOverride?: string[];
  sniffingRouteOnly?: boolean;
  sniffingDomainsExcluded?: string[];
  sockoptAcceptProxyProtocol?: boolean;
  sockoptTcpFastOpen?: boolean;
  sockoptTcpMptcp?: boolean;
  sockoptTproxy?: string;
  sockoptMark?: number;
  sockoptTcpCongestion?: string;
  fallbacks?: Array<{ dest?: string; name?: string; alpn?: string; path?: string; xver?: number }>;
  rawSettingsJson?: string;
  rawStreamSettingsJson?: string;
}

interface NodeFilterOption {
  value: number;
  label: string;
  searchText: string;
  online: boolean;
  host?: string;
  isAll: boolean;
  count: number;
}

type MieruProfile = 'iplc' | 'balanced' | 'stealth' | 'custom';

function randomMieruSeed(): number {
  try {
    const value = new Uint32Array(1);
    window.crypto.getRandomValues(value);
    return value[0] & 0x7fffffff;
  } catch {
    return Math.floor(Math.random() * 0x80000000);
  }
}

function mieruTrafficPattern(profile: 'balanced' | 'stealth', seed: number): Record<string, unknown> {
  const stealth = profile === 'stealth';
  return {
    seed,
    unlockAll: false,
    ...(stealth ? { tcpFragment: { enable: true, maxSleepMs: 8 } } : {}),
    nonce: {
      type: 'NONCE_TYPE_PRINTABLE',
      applyToAllUDPPacket: true,
      minLen: stealth ? 6 : 4,
      maxLen: stealth ? 12 : 8,
    },
    padding: {
      maxMiddlePaddingLen: stealth ? 64 : 0,
      maxEndPaddingLen: stealth ? 255 : 128,
    },
  };
}

function inferMieruProfile(values: Partial<InboundFormValues>): MieruProfile {
  const network = (values.network || 'tcp').toLowerCase();
  if (
    network !== 'tcp' ||
    (values.mieruMtu !== undefined && values.mieruMtu !== 1400) ||
    (values.mieruMultiplexing && values.mieruMultiplexing !== 'MULTIPLEXING_OFF') ||
    (values.mieruHandshakeMode && values.mieruHandshakeMode !== 'HANDSHAKE_NO_WAIT')
  ) {
    return 'custom';
  }
  if (!values.mieruTrafficPattern?.trim()) return 'iplc';
  try {
    const pattern = JSON.parse(values.mieruTrafficPattern) as Record<string, any>;
    const nonce = pattern.nonce || {};
    const padding = pattern.padding || {};
    const tcpFragment = pattern.tcpFragment || {};
    if (
      nonce.type === 'NONCE_TYPE_PRINTABLE' &&
      nonce.applyToAllUDPPacket === true &&
      nonce.minLen === 4 && nonce.maxLen === 8 &&
      padding.maxMiddlePaddingLen === 0 && padding.maxEndPaddingLen === 128 &&
      tcpFragment.enable !== true
    ) {
      return 'balanced';
    }
    if (
      nonce.type === 'NONCE_TYPE_PRINTABLE' &&
      nonce.applyToAllUDPPacket === true &&
      nonce.minLen === 6 && nonce.maxLen === 12 &&
      padding.maxMiddlePaddingLen === 64 && padding.maxEndPaddingLen === 255 &&
      tcpFragment.enable === true
    ) {
      return 'stealth';
    }
  } catch {
    return 'custom';
  }
  return 'custom';
}

function mieruProfileForInbound(inbound: InboundItem): MieruProfile {
  try {
    const settings = JSON.parse(inbound.settings || '{}');
    if (['iplc', 'balanced', 'stealth', 'custom'].includes(settings.profile)) return settings.profile;
    const stream = JSON.parse(inbound.streamSettings || '{}');
    return inferMieruProfile({
      network: (stream.network || 'tcp').toLowerCase() as TransportType,
      mieruMtu: settings.mtu,
      mieruMultiplexing: settings.multiplexing,
      mieruHandshakeMode: settings.handshakeMode,
      mieruTrafficPattern: settings.trafficPattern ? JSON.stringify(settings.trafficPattern) : '',
    });
  } catch {
    return 'custom';
  }
}

function mieruTrafficPatternForInbound(inbound: InboundItem): Record<string, unknown> | undefined {
  try {
    const settings = JSON.parse(inbound.settings || '{}');
    return settings.trafficPattern;
  } catch {
    return undefined;
  }
}

function mieruTrafficPresetForInbound(inbound: InboundItem): MieruProfile {
  const pattern = mieruTrafficPatternForInbound(inbound);
  if (!pattern) return 'custom';
  return inferMieruProfile({
    network: 'tcp',
    mieruMtu: 1400,
    mieruMultiplexing: 'MULTIPLEXING_OFF',
    mieruHandshakeMode: 'HANDSHAKE_NO_WAIT',
    mieruTrafficPattern: JSON.stringify(pattern),
  });
}

function buildStructuredPayloads(
  v: Partial<InboundFormValues>,
  coreMeta: CoreDescriptor,
  generation: number,
): { settings: Record<string, unknown>; streamSettings: Record<string, unknown> } {
  if (v.protocol === 'tsubasa') {
    return { settings: tsubasaSettings(v.tsubasa, generation), streamSettings: { network: 'udp', security: 'none' } };
  }
  const settings: Record<string, unknown> = {};
  if (v.protocol === 'vless') {
    if (coreMeta.features.vlessEncryption) {
      settings.decryption = v.vlessDecryption || 'none';
      settings.encryption = v.vlessEncryption || 'none';
    }
  } else if (v.protocol === 'mieru') {
    settings.profile = v.mieruProfile || 'custom';
    if (v.mieruPortRange) settings.portRange = v.mieruPortRange;
    if (v.mieruMtu) settings.mtu = v.mieruMtu;
    if (v.mieruMultiplexing) settings.multiplexing = v.mieruMultiplexing;
    if (v.mieruHandshakeMode) settings.handshakeMode = v.mieruHandshakeMode;
    if (v.mieruLoggingLevel) settings.loggingLevel = v.mieruLoggingLevel;
    if (v.mieruDualStack) settings.dualStack = v.mieruDualStack;
    if (v.mieruTrafficPattern?.trim()) settings.trafficPattern = JSON.parse(v.mieruTrafficPattern);
    if (v.mieruClientTrafficPattern?.trim()) settings.clientTrafficPattern = v.mieruClientTrafficPattern.trim();
  } else if (v.protocol === 'hysteria2') {
    if (v.hy2UpMbps && v.hy2UpMbps > 0) settings.upMbps = v.hy2UpMbps;
    if (v.hy2DownMbps && v.hy2DownMbps > 0) settings.downMbps = v.hy2DownMbps;
    if (v.hy2IgnoreClientBandwidth) settings.ignoreClientBandwidth = true;
    if (v.hy2ObfsType === 'salamander') {
      settings.obfsType = 'salamander';
      settings.obfsPassword = v.hy2ObfsPassword || '';
    }
    if (v.hy2HopPorts?.trim()) settings.hopPorts = v.hy2HopPorts.trim();
    if (v.hy2ManageHopPorts) settings.manageHopPorts = true;
  } else if (v.protocol === 'tuic') {
    settings.congestionControl = v.tuicCongestionControl || 'bbr';
    settings.udpRelayMode = v.tuicUdpRelayMode || 'native';
    if (v.tuicZeroRtt) settings.zeroRttHandshake = true;
    if (v.tuicHeartbeat?.trim()) settings.heartbeat = v.tuicHeartbeat.trim();
  } else if (v.protocol === 'anytls') {
    const lines = (v.anytlsPaddingScheme || '')
      .split('\n')
      .map((l) => l.trim())
      .filter(Boolean);
    if (lines.length > 0) settings.paddingScheme = lines;
  } else if (v.protocol === 'socks') {
    settings.auth = 'password';
    if (coreMeta.type === 'xray') settings.udp = Boolean(v.socksUdp);
  } else if (v.protocol === 'shadowsocks') {
    settings.method = v.ssMethod || '2022-blake3-aes-128-gcm';
    settings.network = 'tcp,udp';
    if (v.ssMethod?.startsWith('2022-blake3-') && v.ssPassword) {
      settings.password = v.ssPassword;
    } else if (coreMeta.type === 'sing-box' && v.ssPassword) {
      settings.password = v.ssPassword;
    }
  }

  const tlsOnlyProto = ['hysteria2', 'tuic', 'anytls', 'naive'].includes(v.protocol || '');
  const plain = v.protocol === 'shadowsocks' || v.protocol === 'socks';
  const net = tlsOnlyProto || v.protocol === 'socks'
    ? (v.protocol === 'hysteria2' || v.protocol === 'tuic' ? 'udp' : 'tcp')
    : v.network || 'tcp';
  let sec: string = tlsOnlyProto ? 'tls' : plain ? 'none' : v.security || 'none';
  if (v.protocol === 'shadowsocks' && coreMeta.type === 'sing-box' && v.ssShadowtlsEnabled) {
    sec = 'shadowtls';
  }
  const streamSettings: Record<string, unknown> = {
    network: net,
    security: sec,
  };

  if (v.protocol === 'shadowsocks' && sec === 'shadowtls') {
    streamSettings.shadowtlsSettings = {
      version: 3,
      handshakeServer: v.ssShadowtlsHandshakeServer?.trim() || 'gateway.icloud.com',
      handshakePort: v.ssShadowtlsHandshakePort || 443,
      strictMode: v.ssShadowtlsStrictMode ?? true,
    };
  } else if (!plain) {
    if (!tlsOnlyProto) {
      if (net === 'ws') {
        streamSettings.wsSettings = {
          path: v.wsPath || '/',
          headers: v.wsHost ? { Host: v.wsHost } : {},
        };
      } else if (net === 'grpc') {
        streamSettings.grpcSettings = { serviceName: v.grpcServiceName || 'grpc' };
      } else if (net === 'xhttp') {
        streamSettings.xhttpSettings = { path: v.xhttpPath || '/' };
      } else if (net === 'httpupgrade') {
        streamSettings.httpupgradeSettings = {
          path: v.httpupgradePath || '/',
          host: v.httpupgradeHost || '',
        };
      }
    }

    if (sec === 'reality') {
      const sni = v.realityServerName || 'www.microsoft.com';
      streamSettings.realitySettings = {
        show: v.realityShow ?? false,
        dest: v.realityDest || `${sni}:443`,
        xver: 0,
        serverNames: [sni],
        privateKey: v.realityPrivateKey || '',
        publicKey: v.realityPublicKey || '',
        shortIds: v.realityShortIds?.length ? v.realityShortIds : [''],
        fingerprint: v.realityFingerprint || 'chrome',
        maxTimeDiff: v.realityMaxTimeDiff ?? 0,
        spiderX: v.realitySpiderX || '/',
      };
    } else if (sec === 'tls') {
      const useSelfSigned = coreMeta.type === 'sing-box' && Boolean(v.tlsSelfSigned);
      streamSettings.tlsSettings = {
        serverName: v.tlsServerName || '',
        ...(v.tlsInsecure ? { insecure: true } : {}),
        ...(useSelfSigned ? { selfSigned: true } : {}),
        certificates:
          !useSelfSigned && !v.tlsManagedCertificateId && v.tlsCertFile?.trim() && v.tlsKeyFile?.trim()
            ? [{ certificateFile: v.tlsCertFile.trim(), keyFile: v.tlsKeyFile.trim() }]
            : [],
      };
    }
  }

  if (sec === 'tls' && v.tlsManagedCertificateId) {
    (streamSettings.tlsSettings as Record<string, unknown>).managedCertificateId = v.tlsManagedCertificateId;
  }

  if (coreMeta.type === 'xray') {
    if ((v.protocol === 'vless' || v.protocol === 'trojan') && Array.isArray(v.fallbacks)) {
      const cleanFallbacks = v.fallbacks
        .filter((fb) => fb && String(fb.dest ?? '').trim() !== '')
        .map((fb) => {
          const rawDest = String(fb.dest ?? '').trim();
          const numPort = /^\d+$/.test(rawDest) ? Number(rawDest) : rawDest;
          const item: Record<string, unknown> = { dest: numPort };
          if (fb.name?.trim()) item.name = fb.name.trim();
          if (fb.alpn?.trim()) item.alpn = fb.alpn.trim();
          if (fb.path?.trim()) item.path = fb.path.trim();
          if (fb.xver && fb.xver > 0) item.xver = fb.xver;
          return item;
        });
      if (cleanFallbacks.length > 0) {
        settings.fallbacks = cleanFallbacks;
      }
    }

    const sockopt: Record<string, unknown> = {};
    if (v.sockoptAcceptProxyProtocol) sockopt.acceptProxyProtocol = true;
    if (v.sockoptTcpFastOpen) sockopt.tcpFastOpen = true;
    if (v.sockoptTcpMptcp) sockopt.tcpMptcp = true;
    if (v.sockoptTproxy && v.sockoptTproxy !== 'off') sockopt.tproxy = v.sockoptTproxy;
    if (v.sockoptMark && v.sockoptMark > 0) sockopt.mark = v.sockoptMark;
    if (v.sockoptTcpCongestion?.trim()) sockopt.tcpcongestion = v.sockoptTcpCongestion.trim();
    if (Object.keys(sockopt).length > 0) {
      streamSettings.sockopt = sockopt;
    }
  }

  return { settings, streamSettings };
}

function buildSniffingPayload(v: Partial<InboundFormValues>): Record<string, unknown> {
  const out: Record<string, unknown> = {
    enabled: v.sniffingEnabled ?? true,
    destOverride:
      Array.isArray(v.sniffingDestOverride) && v.sniffingDestOverride.length > 0
        ? v.sniffingDestOverride
        : ['http', 'tls', 'quic'],
  };
  if (v.sniffingRouteOnly) out.routeOnly = true;
  if (Array.isArray(v.sniffingDomainsExcluded) && v.sniffingDomainsExcluded.length > 0) {
    out.domainsExcluded = v.sniffingDomainsExcluded;
  }
  return out;
}

function extractFormFieldsFromPayloads(
  settings: Record<string, any>,
  stream: Record<string, any>,
  sniffing?: Record<string, any>,
): Partial<InboundFormValues> {
  const r = stream.realitySettings || {};
  const tls = stream.tlsSettings || {};
  const sock = stream.sockopt || {};
  const sniff = sniffing || {};
  const cert = (tls.certificates && tls.certificates[0]) || {};
  const rawFallbacks = Array.isArray(settings.fallbacks)
    ? settings.fallbacks.map((fb: Record<string, any>) => ({
        dest: fb.dest !== undefined && fb.dest !== null ? String(fb.dest) : '',
        name: fb.name || '',
        alpn: fb.alpn || '',
        path: fb.path || '',
        xver: typeof fb.xver === 'number' ? fb.xver : 0,
      }))
    : [];
  const st = stream.shadowtlsSettings || settings.shadowtls || {};
  const obfsObj = settings.obfs || {};
  const padScheme = Array.isArray(settings.paddingScheme)
    ? settings.paddingScheme.join('\n')
    : Array.isArray(settings.padding_scheme)
      ? settings.padding_scheme.join('\n')
      : typeof settings.paddingScheme === 'string'
        ? settings.paddingScheme
        : '';
  return {
    network: (stream.network || 'tcp').toLowerCase(),
    tsubasa: tsubasaSettings(settings),
    mieruProfile: ['iplc', 'balanced', 'stealth', 'custom'].includes(settings.profile)
      ? settings.profile
      : inferMieruProfile({
          network: (stream.network || 'tcp').toLowerCase() as TransportType,
          mieruMtu: settings.mtu,
          mieruMultiplexing: settings.multiplexing,
          mieruHandshakeMode: settings.handshakeMode,
          mieruTrafficPattern: settings.trafficPattern ? JSON.stringify(settings.trafficPattern) : '',
        }),
    mieruPortRange: settings.portRange || '',
    mieruMtu: settings.mtu,
    mieruMultiplexing: settings.multiplexing,
    mieruHandshakeMode: settings.handshakeMode,
    mieruLoggingLevel: settings.loggingLevel,
    mieruDualStack: settings.dualStack,
    mieruTrafficPattern: settings.trafficPattern ? JSON.stringify(settings.trafficPattern, null, 2) : '',
    mieruClientTrafficPattern: settings.clientTrafficPattern || '',
    security: stream.security || 'none',
    socksUdp: settings.udp === true,
    ssMethod: settings.method || 'chacha20-ietf-poly1305',
    ssPassword: settings.password || '',
    ssShadowtlsEnabled: (stream.security || '').toLowerCase() === 'shadowtls',
    ssShadowtlsHandshakeServer: st.handshakeServer || st.server || 'gateway.icloud.com',
    ssShadowtlsHandshakePort: st.handshakePort || st.server_port || 443,
    ssShadowtlsStrictMode: st.strictMode ?? st.strict_mode ?? true,
    hy2UpMbps: settings.upMbps ?? settings.up_mbps,
    hy2DownMbps: settings.downMbps ?? settings.down_mbps,
    hy2ObfsType: settings.obfsType || obfsObj.type || 'none',
    hy2ObfsPassword: settings.obfsPassword || obfsObj.password || '',
    hy2HopPorts: settings.hopPorts || '',
    hy2ManageHopPorts: Boolean(settings.manageHopPorts),
    hy2IgnoreClientBandwidth: Boolean(settings.ignoreClientBandwidth ?? settings.ignore_client_bandwidth),
    tuicCongestionControl: settings.congestionControl || settings.congestion_control || 'bbr',
    tuicUdpRelayMode: settings.udpRelayMode || settings.udp_relay_mode || 'native',
    tuicZeroRtt: Boolean(settings.zeroRttHandshake ?? settings.zero_rtt_handshake),
    tuicHeartbeat: settings.heartbeat || '',
    anytlsPaddingScheme: padScheme,
    vlessDecryption: settings.decryption || 'none',
    vlessEncryption: settings.encryption || 'none',
    wsPath: stream.wsSettings?.path,
    wsHost: stream.wsSettings?.headers?.Host,
    grpcServiceName: stream.grpcSettings?.serviceName,
    xhttpPath: stream.xhttpSettings?.path,
    httpupgradePath: stream.httpupgradeSettings?.path,
    httpupgradeHost: stream.httpupgradeSettings?.host,
    tlsServerName: tls.serverName ?? tls.server_name,
    tlsCertFile: cert.certificateFile ?? tls.certificatePath ?? tls.certificate_path,
    tlsKeyFile: cert.keyFile ?? tls.keyPath ?? tls.key_path,
    tlsManagedCertificateId: tls.managedCertificateId,
    tlsInsecure: Boolean(tls.insecure),
    tlsSelfSigned: Boolean(tls.selfSigned ?? tls.self_signed),
    realityDest: r.dest,
    realityServerName: r.serverNames?.[0] || r.serverName,
    realityPrivateKey: r.privateKey,
    realityPublicKey: r.publicKey,
    realityShortIds: r.shortIds || (r.shortId ? [r.shortId] : []),
    realityShow: r.show ?? false,
    realityFingerprint: r.fingerprint || 'chrome',
    realityMaxTimeDiff: r.maxTimeDiff ?? 0,
    realitySpiderX: r.spiderX || '/',
    sniffingEnabled: sniff.enabled ?? true,
    sniffingDestOverride: Array.isArray(sniff.destOverride) ? sniff.destOverride : ['http', 'tls', 'quic'],
    sniffingRouteOnly: Boolean(sniff.routeOnly),
    sniffingDomainsExcluded: Array.isArray(sniff.domainsExcluded) ? sniff.domainsExcluded : [],
    sockoptAcceptProxyProtocol: Boolean(sock.acceptProxyProtocol),
    sockoptTcpFastOpen: Boolean(sock.tcpFastOpen),
    sockoptTcpMptcp: Boolean(sock.tcpMptcp),
    sockoptTproxy: sock.tproxy || 'off',
    sockoptMark: typeof sock.mark === 'number' ? sock.mark : 0,
    sockoptTcpCongestion: sock.tcpcongestion || '',
    fallbacks: rawFallbacks,
  };
}

export default function InboundsPage() {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();

  const [keyword, setKeyword] = useState('');
  const [protocolFilter, setProtocolFilter] = useState<string>('all');
  const [sortMode, setSortMode] = useState<'custom' | 'id' | 'remark' | 'port' | 'protocol'>('custom');
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<InboundItem | null>(null);
  const [configMode, setConfigMode] = useState<'form' | 'json'>('form');
  const [vlessEncExpanded, setVlessEncExpanded] = useState(false);
  const [hostDrawerInbound, setHostDrawerInbound] = useState<InboundItem | null>(null);
  const [realityWatchInbound, setRealityWatchInbound] = useState<InboundItem | null>(null);
  const [cloneMoveState, setCloneMoveState] = useState<{ mode: 'clone' | 'move'; inbound: InboundItem } | null>(null);
  const [cloneMoveForm] = Form.useForm<{
    targetNodeId: number;
    port: number;
    remark: string;
    copyClients: boolean;
    copyHosts: boolean;
  }>();
  const [form] = Form.useForm<InboundFormValues>();

  const watchedNodeId = Form.useWatch('nodeId', form);
  const watchedCoreType = Form.useWatch('coreType', form);
  const protocol = Form.useWatch('protocol', form) ?? 'vless';
  const network = Form.useWatch('network', form) ?? 'tcp';
  const security = Form.useWatch('security', form) ?? 'reality';
  const ssMethod = Form.useWatch('ssMethod', form);
  const hy2ObfsType = Form.useWatch('hy2ObfsType', form);
  const hy2ManageHopPorts = Form.useWatch('hy2ManageHopPorts', form);
  const ssShadowtlsEnabled = Form.useWatch('ssShadowtlsEnabled', form);
  const tlsSelfSigned = Form.useWatch('tlsSelfSigned', form);
  const tlsManagedCertificateId = Form.useWatch('tlsManagedCertificateId', form);
  const inboundEnabled = Form.useWatch('enable', form);

  const filterNode = useMemo(() => {
    const raw = Number(searchParams.get('node') || '0');
    return Number.isInteger(raw) && raw > 0 ? raw : 0;
  }, [searchParams]);

  const filterCore = useMemo(() => {
    return (searchParams.get('core') || '').trim() || 'all';
  }, [searchParams]);

  const updateFilters = (patch: { nodeId?: number; core?: string }) => {
    const next = new URLSearchParams(searchParams);
    if (patch.nodeId !== undefined) {
      if (patch.nodeId > 0) next.set('node', String(patch.nodeId));
      else next.delete('node');
    }
    if (patch.core !== undefined) {
      if (patch.core && patch.core !== 'all') next.set('core', patch.core);
      else next.delete('core');
    }
    setSearchParams(next);
  };

  const { data: nodes = [] } = useQuery({
    queryKey: ['nodes'],
    queryFn: () => apiRequest<NodeItem[]>('/api/nodes'),
  });

  const { data: managedCertificates = [] } = useQuery({
    queryKey: ['certificates'],
    queryFn: () => apiRequest<ManagedCertificate[]>('/api/certificates'),
  });

  const { data: inbounds = [], isLoading } = useQuery({
    queryKey: ['inbounds'],
    queryFn: () => apiRequest<InboundItem[]>('/api/inbounds'),
    refetchInterval: 5000,
  });

  const readyNodes = useMemo(
    () => nodes.filter((n) => getInstalledCores(n).length > 0),
    [nodes],
  );

  const knownCoreTypes = useMemo(() => getKnownCoreTypes(nodes, inbounds), [nodes, inbounds]);

  const selectableNodes = useMemo(() => {
    if (!editing) return readyNodes;
    if (readyNodes.some((n) => n.id === editing.nodeId)) return readyNodes;
    const fallbackNode = nodes.find((n) => n.id === editing.nodeId);
    return fallbackNode ? [fallbackNode, ...readyNodes] : readyNodes;
  }, [readyNodes, nodes, editing]);

  const selectedNode = useMemo(
    () => nodes.find((n) => n.id === watchedNodeId) ?? null,
    [nodes, watchedNodeId],
  );

  const availableCoresForNode = useMemo<NodeCore[]>(() => {
    const installed = getInstalledCores(selectedNode);
    if (editing && editing.nodeId === watchedNodeId && !installed.some((c) => c.coreType === editing.coreType)) {
      return [
        ...installed,
        {
          id: 0,
          nodeId: editing.nodeId,
          coreType: editing.coreType,
          installed: false,
          installedVersion: '',
          desiredVersion: '',
          state: 'uninstalled',
          errorMsg: '',
          progressPct: 0,
          configHash: '',
        },
      ];
    }
    return installed;
  }, [selectedNode, editing, watchedNodeId]);

  const activeCoreType: CoreType =
    watchedCoreType || availableCoresForNode[0]?.coreType || editing?.coreType || 'xray';
  const currentCoreSlot = availableCoresForNode.find((c) => c.coreType === activeCoreType);
  const tsubasaGen = tsubasaGeneration(currentCoreSlot?.installedVersion);
  const coreMeta = useMemo(() => getCoreDescriptor(activeCoreType), [activeCoreType]);
  const supportsStructured = coreMeta.features.structuredProtocols.includes(protocol);
  const protocolMeta = coreMeta.protocols.find((p) => p.value === protocol);
  const effectiveMode: 'form' | 'json' = supportsStructured ? configMode : 'json';

  const protocolOptions = useMemo(() => {
    const base = coreMeta.protocols.map((p) => ({ label: p.label, value: p.value }));
    if (protocol && !base.some((p) => p.value === protocol)) {
      base.push({ label: formatProtocolLabel(protocol), value: protocol });
    }
    return base;
  }, [coreMeta, protocol]);

  const protocolFilterOptions = useMemo(() => {
    const set = new Set<string>(['hysteria2', 'tuic', 'anytls', 'vless', 'trojan', 'vmess', 'shadowsocks', 'socks', 'naive', 'mieru', 'tsubasa']);
    for (const ib of inbounds) {
      if (ib.protocol) set.add(ib.protocol);
    }
    return [
      { label: tx('全部协议', 'All Protocols'), value: 'all' },
      ...Array.from(set).map((p) => ({ label: formatProtocolLabel(p), value: p })),
    ];
  }, [inbounds, tx]);

  const inboundCountByNode = useMemo(() => {
    const counts = new Map<number, number>();
    for (const ib of inbounds) {
      counts.set(ib.nodeId, (counts.get(ib.nodeId) ?? 0) + 1);
    }
    return counts;
  }, [inbounds]);

  const nodeFilterOptions = useMemo<NodeFilterOption[]>(() => {
    const opts: NodeFilterOption[] = [
      {
        value: 0,
        label: tx(`全部节点 (${inbounds.length})`, `All Nodes (${inbounds.length})`),
        searchText: '全部节点 all nodes',
        online: true,
        isAll: true,
        count: inbounds.length,
      },
      ...nodes.map((n) => ({
        value: n.id,
        label: n.name,
        searchText: `${n.name} ${n.publicHost || ''} ${n.publicIpv4 || ''} ${n.remark || ''}`.toLowerCase(),
        online: n.online,
        host: n.publicHost || n.publicIpv4 || '',
        isAll: false,
        count: inboundCountByNode.get(n.id) ?? 0,
      })),
    ];
    if (filterNode > 0 && !nodes.some((n) => n.id === filterNode)) {
      opts.push({
        value: filterNode,
        label: tx(`节点 #${filterNode}`, `Node #${filterNode}`),
        searchText: String(filterNode),
        online: false,
        isAll: false,
        count: inboundCountByNode.get(filterNode) ?? 0,
      });
    }
    return opts;
  }, [nodes, inbounds.length, inboundCountByNode, filterNode, tx]);

  const { data: realityWatches = {} } = useQuery({
    queryKey: ['reality-watches'],
    queryFn: () => apiRequest<Record<string, RealityWatchView>>('/api/reality-watches'),
    refetchInterval: 60_000,
  });

  const filtered = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    const list = inbounds.filter((ib) => {
      if (filterNode !== 0 && ib.nodeId !== filterNode) return false;
      if (filterCore !== 'all' && ib.coreType !== filterCore) return false;
      if (protocolFilter !== 'all' && ib.protocol !== protocolFilter) return false;
      if (!q) return true;
      return (
        ib.remark.toLowerCase().includes(q) ||
        (ib.nodeName || '').toLowerCase().includes(q) ||
        ib.coreType.toLowerCase().includes(q) ||
        formatInboundPort(ib).includes(q) ||
        ib.protocol.toLowerCase().includes(q)
      );
    });
    if (sortMode === 'custom') return list;
    const sorted = [...list];
    sorted.sort((a, b) => {
      if (sortMode === 'id') return a.id - b.id;
      if (sortMode === 'remark') return a.remark.localeCompare(b.remark);
      if (sortMode === 'port') return a.port - b.port;
      if (sortMode === 'protocol') return a.protocol.localeCompare(b.protocol);
      return 0;
    });
    return sorted;
  }, [inbounds, filterNode, filterCore, protocolFilter, keyword, sortMode]);

  const fillRealityKeys = async () => {
    try {
      const pairs = await Promise.all(
        Array.from({ length: 4 }, () =>
          apiRequest<{ privateKey: string; publicKey: string; shortId: string }>('/api/xray/reality-keys', {
            method: 'POST',
          }),
        ),
      );
      const kp = pairs[0];
      form.setFieldsValue({
        realityPrivateKey: kp.privateKey,
        realityPublicKey: kp.publicKey,
        realityShortIds: pairs.map((pair) => pair.shortId),
      });
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('生成密钥失败', 'Failed to generate keys'));
    }
  };

  const fillVlessEncryption = async () => {
    try {
      const keys = await apiRequest<{ decryption: string; encryption: string }>('/api/xray/vless-encryption', {
        method: 'POST',
      });
      form.setFieldsValue({ vlessDecryption: keys.decryption, vlessEncryption: keys.encryption });
      setVlessEncExpanded(true);
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('生成 VLESS 加密参数失败', 'Failed to generate VLESS encryption parameters'));
    }
  };

  const fillSS2022Password = async () => {
    const method = form.getFieldValue('ssMethod');
    if (!method?.startsWith('2022-blake3-')) return;
    try {
      const result = await apiRequest<{ password: string }>('/api/xray/shadowsocks-2022-key', {
        method: 'POST',
        body: JSON.stringify({ method }),
      });
      if (form.getFieldValue('ssMethod') === method) form.setFieldsValue({ ssPassword: result.password });
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('生成密钥失败', 'Failed to generate key'));
    }
  };

  const mieruPeersForNode = (nodeId: number, excludeInboundId = editing?.id) =>
    inbounds.filter(
      (ib) => ib.nodeId === nodeId && ib.coreType === 'mita' && ib.protocol === 'mieru' && ib.id !== excludeInboundId,
    );

  const applyMieruProfile = (
    profile: MieruProfile,
    nodeId = Number(form.getFieldValue('nodeId') || 0),
    excludeInboundId = editing?.id,
  ) => {
    if (profile === 'custom') {
      form.setFieldsValue({ mieruProfile: 'custom' });
      return;
    }
    let seed: number | undefined;
    try {
      const currentPattern = JSON.parse(form.getFieldValue('mieruTrafficPattern') || '{}');
      if (Number.isInteger(currentPattern.seed)) seed = Number(currentPattern.seed);
    } catch {
      // Generate a new seed when the current pattern is custom or malformed.
    }
    const matchingPeer = mieruPeersForNode(nodeId, excludeInboundId).find(
      (ib) => mieruProfileForInbound(ib) === profile || mieruTrafficPresetForInbound(ib) === profile,
    );
    if (seed === undefined && matchingPeer) {
      const pattern = mieruTrafficPatternForInbound(matchingPeer) as { seed?: number } | undefined;
      if (Number.isInteger(pattern?.seed)) seed = Number(pattern?.seed);
    }
    seed ??= randomMieruSeed();
    form.setFieldsValue({
      mieruProfile: profile,
      network: 'tcp',
      mieruMtu: 1400,
      mieruMultiplexing: 'MULTIPLEXING_OFF',
      mieruHandshakeMode: 'HANDSHAKE_NO_WAIT',
      mieruTrafficPattern:
        profile === 'iplc' ? '' : JSON.stringify(mieruTrafficPattern(profile, seed), null, 2),
    });
  };

  const syncMieruDefaultsFromNode = (nodeId: number, excludeInboundId = editing?.id) => {
    const peers = mieruPeersForNode(nodeId, excludeInboundId);
    if (peers.length === 0) {
      applyMieruProfile('balanced', nodeId, excludeInboundId);
      return;
    }
    const peer = peers[0];
    let settings: Record<string, any> = {};
    let stream: Record<string, any> = {};
    try {
      settings = JSON.parse(peer.settings || '{}');
      stream = JSON.parse(peer.streamSettings || '{}');
    } catch {
      // Keep malformed legacy settings in custom mode for manual correction.
    }
    const fields = extractFormFieldsFromPayloads(settings, stream);
    form.setFieldsValue({
      mieruProfile: mieruProfileForInbound(peer),
      network: fields.network || 'tcp',
      mieruMtu: fields.mieruMtu,
      mieruMultiplexing: fields.mieruMultiplexing,
      mieruHandshakeMode: fields.mieruHandshakeMode,
      mieruLoggingLevel: fields.mieruLoggingLevel,
      mieruDualStack: fields.mieruDualStack,
      mieruTrafficPattern: fields.mieruTrafficPattern,
    });
  };

  const handleMieruFormValuesChange = (changed: Partial<InboundFormValues>) => {
    if (form.getFieldValue('protocol') !== 'mieru') return;
    if (
      ['network', 'mieruMtu', 'mieruMultiplexing', 'mieruHandshakeMode', 'mieruTrafficPattern']
        .some((key) => Object.prototype.hasOwnProperty.call(changed, key))
    ) {
      form.setFieldsValue({ mieruProfile: inferMieruProfile(form.getFieldsValue()) });
    }
  };

  const handleCoreChange = (nextCoreType: CoreType) => {
    const nextMeta = getCoreDescriptor(nextCoreType);
    const curProto = form.getFieldValue('protocol');
    const curNet = form.getFieldValue('network');
    const curSec = form.getFieldValue('security');

    const nextProto = nextMeta.protocols.some((p) => p.value === curProto)
      ? curProto
      : nextMeta.protocols[0]?.value ?? 'vless';
    const nextNet = nextMeta.transports.some((t) => t.value === curNet)
      ? curNet
      : nextMeta.transports[0]?.value ?? 'tcp';
    const tlsOnly = ['hysteria2', 'tuic', 'anytls', 'naive'].includes(nextProto);
    const nextSec = tlsOnly
      ? 'tls'
      : nextMeta.securities.some((s) => s.value === curSec)
        ? curSec
        : nextMeta.securities[0]?.value ?? 'none';

    form.setFieldsValue({
      coreType: nextCoreType,
      protocol: nextProto,
      network: nextNet as TransportType,
      security: nextSec as SecurityType,
      ...(nextCoreType === 'tsubasa' && !editing && !form.isFieldTouched('port') ? { port: 15300 } : {}),
      ...(nextCoreType === 'sing-box' && !form.getFieldValue('listen') ? { listen: '::' } : {}),
    });

    if (nextProto === 'mieru') syncMieruDefaultsFromNode(Number(form.getFieldValue('nodeId') || 0));

    if (!nextMeta.features.structuredProtocols.includes(nextProto)) {
      setConfigMode('json');
    } else {
      setConfigMode('form');
    }
  };

  const handleNodeChange = (nextNodeId: number) => {
    const nextNode = nodes.find((n) => n.id === nextNodeId);
    const nextCores = getInstalledCores(nextNode);
    const curCore = form.getFieldValue('coreType');
    if (nextCores.length > 0 && !nextCores.some((c) => c.coreType === curCore)) {
      handleCoreChange(nextCores[0].coreType);
    } else if (form.getFieldValue('protocol') === 'mieru') {
      syncMieruDefaultsFromNode(nextNodeId);
    }
  };

  const handleProtocolChange = (nextProto: ProtocolType) => {
    if (nextProto === 'mieru') {
      syncMieruDefaultsFromNode(Number(form.getFieldValue('nodeId') || 0));
    }
    if (!coreMeta.features.structuredProtocols.includes(nextProto)) {
      const { settings, streamSettings } = buildStructuredPayloads(form.getFieldsValue(), coreMeta, tsubasaGen);
      form.setFieldsValue({
        rawSettingsJson: form.getFieldValue('rawSettingsJson') || JSON.stringify(settings, null, 2),
        rawStreamSettingsJson:
          form.getFieldValue('rawStreamSettingsJson') || JSON.stringify(streamSettings, null, 2),
      });
      setConfigMode('json');
      return;
    }
    setConfigMode('form');
    if (nextProto === 'socks') {
      form.setFieldsValue({ network: 'tcp', security: 'none' });
    } else if (['hysteria2', 'tuic', 'anytls', 'naive'].includes(nextProto)) {
      form.setFieldsValue({
        security: 'tls',
        ...(nextProto === 'hysteria2' && !form.getFieldValue('hy2ObfsType') ? { hy2ObfsType: 'none' } : {}),
        ...(nextProto === 'tuic' && !form.getFieldValue('tuicCongestionControl')
          ? { tuicCongestionControl: 'bbr', tuicUdpRelayMode: 'native' }
          : {}),
      });
    } else if (nextProto !== 'shadowsocks') {
      const curSec = form.getFieldValue('security');
      if (nextProto === 'vmess' && curSec === 'reality') {
        form.setFieldsValue({ security: 'tls' });
      }
      if (curSec === 'reality' && coreMeta.features.realityKeyGen && !form.getFieldValue('realityPrivateKey')) {
        void fillRealityKeys();
      }
    }
  };

  const handleSecurityChange = (nextSec: SecurityType) => {
    if (nextSec === 'reality' && coreMeta.features.realityKeyGen && !form.getFieldValue('realityPrivateKey')) {
      void fillRealityKeys();
    }
  };

  const handleConfigModeChange = (nextMode: 'form' | 'json') => {
    if (nextMode === effectiveMode) return;
    if (nextMode === 'json') {
      const { settings, streamSettings } = buildStructuredPayloads(form.getFieldsValue(), coreMeta, tsubasaGen);
      form.setFieldsValue({
        rawSettingsJson: JSON.stringify(settings, null, 2),
        rawStreamSettingsJson: JSON.stringify(streamSettings, null, 2),
      });
      setConfigMode('json');
      return;
    }
    try {
      const settingsObj = JSON.parse(form.getFieldValue('rawSettingsJson') || '{}');
      const streamObj = JSON.parse(form.getFieldValue('rawStreamSettingsJson') || '{}');
      form.setFieldsValue(extractFormFieldsFromPayloads(settingsObj, streamObj));
      setConfigMode('form');
    } catch {
      message.error(tx('当前 JSON 格式无效，请先修正语法再切换回可视化表单', 'Invalid JSON format; fix syntax before switching back to form mode'));
    }
  };

  const saveMutation = useMutation({
    mutationFn: async (v: InboundFormValues) => {
      const resolvedCore = v.coreType || activeCoreType;
      const meta = getCoreDescriptor(resolvedCore);
      if (v.tlsManagedCertificateId) {
        const managed = managedCertificates.find((certificate) => certificate.id === v.tlsManagedCertificateId);
        if (!managed || managed.status !== 'active' || !managed.nodePaths[String(v.nodeId)]) {
          throw new Error(tx('所选 ACME 证书尚未有效下发到当前节点', 'Selected ACME certificate is not active on this node'));
        }
        if (resolvedCore === 'sing-box' && v.tlsSelfSigned) {
          throw new Error(tx('托管证书与 sing-box 自签证书不能同时启用', 'Managed certificates cannot be combined with sing-box self-signed certificates'));
        }
      }
      let settings: Record<string, unknown>;
      let streamSettings: Record<string, unknown>;

      if (effectiveMode === 'json') {
        try {
          settings = JSON.parse(v.rawSettingsJson || '{}');
          streamSettings = JSON.parse(v.rawStreamSettingsJson || '{}');
        } catch {
          throw new Error(tx('Settings 或 StreamSettings JSON 格式无效', 'Invalid Settings or StreamSettings JSON'));
        }
      } else {
        const built = buildStructuredPayloads(v, meta, tsubasaGen);
        settings = built.settings;
        streamSettings = built.streamSettings;
      }

      const payload = {
        nodeId: v.nodeId,
        coreType: resolvedCore,
        remark: v.remark,
        enable: v.enable,
        listen: v.listen || '0.0.0.0',
        connectIpFamily: v.connectIpFamily || 'ipv4',
        port: v.port,
        protocol: v.protocol,
        settings,
        streamSettings,
        ...(resolvedCore === 'xray' && effectiveMode === 'form' ? { sniffing: buildSniffingPayload(v) } : {}),
      };

      if (editing) {
        return apiRequest<InboundItem>(`/api/inbounds/${editing.id}`, { method: 'PUT', body: JSON.stringify(payload) });
      }
      return apiRequest<InboundItem>('/api/inbounds', { method: 'POST', body: JSON.stringify(payload) });
    },
    onSuccess: (result) => {
      setModalOpen(false);
      setEditing(null);
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['nodes'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      showInboundSyncResult(
        result,
        editing ? tx('入站已更新并同步至节点', 'Inbound updated and synced') : tx('入站已创建并同步至节点', 'Inbound created and synced'),
        tx('入站已保存，但节点配置尚未全部生效；离线节点重新上线后会自动同步', 'Inbound saved, but sync is pending on some nodes; offline nodes will sync when online'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: number) => apiRequest<ConfigSyncResult>(`/api/inbounds/${id}`, { method: 'DELETE' }),
    onSuccess: (result) => {
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['clients'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      showInboundSyncResult(
        result,
        tx('入站已删除并同步至节点', 'Inbound deleted and synced'),
        tx('入站已从主控删除，但部分节点可能仍运行旧配置；请确认同步状态', 'Inbound deleted from master, but some nodes may still run old config; verify sync status'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const connectIPFamilyMutation = useMutation({
    mutationFn: ({ id, family }: { id: number; family: ConnectIPFamily }) =>
      apiRequest<InboundItem>(`/api/inbounds/${id}/connect-ip-family`, {
        method: 'PATCH',
        body: JSON.stringify({ connectIpFamily: family }),
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['clients'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const toggleEnableMutation = useMutation({
    mutationFn: (ib: InboundItem) => {
      let settings: Record<string, unknown> = {};
      let streamSettings: Record<string, unknown> = {};
      try {
        settings = JSON.parse(ib.settings || '{}');
        streamSettings = JSON.parse(ib.streamSettings || '{}');
      } catch {
        // ignore malformed json
      }
      return apiRequest<InboundItem>(`/api/inbounds/${ib.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          nodeId: ib.nodeId,
          coreType: ib.coreType,
          remark: ib.remark,
          enable: !ib.enable,
          listen: ib.listen || '0.0.0.0',
          connectIpFamily: ib.connectIpFamily || 'ipv4',
          port: ib.port,
          protocol: ib.protocol,
          settings,
          streamSettings,
        }),
      });
    },
    onSuccess: (result) => {
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['nodes'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      showInboundSyncResult(
        result,
        result.enable ? tx('入站已启用并同步至节点', 'Inbound enabled and synced') : tx('入站已停用并同步至节点', 'Inbound disabled and synced'),
        tx('入站状态已更新，但部分节点尚未同步；离线节点上线后会自动同步', 'Inbound state updated, but sync is pending on some nodes; offline nodes will sync when online'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const reorderMutation = useMutation({
    mutationFn: (orderedIds: number[]) =>
      apiRequest('/api/inbounds/reorder', {
        method: 'PUT',
        body: JSON.stringify({ orderedIds }),
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['inbounds'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const cloneMoveMutation = useMutation({
    mutationFn: (values: { targetNodeId: number; port: number; remark: string; copyClients: boolean; copyHosts: boolean }) => {
      if (!cloneMoveState) throw new Error('no inbound selected');
      const { mode, inbound } = cloneMoveState;
      if (mode === 'clone') {
        return apiRequest<InboundItem>(`/api/inbounds/${inbound.id}/clone`, {
          method: 'POST',
          body: JSON.stringify(values),
        });
      }
      return apiRequest<InboundItem>(`/api/inbounds/${inbound.id}/move`, {
        method: 'POST',
        body: JSON.stringify({
          targetNodeId: values.targetNodeId,
          port: values.port,
          remark: values.remark,
        }),
      });
    },
    onSuccess: (result) => {
      const wasClone = cloneMoveState?.mode === 'clone';
      setCloneMoveState(null);
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['clients'] });
      qc.invalidateQueries({ queryKey: ['nodes'] });
      showInboundSyncResult(
        result,
        wasClone ? tx('入站已克隆至目标节点并同步', 'Inbound cloned and synced') : tx('入站已迁移至目标节点并同步', 'Inbound migrated and synced'),
        wasClone
          ? tx('入站已克隆，但部分节点尚未同步', 'Inbound cloned, sync pending')
          : tx('入站已迁移，但部分节点尚未同步', 'Inbound migrated, sync pending'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const moveInboundRow = (id: number, delta: number) => {
    const idx = filtered.findIndex((ib) => ib.id === id);
    if (idx < 0) return;
    const nextIdx = idx + delta;
    if (nextIdx < 0 || nextIdx >= filtered.length) return;
    const ids = filtered.map((ib) => ib.id);
    const [moved] = ids.splice(idx, 1);
    ids.splice(nextIdx, 0, moved);
    reorderMutation.mutate(ids);
  };

  const hasTsubasaInbound = (nodeId: number, excludeId?: number) =>
    inbounds.some((ib) => ib.nodeId === nodeId && ib.coreType === 'tsubasa' && ib.id !== excludeId);

  const cloneMoveTargets = (mode: 'clone' | 'move', ib: InboundItem) =>
    nodes.filter(
      (n) =>
        n.cores?.some((c) => c.coreType === ib.coreType && c.installed) &&
        (ib.coreType !== 'tsubasa' || !hasTsubasaInbound(n.id)) &&
        (mode === 'clone' || n.id !== ib.nodeId),
    );
  const openCloneMove = (mode: 'clone' | 'move', ib: InboundItem) => {
    const compatibleNodes = cloneMoveTargets(mode, ib);
    if (ib.coreType === 'tsubasa' && !compatibleNodes.length) {
      message.warning(tx('没有已安装 Tsubasa 且尚未配置该入站的目标节点', 'No target node has Tsubasa installed without an existing Tsubasa inbound.'));
      return;
    }
    const defaultTarget = compatibleNodes[0]?.id ?? ib.nodeId;
    setCloneMoveState({ mode, inbound: ib });
    cloneMoveForm.setFieldsValue({
      targetNodeId: defaultTarget,
      port: mode === 'clone' && defaultTarget === ib.nodeId ? Math.min(65535, ib.port + 1) : ib.port,
      remark: mode === 'clone' ? `${ib.remark}-copy` : ib.remark,
      copyClients: true,
      copyHosts: true,
    });
  };

  const hasActiveFilters =
    filterNode !== 0 || filterCore !== 'all' || protocolFilter !== 'all' || keyword.trim().length > 0;

  const openCreate = async () => {
    setEditing(null);
    setConfigMode('form');
    setVlessEncExpanded(false);
    form.resetFields();

    const defaultNode =
      (filterNode > 0 ? readyNodes.find((n) => n.id === filterNode) : undefined) ?? readyNodes[0];
    const nodeCores = getInstalledCores(defaultNode);
    const defaultCore =
      (filterCore !== 'all' ? nodeCores.find((c) => c.coreType === filterCore)?.coreType : undefined) ??
      nodeCores[0]?.coreType ??
      'xray';

    const meta = getCoreDescriptor(defaultCore);
    const defaultProto = meta.protocols[0]?.value ?? 'vless';
    const defaultNet = (meta.transports[0]?.value ?? 'tcp') as TransportType;
    const tlsOnlyDefault = ['hysteria2', 'tuic', 'anytls', 'naive'].includes(defaultProto);
    const defaultSec = (tlsOnlyDefault
      ? 'tls'
      : meta.securities.some((s) => s.value === 'reality')
        ? 'reality'
        : meta.securities[0]?.value ?? 'none') as SecurityType;

    if (!meta.features.structuredProtocols.includes(defaultProto)) {
      setConfigMode('json');
    }

    form.setFieldsValue({
      nodeId: defaultNode?.id,
      coreType: defaultCore,
      protocol: defaultProto,
      listen: defaultCore === 'sing-box' ? '::' : '0.0.0.0',
      connectIpFamily: 'ipv4',
      port: defaultCore === 'tsubasa' ? 15300 : Math.floor(10000 + Math.random() * 45000),
      enable: true,
      network: defaultNet,
      security: defaultSec,
      tsubasa: tsubasaSettings(),
      hy2ObfsType: 'none',
      tuicCongestionControl: 'bbr',
      tuicUdpRelayMode: 'native',
      ssShadowtlsHandshakeServer: 'gateway.icloud.com',
      ssShadowtlsHandshakePort: 443,
      ssShadowtlsStrictMode: true,
      realityDest: 'www.microsoft.com:443',
      realityServerName: 'www.microsoft.com',
      realityShow: false,
      realityFingerprint: 'chrome',
      realityMaxTimeDiff: 0,
      realitySpiderX: '/',
      vlessDecryption: 'none',
      vlessEncryption: 'none',
      sniffingEnabled: true,
      sniffingDestOverride: ['http', 'tls', 'quic'],
      sniffingRouteOnly: false,
      sniffingDomainsExcluded: [],
      sockoptAcceptProxyProtocol: false,
      sockoptTcpFastOpen: false,
      sockoptTcpMptcp: false,
      sockoptTproxy: 'off',
      sockoptMark: 0,
      sockoptTcpCongestion: '',
      fallbacks: [],
      ssMethod: defaultCore === 'sing-box' ? '2022-blake3-aes-128-gcm' : 'chacha20-ietf-poly1305',
      rawSettingsJson: '{}',
      rawStreamSettingsJson: JSON.stringify({ network: defaultNet, security: defaultSec }, null, 2),
    });
    if (defaultProto === 'mieru') syncMieruDefaultsFromNode(Number(defaultNode?.id || 0), 0);
    setModalOpen(true);
    if (defaultSec === 'reality' && meta.features.realityKeyGen) {
      await fillRealityKeys();
    }
  };

  const openEdit = (ib: InboundItem) => {
    setEditing(ib);
    form.resetFields();
    let stream: Record<string, any> = {};
    let settings: Record<string, any> = {};
    let sniffingObj: Record<string, any> = {};
    try {
      stream = JSON.parse(ib.streamSettings || '{}');
      settings = JSON.parse(ib.settings || '{}');
      sniffingObj = JSON.parse(ib.sniffing || '{}');
    } catch {
      // ignore malformed historical json
    }

    const meta = getCoreDescriptor(ib.coreType);
    const structured = meta.features.structuredProtocols.includes(ib.protocol);
    setConfigMode(structured ? 'form' : 'json');
    const extracted = extractFormFieldsFromPayloads(settings, stream, sniffingObj);
    setVlessEncExpanded(
      Boolean(
        (extracted.vlessDecryption && extracted.vlessDecryption !== 'none') ||
          (extracted.vlessEncryption && extracted.vlessEncryption !== 'none'),
      ),
    );

    form.setFieldsValue({
      nodeId: ib.nodeId,
      coreType: ib.coreType,
      remark: ib.remark,
      protocol: ib.protocol,
      listen: ib.listen,
      connectIpFamily: ib.connectIpFamily || 'ipv4',
      port: ib.port,
      enable: ib.enable,
      ...extracted,
      rawSettingsJson: JSON.stringify(settings, null, 2),
      rawStreamSettingsJson: JSON.stringify(stream, null, 2),
    });
    setModalOpen(true);
  };

  const formatRawJsonFields = () => {
    try {
      const s = JSON.parse(form.getFieldValue('rawSettingsJson') || '{}');
      const st = JSON.parse(form.getFieldValue('rawStreamSettingsJson') || '{}');
      form.setFieldsValue({
        rawSettingsJson: JSON.stringify(s, null, 2),
        rawStreamSettingsJson: JSON.stringify(st, null, 2),
      });
    } catch {
      message.error(tx('JSON 语法有误，无法格式化', 'Invalid JSON syntax; cannot format'));
    }
  };

  const duplicateTsubasa = activeCoreType === 'tsubasa' && hasTsubasaInbound(watchedNodeId, editing?.id);

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('入站列表', 'Inbounds')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx('跨节点集中编排多内核入站配置，变更自动同步至在线 Agent', 'Orchestrate multi-core inbound configs across nodes with automatic Agent sync')}
          </Typography.Text>
        </div>

        <div className="mcui-filter-bar">
          <Select<number, NodeFilterOption>
            showSearch
            allowClear
            value={filterNode}
            onChange={(val) => updateFilters({ nodeId: val ?? 0 })}
            onClear={() => updateFilters({ nodeId: 0 })}
            suffixIcon={<ClusterOutlined />}
            placeholder={tx('筛选所属节点', 'Filter by node')}
            style={{ minWidth: 215, maxWidth: 280 }}
            filterOption={(input, option) =>
              (option?.searchText ?? '').includes(input.trim().toLowerCase())
            }
            options={nodeFilterOptions}
            optionRender={(option) => {
              const data = option.data;
              return (
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10 }}>
                  <Space size={8} style={{ minWidth: 0 }}>
                    {!data.isAll && (
                      <span className={`mcui-dot ${data.online ? 'mcui-dot-online' : 'mcui-dot-offline'}`} />
                    )}
                    <span style={{ fontWeight: data.isAll ? 600 : 500 }}>{data.label}</span>
                    {data.host && (
                      <Typography.Text type="secondary" className="mono" style={{ fontSize: 11.5 }}>
                        {data.host}
                      </Typography.Text>
                    )}
                  </Space>
                  <Tag style={{ marginInlineEnd: 0 }}>{data.count}</Tag>
                </div>
              );
            }}
          />

          <Select
            value={filterCore}
            onChange={(val) => updateFilters({ core: val })}
            style={{ width: 132 }}
            options={[
              { label: tx('全部内核', 'All Cores'), value: 'all' },
              ...knownCoreTypes.map((ct) => ({
                label: getCoreDescriptor(ct).name,
                value: ct,
              })),
            ]}
          />

          <Select
            value={protocolFilter}
            onChange={setProtocolFilter}
            style={{ width: 132 }}
            options={protocolFilterOptions}
          />

          <Select
            value={sortMode}
            onChange={(val) => setSortMode(val as typeof sortMode)}
            style={{ width: 132 }}
            options={[
              { label: tx('自定义排序', 'Custom Order'), value: 'custom' },
              { label: tx('按 ID 排序', 'Sort by ID'), value: 'id' },
              { label: tx('按备注排序', 'Sort by Remark'), value: 'remark' },
              { label: tx('按端口排序', 'Sort by Port'), value: 'port' },
              { label: tx('按协议排序', 'Sort by Protocol'), value: 'protocol' },
            ]}
          />

          <Input
            allowClear
            autoComplete="off"
            prefix={<SearchOutlined />}
            placeholder={tx('搜索备注 / 端口', 'Search remark / port')}
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            style={{ flex: '1 1 168px', minWidth: 150, maxWidth: 220 }}
          />

          {hasActiveFilters && (
            <Button
              onClick={() => {
                updateFilters({ nodeId: 0, core: 'all' });
                setProtocolFilter('all');
                setKeyword('');
              }}
            >
              {tx('重置筛选', 'Reset Filters')}
            </Button>
          )}

          <Button type="primary" icon={<PlusOutlined />} disabled={readyNodes.length === 0} onClick={openCreate}>
            {tx('新建入站', 'Add Inbound')}
          </Button>
        </div>
      </div>

      {readyNodes.length === 0 && (
        <Alert
          type="warning"
          showIcon
          title={tx(
            '尚无已安装任何代理内核的节点。请先在「节点与内核」页面点击节点并安装代理内核，安装完成后即可创建入站。',
            'No nodes have a proxy core installed yet. Open a node on the Nodes page and install a core before creating inbounds.',
          )}
          action={
            <Button size="small" type="link" onClick={() => navigate('/nodes')}>
              {tx('前往节点管理', 'Go to Nodes')}
            </Button>
          }
        />
      )}

      <Card className="mcui-card" size="small">
        <Table
          rowKey="id"
          size="small"
          loading={isLoading}
          dataSource={filtered}
          scroll={{ x: 1260 }}
          pagination={{ pageSize: 20, hideOnSinglePage: true }}
          columns={[
            {
              title: tx('启用', 'Enabled'),
              width: 68,
              render: (_, r) => (
                <Tooltip title={r.enable ? tx('点击停用入站', 'Click to disable inbound') : tx('点击启用入站', 'Click to enable inbound')}>
                  <Switch
                    size="small"
                    checked={r.enable}
                    loading={toggleEnableMutation.isPending && toggleEnableMutation.variables?.id === r.id}
                    onChange={() => toggleEnableMutation.mutate(r)}
                  />
                </Tooltip>
              ),
            },
            {
              title: tx('连接 IP', 'Connect IP'),
              width: 118,
              render: (_, r) => (
                <Tooltip title={tx('选择分享链接与订阅使用的公网 IP 地址类型', 'Choose public IP family for share links and subscriptions')}>
                  <Segmented
                    size="small"
                    value={r.connectIpFamily || 'ipv4'}
                    options={[
                      { label: 'IPv4', value: 'ipv4' },
                      { label: 'IPv6', value: 'ipv6' },
                    ]}
                    disabled={connectIPFamilyMutation.isPending && connectIPFamilyMutation.variables?.id === r.id}
                    onChange={(value) =>
                      connectIPFamilyMutation.mutate({ id: r.id, family: value as ConnectIPFamily })
                    }
                  />
                </Tooltip>
              ),
            },
            {
              title: tx('所属节点', 'Node'),
              dataIndex: 'nodeName',
              width: 140,
              ellipsis: true,
              render: (v, r) => (
                <Tooltip title={v || `#${r.nodeId}`}>
                  <Button
                    type="link"
                    size="small"
                    className="mcui-ellipsis"
                    style={{ paddingInline: 0, maxWidth: '100%' }}
                    onClick={() => navigate(`/nodes/${r.nodeId}`)}
                  >
                    {v || `#${r.nodeId}`}
                  </Button>
                </Tooltip>
              ),
            },
            {
              title: tx('备注', 'Remark'),
              dataIndex: 'remark',
              width: 170,
              ellipsis: true,
              render: (v) => (
                <Tooltip title={v}>
                  <span style={{ fontWeight: 600 }}>{v}</span>
                </Tooltip>
              ),
            },
            {
              title: tx('内核 / 协议', 'Core / Protocol'),
              width: 240,
              render: (_, r) => {
                const meta = getCoreDescriptor(r.coreType);
                let sec = 'none';
                let net = '';
                try {
                  const st = JSON.parse(r.streamSettings || '{}');
                  sec = st.security || 'none';
                  net = st.network || '';
                } catch {
                  // ignore
                }
                return (
                  <Space size={[4, 4]} wrap>
                    <Tag color={meta.tagColor} style={{ marginInlineEnd: 0 }}>
                      {meta.name}
                    </Tag>
                    <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                      {formatProtocolLabel(r.protocol)}
                    </Tag>
                    {net && <Tag style={{ marginInlineEnd: 0 }}>{net}</Tag>}
                    {sec !== 'none' && (
                      <Tag color="purple" style={{ marginInlineEnd: 0 }}>
                        {sec.toUpperCase()}
                      </Tag>
                    )}
                  </Space>
                );
              },
            },
            {
              title: tx('监听端口', 'Listen / Port'),
              width: 150,
              render: (_, r) => (
                <span className="mono mcui-nowrap" style={{ fontSize: 12.5 }}>
                  {r.coreType === 'mita' ? tx('全接口', 'All') : r.listen}:{formatInboundPort(r)}
                </span>
              ),
            },
            {
              title: tx('绑定客户数', 'Clients'),
              dataIndex: 'clientCount',
              width: 96,
              render: (v) => <Tag style={{ marginInlineEnd: 0 }}>{v ?? 0}{tx(' 人', '')}</Tag>,
            },
            {
              title: tx('累计流量', 'Traffic'),
              width: 126,
              render: (_, r) => (
                <Space orientation="vertical" size={0} className="mono mcui-nowrap" style={{ fontSize: 12.5 }}>
                  <span>↑ {formatBytes(r.up)}</span>
                  <span>↓ {formatBytes(r.down)}</span>
                </Space>
              ),
            },
            {
              title: tx('覆写 / 巡检', 'Host / Watch'),
              width: 156,
              render: (_, r) => {
                let isReality = false;
                try {
                  isReality = (JSON.parse(r.streamSettings || '{}').security || '').toLowerCase() === 'reality';
                } catch {
                  // ignore
                }
                const watch = realityWatches[String(r.id)];
                return (
                  <Space size={4} wrap={false}>
                    <Tooltip title={tx('配置订阅 Host / CDN / 中转覆写规则', 'Configure Host / CDN / relay overrides')}>
                      <Button
                        size="small"
                        type={r.hostRuleCount ? 'default' : 'text'}
                        icon={<GlobalOutlined />}
                        onClick={() => setHostDrawerInbound(r)}
                      >
                        Host{r.hostRuleCount ? ` (${r.hostRuleCount})` : ''}
                      </Button>
                    </Tooltip>
                    {isReality && (
                      <Tooltip
                        title={
                          watch?.lastCheckedAt
                            ? watch.lastOk
                              ? `REALITY Watch OK (${watch.lastLatencyMs} ms)`
                              : `REALITY Watch ${tx('异常', 'Error')}: ${watch.lastReason || ''}`
                            : tx('配置 REALITY 目标自动巡检与扫描', 'Configure REALITY Watch & target scanner')
                        }
                      >
                        <Button
                          size="small"
                          type="text"
                          icon={<SafetyOutlined />}
                          style={{
                            color: watch?.lastCheckedAt
                              ? watch.lastOk
                                ? 'var(--mcui-success)'
                                : 'var(--mcui-danger)'
                              : undefined,
                          }}
                          onClick={() => setRealityWatchInbound(r)}
                        />
                      </Tooltip>
                    )}
                  </Space>
                );
              },
            },
            {
              title: tx('操作', 'Actions'),
              width: sortMode === 'custom' && !hasActiveFilters ? 160 : 118,
              fixed: 'right',
              align: 'right',
              render: (_, r) => {
                const realIdx = filtered.findIndex((ib) => ib.id === r.id);
                return (
                <div className="mcui-table-actions">
                  {sortMode === 'custom' && !hasActiveFilters && (
                    <>
                      <Tooltip title={tx('上移排序', 'Move up')}>
                        <Button
                          size="small"
                          type="text"
                          icon={<ArrowUpOutlined />}
                          aria-label={tx('上移排序', 'Move up')}
                          disabled={realIdx <= 0 || reorderMutation.isPending}
                          onClick={() => moveInboundRow(r.id, -1)}
                        />
                      </Tooltip>
                      <Tooltip title={tx('下移排序', 'Move down')}>
                        <Button
                          size="small"
                          type="text"
                          icon={<ArrowDownOutlined />}
                          aria-label={tx('下移排序', 'Move down')}
                          disabled={realIdx < 0 || realIdx >= filtered.length - 1 || reorderMutation.isPending}
                          onClick={() => moveInboundRow(r.id, 1)}
                        />
                      </Tooltip>
                    </>
                  )}
                  <Tooltip title={tx('编辑入站', 'Edit inbound')}>
                    <Button
                      size="small"
                      type="text"
                      icon={<EditOutlined />}
                      aria-label={tx('编辑入站', 'Edit inbound')}
                      onClick={() => openEdit(r)}
                    />
                  </Tooltip>
                  <Dropdown
                    trigger={['click']}
                    menu={{
                      items: [
                        {
                          key: 'clone',
                          icon: <CopyOutlined />,
                          label: tx('克隆到节点', 'Clone to node'),
                          onClick: () => openCloneMove('clone', r),
                        },
                        {
                          key: 'move',
                          icon: <SwapOutlined />,
                          label: tx('迁移到节点', 'Migrate to node'),
                          onClick: () => openCloneMove('move', r),
                        },
                      ],
                    }}
                  >
                    <Button
                      size="small"
                      type="text"
                      icon={<MoreOutlined />}
                      title={tx('克隆 / 迁移', 'Clone / Migrate')}
                      aria-label={tx('克隆 / 迁移', 'Clone / Migrate')}
                    />
                  </Dropdown>
                  <Popconfirm title={tx('确认删除此入站？', 'Delete this inbound?')} onConfirm={() => deleteMutation.mutate(r.id)}>
                    <Button
                      size="small"
                      type="text"
                      danger
                      icon={<DeleteOutlined />}
                      title={tx('删除入站', 'Delete inbound')}
                      aria-label={tx('删除入站', 'Delete inbound')}
                    />
                  </Popconfirm>
                </div>
                );
              },
            },
          ]}
        />
      </Card>

      <Modal
        title={
          <Space size={8}>
            <span>{editing ? tx('编辑入站', 'Edit Inbound') : tx('新建入站', 'Add Inbound')}</span>
            <Tag color={coreMeta.tagColor} style={{ marginInlineEnd: 0 }}>
              {coreMeta.name}
              {currentCoreSlot?.installedVersion ? ` ${currentCoreSlot.installedVersion}` : ''}
            </Tag>
          </Space>
        }
        open={modalOpen}
        onCancel={() => setModalOpen(false)}
        onOk={() => form.submit()}
        okButtonProps={{ disabled: duplicateTsubasa }}
        confirmLoading={saveMutation.isPending}
        width={680}
      >
        <Form
          form={form}
          layout="vertical"
          autoComplete="off"
          onValuesChange={handleMieruFormValuesChange}
          onFinish={(v) => saveMutation.mutate(v)}
        >
          <div className="mcui-form-section">
            <div className="mcui-form-grid-2">
              <Form.Item name="nodeId" label={tx('目标节点', 'Target Node')} rules={[{ required: true, message: tx('请选择目标节点', 'Select target node') }]}>
                <Select
                  showSearch
                  autoComplete="off"
                  onChange={handleNodeChange}
                  filterOption={(input, option) =>
                    String(option?.label ?? '').toLowerCase().includes(input.trim().toLowerCase())
                  }
                  options={selectableNodes.map((n) => {
                    const installed = getInstalledCores(n);
                    const coreNames = installed.map((c) => getCoreDescriptor(c.coreType).name).join(' / ');
                    return {
                      label: `${n.name} (${n.publicHost || n.publicIpv4 || tx('无地址', 'no host')})${coreNames ? ` · ${coreNames}` : ''}`,
                      value: n.id,
                    };
                  })}
                />
              </Form.Item>

              <Form.Item name="coreType" label={tx('代理内核 (Core)', 'Proxy Core')} rules={[{ required: true, message: tx('请选择代理内核', 'Select proxy core') }]}>
                <Select
                  autoComplete="off"
                  onChange={handleCoreChange}
                  options={availableCoresForNode.map((c) => {
                    const desc = getCoreDescriptor(c.coreType);
                    return {
                      value: c.coreType,
                      label: c.installed
                        ? `${desc.fullName} (${c.installedVersion || tx('已安装', 'installed')})`
                        : `${desc.fullName} (${tx('未安装', 'not installed')})`,
                    };
                  })}
                  optionRender={(option) => {
                    const slot = availableCoresForNode.find((c) => c.coreType === option.value);
                    const desc = getCoreDescriptor(String(option.value));
                    return (
                      <Space size={8}>
                        <CoreSlotEmblem coreType={desc.type} size={20} />
                        <span style={{ fontWeight: 500 }}>{desc.fullName}</span>
                        {slot?.installedVersion ? (
                          <Tag className="mono" style={{ marginInlineEnd: 0 }}>
                            {slot.installedVersion}
                          </Tag>
                        ) : (
                          <Tag color="warning" style={{ marginInlineEnd: 0 }}>
                            {tx('未安装', 'Not installed')}
                          </Tag>
                        )}
                      </Space>
                    );
                  }}
                />
              </Form.Item>
            </div>

            <Form.Item name="remark" label={tx('入站备注', 'Remark')} rules={[{ required: true, message: tx('请输入备注', 'Please enter a remark') }]}>
              <Input placeholder={tx('例如: HK-Reality-主力', 'e.g. HK-Reality-Main')} />
            </Form.Item>

            <div className="mcui-form-grid-2">
              <Form.Item name="protocol" label={tx('协议', 'Protocol')} rules={[{ required: true }]}>
                <Select onChange={handleProtocolChange} options={protocolOptions} />
              </Form.Item>
              <Form.Item name="connectIpFamily" label={tx('默认连接 IP', 'Default Connect IP')}>
                <Segmented
                  block
                  options={[
                    { label: 'IPv4', value: 'ipv4' },
                    { label: 'IPv6', value: 'ipv6' },
                  ]}
                />
              </Form.Item>
            </div>

            <div className="mcui-form-grid-2-switch">
              <Form.Item
                name="listen"
                label={tx('监听 IP', 'Listen IP')}
                extra={
                  protocol === 'mieru'
                    ? tx('Mieru 监听所有网络接口', 'Mieru listens on all interfaces')
                    : activeCoreType === 'sing-box' || activeCoreType === 'tsubasa'
                      ? tx('填 :: 启用 IPv4/IPv6 双栈监听', 'Use :: for IPv4/IPv6 dual-stack')
                      : undefined
                }
              >
                <Input placeholder={activeCoreType === 'sing-box' ? '::' : '0.0.0.0'} disabled={protocol === 'mieru'} />
              </Form.Item>
              <Form.Item name="port" label={protocol === 'tsubasa' ? tx('UDP 起始端口', 'UDP start port') : tx('端口', 'Port')} rules={[{ required: true }]}>
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item name="enable" label={tx('启用', 'Enabled')} valuePropName="checked">
                <Switch />
              </Form.Item>
            </div>
          </div>

          <div className="mcui-section-header">
            <Space size={8}>
              <CoreSlotEmblem coreType={activeCoreType} size={22} />
              <Typography.Text strong style={{ fontSize: 13.5 }}>
                {coreMeta.fullName} · {formatProtocolLabel(protocol)} {tx('配置', 'Config')}
              </Typography.Text>
            </Space>
            <Segmented
              size="small"
              value={effectiveMode}
              onChange={(val) => handleConfigModeChange(val as 'form' | 'json')}
              options={[
                { label: tx('可视化表单', 'Form'), value: 'form', disabled: !supportsStructured },
                { label: tx('JSON 配置', 'JSON'), value: 'json' },
              ]}
            />
          </div>

          {protocol === 'tsubasa' && (
            <Alert
              type={duplicateTsubasa ? 'error' : 'info'}
              showIcon
              style={{ marginBottom: 12 }}
              title={duplicateTsubasa
                ? tx('此节点已有 Tsubasa 入站，请编辑已有入站或更换节点', 'This node already has a Tsubasa inbound. Edit it or choose another node.')
                : tx('节点需支持 TUN，每个节点只能配置一个 Tsubasa 入站', 'TUN is required. Only one Tsubasa inbound is allowed per node.')}
              description={tx(
                '最多绑定 64 个客户端，实际数量取决于可用地址。每个客户端使用独立密码和自动分配的固定 IPv4。用户变更会重启 Tsubasa，不支持按用户统计流量或执行流量配额。',
                'Up to 64 clients, subject to address availability. Each needs a unique password and receives a fixed IPv4 address. User changes restart Tsubasa. Per-user traffic metering and quotas are not supported.',
              )}
            />
          )}

          {protocol === 'socks' && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 12 }}
              title={tx('SOCKS5 不加密账号、密码和流量，请仅在可信网络或加密隧道中使用。', 'SOCKS5 does not encrypt credentials or traffic. Use a trusted network or an encrypted tunnel.')}
              description={tx(
                '在「客户端」绑定此入站，使用客户端标识（Email）和连接密码登录。没有活跃客户端时不监听。建议创建专用客户端，避免与其他协议共用密码。',
                'Bind this inbound under Clients. Sign in with the client email and connection password. No listener runs without active clients. Use a dedicated client to avoid reusing credentials.',
              )}
            />
          )}

          {effectiveMode === 'json' ? (
            <Card
              size="small"
              title={tx('原始协议参数 (JSON)', 'Raw Protocol Params (JSON)')}
              extra={
                <Button size="small" icon={<CodeOutlined />} onClick={formatRawJsonFields}>
                  {tx('格式化 JSON', 'Format JSON')}
                </Button>
              }
            >
              {!supportsStructured && (
                <Alert
                  type="info"
                  showIcon
                  style={{ marginBottom: 12 }}
                  title={tx(
                    `${coreMeta.fullName} 的 ${formatProtocolLabel(protocol)} 当前使用通用 JSON 配置模式，直接下发至对应内核驱动。`,
                    `${formatProtocolLabel(protocol)} on ${coreMeta.fullName} uses raw JSON mode and is passed directly to the core driver.`,
                  )}
                />
              )}
              <Form.Item
                name="rawSettingsJson"
                label="Settings (JSON)"
                rules={[
                  {
                    validator: (_, val?: string) => {
                      try {
                        JSON.parse(val || '{}');
                        return Promise.resolve();
                      } catch {
                        return Promise.reject(new Error(tx('Settings JSON 格式无效', 'Invalid Settings JSON')));
                      }
                    },
                  },
                ]}
              >
                <Input.TextArea className="mono" rows={5} placeholder="{}" />
              </Form.Item>
              <Form.Item
                name="rawStreamSettingsJson"
                label="StreamSettings (JSON)"
                style={{ marginBottom: 0 }}
                rules={[
                  {
                    validator: (_, val?: string) => {
                      try {
                        JSON.parse(val || '{}');
                        return Promise.resolve();
                      } catch {
                        return Promise.reject(new Error(tx('StreamSettings JSON 格式无效', 'Invalid StreamSettings JSON')));
                      }
                    },
                  },
                ]}
              >
                <Input.TextArea className="mono" rows={5} readOnly={protocol === 'tsubasa'} placeholder='{"network":"tcp","security":"none"}' />
              </Form.Item>
            </Card>
          ) : (
            <Space orientation="vertical" size={12} style={{ width: '100%' }}>
              {protocol === 'tsubasa' ? (
                <TsubasaFields generation={tsubasaGen} />
              ) : protocol === 'mieru' ? (
                <>
                  <Form.Item
                    noStyle
                    shouldUpdate={(previous, current) =>
                      previous.mieruProfile !== current.mieruProfile || previous.nodeId !== current.nodeId
                    }
                  >
                    {() => {
                      const profile = (form.getFieldValue('mieruProfile') || 'custom') as MieruProfile;
                      const peer = mieruPeersForNode(Number(form.getFieldValue('nodeId') || 0)).find((ib) => {
                        const peerProfile = mieruProfileForInbound(ib);
                        return peerProfile !== 'custom' && profile !== 'custom' && peerProfile !== profile;
                      });
                      const profileName: Record<MieruProfile, string> = {
                        iplc: tx('IPLC / 专线性能', 'IPLC / Low-Latency'),
                        balanced: tx('普通公网', 'Balanced'),
                        stealth: tx('强化伪装', 'Stealth'),
                        custom: tx('高级自定义', 'Custom'),
                      };
                      return (
                        <Alert
                          type={peer ? 'warning' : 'info'}
                          showIcon
                          title={peer
                            ? tx(
                                `所选预设与同节点入站「${peer.remark}」的 ${profileName[mieruProfileForInbound(peer)]} 配置不同。`,
                                `Selected preset differs from "${peer.remark}" (${profileName[mieruProfileForInbound(peer)]}) on the same node.`,
                              )
                            : tx(
                                '同节点所有 Mieru 入站共用服务端参数和用户；预设及服务端流量模式应保持一致。',
                                'All Mieru inbounds on the same node share server parameters and users; presets and traffic patterns should match.',
                              )}
                          description={tx(
                            'MTU、日志、DNS 和服务端流量模式属于节点级设置；新入站默认沿用节点当前预设。',
                            'MTU, logging, DNS, and server traffic pattern are node-wide settings; new inbounds inherit the current node preset.',
                          )}
                        />
                      );
                    }}
                  </Form.Item>
                  <div className="mcui-form-grid-2">
                    <Form.Item name="mieruProfile" label={tx('配置方式 / Profile', 'Profile')}>
                      <Select<MieruProfile>
                        onChange={(value) => applyMieruProfile(value)}
                        options={[
                          { value: 'iplc', label: tx('IPLC / 专线性能', 'IPLC / Low-Latency') },
                          { value: 'balanced', label: tx('普通公网', 'Balanced') },
                          { value: 'stealth', label: tx('强化伪装', 'Stealth') },
                          { value: 'custom', label: tx('高级自定义', 'Custom') },
                        ]}
                      />
                    </Form.Item>
                    <Form.Item name="network" label={tx('传输协议', 'Transport')}><Select options={coreMeta.transports} /></Form.Item>
                    <Form.Item name="mieruPortRange" label={tx('端口范围（可选，替代端口）', 'Port Range (optional, replaces port)')} rules={[{ pattern: /^\d+-\d+$/, message: tx('格式示例：10000-10010', 'Example: 10000-10010') }]}><Input placeholder="10000-10010" /></Form.Item>
                    <Form.Item name="mieruMtu" label="MTU"><InputNumber min={1280} max={1400} style={{ width: '100%' }} /></Form.Item>
                    <Form.Item name="mieruMultiplexing" label={tx('客户端多路复用', 'Client Multiplexing')}><Select allowClear options={['MULTIPLEXING_OFF','MULTIPLEXING_LOW','MULTIPLEXING_MIDDLE','MULTIPLEXING_HIGH'].map(value => ({value,label:value}))} /></Form.Item>
                    <Form.Item name="mieruHandshakeMode" label={tx('客户端握手模式', 'Client Handshake Mode')}><Select allowClear options={['HANDSHAKE_NO_WAIT','HANDSHAKE_STANDARD'].map(value => ({value,label:value}))} /></Form.Item>
                  </div>
                  <Collapse size="small" items={[{key:'advanced', label: tx('高级配置', 'Advanced'), forceRender:true, children:<>
                    <Form.Item name="mieruLoggingLevel" label={tx('日志级别', 'Log Level')}><Select allowClear options={['FATAL','ERROR','WARN','INFO','DEBUG','TRACE'].map(value => ({value,label:value}))} /></Form.Item>
                    <Form.Item name="mieruDualStack" label={tx('DNS 双栈策略', 'DNS Dual-Stack')}><Select allowClear options={['USE_FIRST_IP','PREFER_IPv4','PREFER_IPv6','ONLY_IPv4','ONLY_IPv6'].map(value => ({value,label:value}))} /></Form.Item>
                    <Form.Item name="mieruTrafficPattern" label={tx('服务端流量模式 JSON', 'Server Traffic Pattern JSON')} extra={tx('服务端配置；不会自动写入客户端分享链接', 'Server-side only; not emitted into share links')} rules={[{validator: (_,v?:string) => {if (!v?.trim()) return Promise.resolve(); try {const o=JSON.parse(v); if (o && typeof o === 'object' && !Array.isArray(o)) return Promise.resolve();} catch { /* invalid JSON */ } return Promise.reject(new Error(tx('请输入 JSON 对象', 'Must be a JSON object')));}}]}><Input.TextArea rows={4} /></Form.Item>
                    <Form.Item name="mieruClientTrafficPattern" label={tx('客户端流量模式（可选）', 'Client Traffic Pattern (optional)')} extra={tx('填写 mieru export traffic-pattern 输出的编码，写入分享链接。', 'Encoded string from mieru export traffic-pattern, included in share links.')}><Input className="mono" /></Form.Item>
                  </> }]} />
                </>
              ) : protocol === 'socks' ? (
                activeCoreType === 'xray' ? (
                  <Form.Item name="socksUdp" label={tx('启用 UDP 转发', 'Enable UDP relay')} valuePropName="checked" style={{ marginBottom: 0 }}>
                    <Switch />
                  </Form.Item>
                ) : (
                  <Typography.Text type="secondary">{tx('sing-box 原生支持 TCP 和 UDP 转发。', 'sing-box supports TCP and UDP relay natively.')}</Typography.Text>
                )
              ) : protocol === 'shadowsocks' ? (
                <>
                  <Form.Item name="ssMethod" label={tx('加密方式', 'Cipher Method')} style={{ marginBottom: 0 }}>
                    <Select
                      onChange={() => form.setFieldValue('ssPassword', '')}
                      options={[
                        { label: 'chacha20-ietf-poly1305', value: 'chacha20-ietf-poly1305' },
                        { label: 'aes-256-gcm', value: 'aes-256-gcm' },
                        { label: 'aes-128-gcm', value: 'aes-128-gcm' },
                        ...(coreMeta.features.ss2022
                          ? [
                              { label: '2022-blake3-aes-128-gcm', value: '2022-blake3-aes-128-gcm' },
                              { label: '2022-blake3-aes-256-gcm', value: '2022-blake3-aes-256-gcm' },
                              { label: '2022-blake3-chacha20-poly1305', value: '2022-blake3-chacha20-poly1305' },
                            ]
                          : []),
                      ]}
                    />
                  </Form.Item>
                  {coreMeta.features.ss2022 && ssMethod?.startsWith('2022-blake3-') && (
                    <Form.Item
                      label={tx('入站密钥（Base64）', 'Inbound Server Key (Base64)')}
                      extra={tx(
                        `留空时保留已有密钥；新建或切换方法时自动生成。密钥需为 ${ssMethod === '2022-blake3-aes-128-gcm' ? '16' : '32'} 字节，修改后需更新此入站所有客户的订阅。`,
                        `Leave blank to keep existing key; auto-generated on create or method change. Must be ${ssMethod === '2022-blake3-aes-128-gcm' ? '16' : '32'} bytes; changing it requires updating client subscriptions.`,
                      )}
                    >
                      <Space.Compact style={{ width: '100%' }}>
                        <Form.Item
                          name="ssPassword"
                          noStyle
                          rules={[
                            {
                              validator: (_, value?: string) => {
                                if (!value) return Promise.resolve();
                                try {
                                  const decoded = atob(value);
                                  if (
                                    decoded.length === (ssMethod === '2022-blake3-aes-128-gcm' ? 16 : 32) &&
                                    btoa(decoded) === value
                                  ) {
                                    return Promise.resolve();
                                  }
                                } catch {
                                  /* invalid Base64 */
                                }
                                return Promise.reject(
                                  new Error(
                                    tx(
                                      `请输入标准 Base64 编码的 ${ssMethod === '2022-blake3-aes-128-gcm' ? '16' : '32'} 字节密钥`,
                                      `Enter a standard Base64-encoded ${ssMethod === '2022-blake3-aes-128-gcm' ? '16' : '32'}-byte key`,
                                    ),
                                  ),
                                );
                              },
                            },
                          ]}
                        >
                          <Input
                            className="mono"
                            placeholder={tx('留空自动生成，或点击右侧按钮生成', 'Leave blank to auto-generate, or click Generate')}
                          />
                        </Form.Item>
                        {coreMeta.features.ss2022KeyGen && (
                          <Button onClick={fillSS2022Password}>
                            {tx('生成', 'Generate')}
                          </Button>
                        )}
                      </Space.Compact>
                    </Form.Item>
                  )}
                  {coreMeta.features.ss2022SingleUserChaCha && ssMethod === '2022-blake3-chacha20-poly1305' && (
                    <Alert
                      type="warning"
                      showIcon
                      title={tx(
                        'SS 2022 ChaCha20 仅支持共享密钥单用户模式，无法区分或单独禁用客户及统计流量。',
                        'SS 2022 ChaCha20 only supports single-user shared-key mode; per-client isolation and traffic stats are unavailable.',
                      )}
                    />
                  )}
                  {activeCoreType === 'sing-box' && (
                    <Card size="small" title={tx('ShadowTLS v3 外壳伪装（可选）', 'ShadowTLS v3 Wrapper (optional)')}>
                      <Form.Item name="ssShadowtlsEnabled" label={tx('启用 ShadowTLS v3 (detour 转发至当前 Shadowsocks)', 'Enable ShadowTLS v3 (detour to this Shadowsocks inbound)')} valuePropName="checked">
                        <Switch />
                      </Form.Item>
                      {ssShadowtlsEnabled && (
                        <div className="mcui-form-grid-3-switch">
                          <Form.Item name="ssShadowtlsHandshakeServer" label={tx('握手目标域名 (Handshake)', 'Handshake Server')}>
                            <Input placeholder="gateway.icloud.com" />
                          </Form.Item>
                          <Form.Item name="ssShadowtlsHandshakePort" label={tx('握手端口', 'Handshake Port')}>
                            <InputNumber min={1} max={65535} style={{ width: '100%' }} />
                          </Form.Item>
                          <Form.Item name="ssShadowtlsStrictMode" label="Strict Mode" valuePropName="checked">
                            <Switch />
                          </Form.Item>
                        </div>
                      )}
                    </Card>
                  )}
                </>
              ) : protocol === 'hysteria2' ? (
                <Card size="small" title={tx('Hysteria 2 (QUIC) 参数', 'Hysteria 2 (QUIC) Params')}>
                  <div className="mcui-form-grid-2">
                    <Form.Item name="hy2UpMbps" label={tx('上行带宽限制 (Mbps, 0 不限)', 'Up Bandwidth (Mbps, 0 = unlimited)')}>
                      <InputNumber min={0} style={{ width: '100%' }} placeholder="0 (BBR)" />
                    </Form.Item>
                    <Form.Item name="hy2DownMbps" label={tx('下行带宽限制 (Mbps, 0 不限)', 'Down Bandwidth (Mbps, 0 = unlimited)')}>
                      <InputNumber min={0} style={{ width: '100%' }} placeholder="0 (BBR)" />
                    </Form.Item>
                  </div>
                  <div className="mcui-form-grid-2">
                    <Form.Item name="hy2ObfsType" label={tx('混淆模式 (Obfs)', 'Obfs Mode')}>
                      <Select
                        options={[
                          { label: tx('无混淆', 'None'), value: 'none' },
                          { label: 'Salamander', value: 'salamander' },
                        ]}
                      />
                    </Form.Item>
                    <Form.Item name="hy2ObfsPassword" label={tx('Salamander 混淆密码', 'Salamander Password')}>
                      <Input className="mono" disabled={hy2ObfsType !== 'salamander'} placeholder={tx('选填', 'Optional')} />
                    </Form.Item>
                  </div>
                  <div className="mcui-form-grid-2-switch">
                    <Form.Item
                      name="hy2HopPorts"
                      label={tx('端口跳跃范围（可选，写入订阅 mport）', 'Port Hopping Range (optional, mport)')}
                      extra={tx('可配置逗号分隔端口或范围，例如 20000-21000,22000。', 'Comma-separated ports or ranges, e.g. 20000-21000,22000.')}
                      rules={hy2ManageHopPorts ? [{ required: true, whitespace: true, message: tx('启用自动托管时需要填写端口范围', 'Port range is required when auto-managed') }] : []}
                    >
                      <Input placeholder="20000-30000" />
                    </Form.Item>
                    <Form.Item name="hy2ManageHopPorts" label={tx('Agent 自动托管防火墙转发', 'Auto-manage Firewall Hopping')} valuePropName="checked" extra={tx('Linux 节点需要 root 和 nftables 或 iptables。停用后 Agent 清理自己创建的规则。', 'Requires root with nftables or iptables on Linux; Agent cleans up rules when disabled.')}>
                      <Switch />
                    </Form.Item>
                    <Form.Item name="hy2IgnoreClientBandwidth" label={tx('忽略客户端带宽声明', 'Ignore Client Bandwidth')} valuePropName="checked">
                      <Switch />
                    </Form.Item>
                  </div>
                </Card>
              ) : protocol === 'tuic' ? (
                <Card size="small" title={tx('TUIC v5 参数', 'TUIC v5 Params')}>
                  <div className="mcui-form-grid-2">
                    <Form.Item name="tuicCongestionControl" label={tx('拥塞控制算法', 'Congestion Control')}>
                      <Select
                        options={[
                          { label: 'BBR', value: 'bbr' },
                          { label: 'Cubic', value: 'cubic' },
                          { label: 'New Reno', value: 'new_reno' },
                        ]}
                      />
                    </Form.Item>
                    <Form.Item name="tuicUdpRelayMode" label={tx('UDP 转发模式 (订阅)', 'UDP Relay Mode (Sub)')}>
                      <Select
                        options={[
                          { label: 'Native', value: 'native' },
                          { label: 'QUIC', value: 'quic' },
                        ]}
                      />
                    </Form.Item>
                  </div>
                  <div className="mcui-form-grid-2-switch">
                    <Form.Item name="tuicHeartbeat" label={tx('心跳间隔 (可选)', 'Heartbeat Interval (optional)')}>
                      <Input placeholder="10s" />
                    </Form.Item>
                    <Form.Item name="tuicZeroRtt" label={tx('0-RTT 握手', '0-RTT Handshake')} valuePropName="checked">
                      <Switch />
                    </Form.Item>
                  </div>
                </Card>
              ) : protocol === 'anytls' ? (
                <Card size="small" title={tx('AnyTLS 填充策略', 'AnyTLS Padding Scheme')}>
                  <Form.Item
                    name="anytlsPaddingScheme"
                    label={tx('Padding Scheme（每行一条规则，留空使用 sing-box 默认策略）', 'Padding Scheme (one rule per line; blank uses sing-box default)')}
                    style={{ marginBottom: 0 }}
                  >
                    <Input.TextArea
                      className="mono"
                      rows={4}
                      placeholder={'stop=8\n0=30-30\n1=100-400'}
                    />
                  </Form.Item>
                </Card>
              ) : protocol === 'naive' ? (
                <Alert
                  type="info"
                  showIcon
                  title={tx(
                    'NaiveProxy 基于 HTTPS/HTTP2 伪装传输，请确保下方 TLS 证书配置有效（建议使用真实域名证书）。',
                    'NaiveProxy uses HTTPS/HTTP2 camouflage; ensure valid TLS certificates are configured below (real domain certs recommended).',
                  )}
                />
              ) : (
                <div className="mcui-form-grid-2">
                  <Form.Item name="network" label={tx('传输层 (Network)', 'Transport (Network)')} style={{ marginBottom: 0 }}>
                    <Select options={coreMeta.transports} />
                  </Form.Item>
                  <Form.Item name="security" label={tx('安全层 (Security)', 'Security')} style={{ marginBottom: 0 }}>
                    <Select
                      onChange={handleSecurityChange}
                      options={
                        protocol === 'vmess'
                          ? coreMeta.securities.filter((s) => s.value !== 'reality')
                          : coreMeta.securities
                      }
                    />
                  </Form.Item>
                </div>
              )}

              {protocol === 'vless' && coreMeta.features.vlessEncryption && (
                <Collapse
                  size="small"
                  activeKey={vlessEncExpanded ? ['vless-enc'] : []}
                  onChange={(keys) => setVlessEncExpanded(keys.includes('vless-enc'))}
                  items={[
                    {
                      key: 'vless-enc',
                      forceRender: true,
                      label: tx('VLESS Encryption（默认 none）', 'VLESS Encryption (default none)'),
                      extra: (
                        <Button
                          size="small"
                          onClick={(e) => {
                            e.stopPropagation();
                            void fillVlessEncryption();
                          }}
                        >
                          {tx('生成加密参数', 'Generate Keys')}
                        </Button>
                      ),
                      children: (
                        <>
                          <Form.Item
                            name="vlessDecryption"
                            label={tx('服务端解密参数 (decryption)', 'Server Decryption (decryption)')}
                            rules={[{ required: true }]}
                          >
                            <Input.TextArea className="mono" autoSize placeholder="none" />
                          </Form.Item>
                          <Form.Item
                            name="vlessEncryption"
                            label={tx('客户端加密参数 (encryption / enc)', 'Client Encryption (encryption / enc)')}
                            dependencies={['vlessDecryption']}
                            style={{ marginBottom: 0 }}
                            rules={[
                              { required: true },
                              ({ getFieldValue }) => ({
                                validator(_, value) {
                                  const decryption = getFieldValue('vlessDecryption');
                                  return (decryption === 'none') === (value === 'none')
                                    ? Promise.resolve()
                                    : Promise.reject(new Error(tx('服务端和客户端参数必须同时启用或同时为 none', 'Server decryption and client encryption must both be enabled or both be none')));
                                },
                              }),
                            ]}
                          >
                            <Input.TextArea className="mono" autoSize placeholder="none" />
                          </Form.Item>
                        </>
                      ),
                    },
                  ]}
                />
              )}

              {protocolMeta?.usesTransport && network === 'ws' && (
                <div className="mcui-form-grid-2">
                  <Form.Item name="wsPath" label="WebSocket Path">
                    <Input placeholder="/ws" />
                  </Form.Item>
                  <Form.Item name="wsHost" label="Host Header">
                    <Input placeholder="cdn.example.com" />
                  </Form.Item>
                </div>
              )}

              {protocolMeta?.usesTransport && network === 'grpc' && (
                <Form.Item name="grpcServiceName" label="gRPC ServiceName">
                  <Input placeholder="grpc" />
                </Form.Item>
              )}

              {protocolMeta?.usesTransport && network === 'xhttp' && (
                <Form.Item name="xhttpPath" label="XHTTP Path">
                  <Input placeholder="/xhttp" />
                </Form.Item>
              )}

              {protocolMeta?.usesTransport && network === 'httpupgrade' && (
                <div className="mcui-form-grid-2">
                  <Form.Item name="httpupgradePath" label="HTTPUpgrade Path">
                    <Input placeholder="/" />
                  </Form.Item>
                  <Form.Item name="httpupgradeHost" label="Host">
                    <Input placeholder="example.com" />
                  </Form.Item>
                </div>
              )}

              {protocolMeta?.usesSecurity && protocolMeta.usesTransport && security === 'reality' && coreMeta.features.reality && (
                <Card
                  size="small"
                  title={tx('REALITY 参数', 'REALITY Params')}
                  extra={
                    coreMeta.features.realityKeyGen && (
                      <Button size="small" icon={<KeyOutlined />} onClick={fillRealityKeys}>
                        {tx('重新生成密钥对', 'Regenerate Keys')}
                      </Button>
                    )
                  }
                >
                  <div className="mcui-form-grid-2">
                    <Form.Item name="realityDest" label={tx('回落目标 (Dest)', 'Dest (Target)')} rules={[{ required: true }]}>
                      <Input placeholder="www.microsoft.com:443" />
                    </Form.Item>
                    <Form.Item name="realityServerName" label={tx('伪装域名 (SNI)', 'Server Name (SNI)')} rules={[{ required: true }]}>
                      <Input placeholder="www.microsoft.com" />
                    </Form.Item>
                  </div>
                  <Form.Item name="realityPrivateKey" label={tx('私钥 (PrivateKey)', 'Private Key')} rules={[{ required: true }]}>
                    <Input className="mono" />
                  </Form.Item>
                  <Form.Item name="realityPublicKey" label={tx('公钥 (PublicKey — 下发给订阅)', 'Public Key (sent to subscriptions)')} rules={[{ required: true }]}>
                    <Input className="mono" />
                  </Form.Item>
                  <Form.Item
                    name="realityShortIds"
                    label={tx('Short IDs（输入后按回车，可添加多个）', 'Short IDs (press Enter to add multiple)')}
                    rules={[
                      {
                        validator: (_, ids: string[] = []) =>
                          ids.every((id) => /^(?:[0-9a-fA-F]{2}){0,8}$/.test(id))
                            ? Promise.resolve()
                            : Promise.reject(new Error(tx('每个 Short ID 必须是 2 至 16 位偶数长度的十六进制字符', 'Each Short ID must be an even-length hex string (2 to 16 chars)'))),
                      },
                    ]}
                  >
                    <Select mode="tags" tokenSeparators={[',', ' ']} />
                  </Form.Item>
                  <div className="mcui-form-grid-3-switch">
                    <Form.Item name="realityFingerprint" label={tx('uTLS 指纹（客户端）', 'uTLS Fingerprint (Client)')}>
                      <Select
                        options={['chrome', 'firefox', 'safari', 'ios', 'android', 'edge', '360', 'qq', 'random', 'randomized'].map(
                          (value) => ({ value, label: value }),
                        )}
                      />
                    </Form.Item>
                    <Form.Item name="realityMaxTimeDiff" label={tx('最大时间差（毫秒，0 为不限）', 'Max Time Diff (ms, 0 = unlimited)')}>
                      <InputNumber min={0} precision={0} style={{ width: '100%' }} />
                    </Form.Item>
                    <Form.Item name="realitySpiderX" label={tx('SpiderX（客户端）', 'SpiderX (Client)')} rules={[{ pattern: /^\//, message: tx('路径须以 / 开头', 'Path must start with /') }]}>
                      <Input placeholder="/" />
                    </Form.Item>
                    <Form.Item name="realityShow" label={tx('调试日志', 'Debug Log')} valuePropName="checked">
                      <Switch />
                    </Form.Item>
                  </div>
                </Card>
              )}

              {protocolMeta?.usesSecurity && (security === 'tls' || ['hysteria2', 'tuic', 'anytls', 'naive'].includes(protocol)) && (
                <Card size="small" title={tx('TLS 证书配置 (ACME 托管或节点本地路径)', 'TLS Certificate (ACME Managed or Node Path)')}>
                  {activeCoreType === 'sing-box' && (
                    <Alert
                      type="info"
                      showIcon
                      style={{ marginBottom: 16 }}
                      title={tx('启用 TLS 入站需要证书和私钥', 'TLS inbound requires a certificate and private key')}
                      description={
                        <>
                          {protocol === 'hysteria2' && tx('Hysteria 2 的 QUIC 连接使用 TLS 加密，必须配置证书。', 'Hysteria 2 QUIC connections use TLS and require a certificate. ')}
                          {tx(
                            '请填写目标节点上可供内核读取的证书和私钥路径；使用可信证书时，SNI 域名应与证书匹配。也可以开启自动生成自签证书，在没有域名或证书时快速测试。自签证书会保存在目标节点，生成的订阅会自动跳过证书校验，无法验证服务器身份；正式使用建议配置可信证书。',
                            'Enter the certificate and key paths readable by the core on the target node; when using a trusted cert, SNI should match it. Alternatively enable auto self-signed certs for quick testing without a domain (subscriptions will skip cert verification; use trusted certs for production).',
                          )}
                        </>
                      }
                    />
                  )}
                  <Form.Item name="tlsServerName" label={tx('SNI 域名', 'SNI Domain')} extra={tx('使用可信证书时，填写证书对应的域名', 'Enter the certificate domain when using a trusted certificate')}>
                    <Input placeholder="node.example.com" />
                  </Form.Item>
                  <Form.Item
                    name="tlsManagedCertificateId"
                    label={tx('ACME 托管证书', 'ACME Managed Certificate')}
                    extra={tx('先在“证书管理”申请并下发到当前节点；续期后 Agent 会自动重启关联内核加载新证书。', 'Issue and deploy on the Certificates page first; Agent automatically reloads the core on renewal.')}
                  >
                    <Select
                      allowClear
                      placeholder={tx('选择已下发到当前节点的证书，或留空手动填写路径', 'Select a certificate deployed to this node, or leave blank to enter paths')}
                      options={managedCertificates
                        .filter((certificate) => Boolean(certificate.nodePaths[String(watchedNodeId)]) && certificate.status === 'active')
                        .map((certificate) => ({
                          value: certificate.id,
                          label: `${certificate.domains.join(', ')} · ${tx('到期', 'Expires')} ${new Date(certificate.notAfter).toLocaleDateString()}`,
                        }))}
                    />
                  </Form.Item>
                  {activeCoreType === 'sing-box' && (
                    <div className="mcui-form-grid-2">
                      <Form.Item name="tlsSelfSigned" label={tx('自动生成自签证书 (无域名测试)', 'Auto Self-Signed Cert (testing)')} valuePropName="checked">
                        <Switch />
                      </Form.Item>
                      <Form.Item
                        name="tlsInsecure"
                        label={tx('订阅标记跳过证书校验 (insecure)', 'Allow Insecure in Subscription')}
                        valuePropName="checked"
                        extra={tx('跳过校验无法验证服务器身份；自签证书的订阅始终跳过校验', 'Skips server identity verification; always enabled for self-signed certs')}
                      >
                        <Switch />
                      </Form.Item>
                    </div>
                  )}
                  <div className="mcui-form-grid-2">
                    <Form.Item
                      name="tlsCertFile"
                      label={tx('证书路径 (fullchain.pem)', 'Certificate Path (fullchain.pem)')}
                      rules={activeCoreType === 'sing-box' && inboundEnabled !== false && !tlsSelfSigned && !tlsManagedCertificateId ? [{ required: true, whitespace: true, message: tx('请选择托管证书、填写节点路径，或开启自签证书', 'Select a managed cert, enter a path, or enable self-signed') }] : []}
                    >
                      <Input placeholder="/etc/ssl/certs/node.pem" disabled={(activeCoreType === 'sing-box' && Boolean(tlsSelfSigned)) || Boolean(tlsManagedCertificateId)} />
                    </Form.Item>
                    <Form.Item
                      name="tlsKeyFile"
                      label={tx('私钥路径 (privkey.key)', 'Private Key Path (privkey.key)')}
                      rules={activeCoreType === 'sing-box' && inboundEnabled !== false && !tlsSelfSigned && !tlsManagedCertificateId ? [{ required: true, whitespace: true, message: tx('请选择托管证书、填写节点路径，或开启自签证书', 'Select a managed cert, enter a path, or enable self-signed') }] : []}
                    >
                      <Input placeholder="/etc/ssl/private/node.key" disabled={(activeCoreType === 'sing-box' && Boolean(tlsSelfSigned)) || Boolean(tlsManagedCertificateId)} />
                    </Form.Item>
                  </div>
                </Card>
              )}

              {activeCoreType === 'xray' && (
                <Collapse
                  size="small"
                  items={[
                    {
                      key: 'xray-advanced',
                      forceRender: true,
                      label: tx(
                        '高级选项：流量嗅探 (Sniffing) / Sockopt / 回落 (Fallbacks)',
                        'Advanced: Sniffing / Sockopt / Fallbacks',
                      ),
                      children: (
                        <Space orientation="vertical" size={14} style={{ width: '100%' }}>
                          <div>
                            <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>
                              Sniffing
                            </Typography.Text>
                            <div className="mcui-form-grid-2">
                              <Form.Item name="sniffingEnabled" label={tx('启用流量嗅探', 'Enable Sniffing')} valuePropName="checked" style={{ marginBottom: 8 }}>
                                <Switch />
                              </Form.Item>
                              <Form.Item name="sniffingRouteOnly" label={tx('仅用于路由 (routeOnly)', 'Route Only')} valuePropName="checked" style={{ marginBottom: 8 }}>
                                <Switch />
                              </Form.Item>
                            </div>
                            <div className="mcui-form-grid-2">
                              <Form.Item name="sniffingDestOverride" label="destOverride" style={{ marginBottom: 0 }}>
                                <Select
                                  mode="multiple"
                                  options={['http', 'tls', 'quic', 'fakedns'].map((v) => ({ value: v, label: v }))}
                                />
                              </Form.Item>
                              <Form.Item name="sniffingDomainsExcluded" label={tx('排除域名 (domainsExcluded)', 'Excluded Domains')} style={{ marginBottom: 0 }}>
                                <Select mode="tags" tokenSeparators={[',', ' ']} placeholder="courier.push.apple.com" />
                              </Form.Item>
                            </div>
                          </div>

                          <div>
                            <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>
                              Sockopt
                            </Typography.Text>
                            <div style={{ display: 'flex', gap: 20, flexWrap: 'wrap', marginBottom: 8 }}>
                              <Form.Item name="sockoptAcceptProxyProtocol" label="acceptProxyProtocol" valuePropName="checked" style={{ marginBottom: 0 }}>
                                <Switch />
                              </Form.Item>
                              <Form.Item name="sockoptTcpFastOpen" label="tcpFastOpen" valuePropName="checked" style={{ marginBottom: 0 }}>
                                <Switch />
                              </Form.Item>
                              <Form.Item name="sockoptTcpMptcp" label="tcpMptcp" valuePropName="checked" style={{ marginBottom: 0 }}>
                                <Switch />
                              </Form.Item>
                            </div>
                            <div className="mcui-form-grid-3-switch">
                              <Form.Item name="sockoptTproxy" label="TProxy" style={{ marginBottom: 0 }}>
                                <Select
                                  options={[
                                    { value: 'off', label: 'off' },
                                    { value: 'redirect', label: 'redirect' },
                                    { value: 'tproxy', label: 'tproxy' },
                                  ]}
                                />
                              </Form.Item>
                              <Form.Item name="sockoptMark" label="SO_MARK" style={{ marginBottom: 0 }}>
                                <InputNumber min={0} style={{ width: '100%' }} />
                              </Form.Item>
                              <Form.Item name="sockoptTcpCongestion" label="tcpCongestion" style={{ marginBottom: 0 }}>
                                <Input placeholder="bbr" />
                              </Form.Item>
                            </div>
                          </div>

                          {(protocol === 'vless' || protocol === 'trojan') && (
                            <div>
                              <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>
                                {tx('Fallbacks 回落配置', 'Fallbacks')}
                              </Typography.Text>
                              <Form.List name="fallbacks">
                                {(fields, { add, remove }) => (
                                  <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                                    {fields.map(({ key, name, ...rest }) => (
                                      <div
                                        key={key}
                                        style={{
                                          display: 'grid',
                                          gridTemplateColumns: '1.2fr 0.9fr 0.8fr 0.9fr 76px auto',
                                          gap: 6,
                                          alignItems: 'center',
                                        }}
                                      >
                                        <Form.Item {...rest} name={[name, 'dest']} style={{ marginBottom: 0 }}>
                                          <Input size="small" placeholder="dest (8080 / @sock)" />
                                        </Form.Item>
                                        <Form.Item {...rest} name={[name, 'name']} style={{ marginBottom: 0 }}>
                                          <Input size="small" placeholder="SNI name" />
                                        </Form.Item>
                                        <Form.Item {...rest} name={[name, 'alpn']} style={{ marginBottom: 0 }}>
                                          <Input size="small" placeholder="alpn (h2)" />
                                        </Form.Item>
                                        <Form.Item {...rest} name={[name, 'path']} style={{ marginBottom: 0 }}>
                                          <Input size="small" placeholder="path (/ws)" />
                                        </Form.Item>
                                        <Form.Item {...rest} name={[name, 'xver']} style={{ marginBottom: 0 }}>
                                          <InputNumber size="small" min={0} max={2} placeholder="xver" style={{ width: '100%' }} />
                                        </Form.Item>
                                        <Button
                                          size="small"
                                          type="text"
                                          danger
                                          icon={<MinusCircleOutlined />}
                                          onClick={() => remove(name)}
                                        />
                                      </div>
                                    ))}
                                    <Button
                                      size="small"
                                      type="dashed"
                                      icon={<PlusOutlined />}
                                      onClick={() => add({ dest: '127.0.0.1:80', xver: 0 })}
                                    >
                                      {tx('添加回落条目', 'Add Fallback')}
                                    </Button>
                                  </Space>
                                )}
                              </Form.List>
                            </div>
                          )}
                        </Space>
                      ),
                    },
                  ]}
                />
              )}
            </Space>
          )}
        </Form>
      </Modal>

      <InboundHostRulesDrawer inbound={hostDrawerInbound} onClose={() => setHostDrawerInbound(null)} />

      <InboundRealityWatchModal inbound={realityWatchInbound} onClose={() => setRealityWatchInbound(null)} />

      <Modal
        title={
          cloneMoveState?.mode === 'clone'
            ? tx(`克隆入站 — ${cloneMoveState.inbound.remark}`, `Clone Inbound — ${cloneMoveState.inbound.remark}`)
            : tx(`迁移入站 — ${cloneMoveState?.inbound.remark ?? ''}`, `Migrate Inbound — ${cloneMoveState?.inbound.remark ?? ''}`)
        }
        open={!!cloneMoveState}
        onCancel={() => setCloneMoveState(null)}
        onOk={() => cloneMoveForm.submit()}
        confirmLoading={cloneMoveMutation.isPending}
        width={500}
      >
        {cloneMoveState && (
          <Form
            form={cloneMoveForm}
            layout="vertical"
            onFinish={(v) => cloneMoveMutation.mutate(v)}
            style={{ marginTop: 12 }}
          >
            <Alert
              type="info"
              showIcon
              style={{ marginBottom: 14 }}
              title={
                cloneMoveState.mode === 'clone'
                  ? tx('将在目标节点创建相同配置的新入站，并立即触发目标节点配置下发。', 'Creates a copy on the target node and reconciles immediately.')
                  : tx('将原子迁移该入站及其全部客户端绑定、Host 覆写规则至目标节点，并同时同步源/目标两个节点。', 'Atomically migrates this inbound, client bindings, and Host rules, reconciling both source and target nodes.')
              }
            />
            <Form.Item
              name="targetNodeId"
              label={tx('目标节点', 'Target Node')}
              rules={[{ required: true, message: tx('请选择目标节点', 'Select target node') }]}
            >
              <Select
                options={cloneMoveTargets(cloneMoveState.mode, cloneMoveState.inbound)
                  .map((n) => ({
                    value: n.id,
                    label: `${n.name} (${n.online ? tx('在线', 'Online') : tx('离线', 'Offline')})`,
                  }))}
              />
            </Form.Item>
            <div className="mcui-form-grid-2">
              <Form.Item name="port" label={tx('目标端口', 'Target Port')} rules={[{ required: true }]}>
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item name="remark" label={tx('备注', 'Remark')}>
                <Input />
              </Form.Item>
            </div>
            {cloneMoveState.mode === 'clone' && (
              <Space size={20}>
                <Form.Item name="copyClients" valuePropName="checked" style={{ marginBottom: 0 }}>
                  <Checkbox>{tx('同时复制客户端绑定', 'Copy client bindings')}</Checkbox>
                </Form.Item>
                <Form.Item name="copyHosts" valuePropName="checked" style={{ marginBottom: 0 }}>
                  <Checkbox>{tx('同时复制 Host 覆写规则', 'Copy Host override rules')}</Checkbox>
                </Form.Item>
              </Space>
            )}
          </Form>
        )}
      </Modal>
    </Space>
  );
}
