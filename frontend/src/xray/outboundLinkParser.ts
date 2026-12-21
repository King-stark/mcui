import type { XrayOutbound } from '../api';
import { tr } from '../i18n';

type Raw = Record<string, unknown>;

const XHTTP_STRING_KEYS = [
  'xPaddingBytes',
  'xPaddingKey',
  'xPaddingHeader',
  'xPaddingPlacement',
  'xPaddingMethod',
  'sessionIDPlacement',
  'sessionIDKey',
  'sessionIDTable',
  'sessionIDLength',
  'seqPlacement',
  'seqKey',
  'uplinkDataPlacement',
  'uplinkDataKey',
  'scMaxEachPostBytes',
  'scMinPostsIntervalMs',
  'scStreamUpServerSecs',
  'uplinkHTTPMethod',
] as const;

const XHTTP_LEGACY_ALIASES: Record<string, string> = {
  sessionPlacement: 'sessionIDPlacement',
  sessionKey: 'sessionIDKey',
};

const XHTTP_NUMBER_KEYS = [
  'scMaxBufferedPosts',
  'serverMaxHeaderBytes',
  'uplinkChunkSize',
] as const;

const XHTTP_BOOL_KEYS = ['xPaddingObfsMode', 'noSSEHeader', 'noGRPCHeader'] as const;
const XHTTP_OBJECT_KEYS = ['xmux', 'downloadSettings'] as const;
const HOST_LOCAL_KEYS = new Set(['dialerproxy', 'certificatefile', 'keyfile', 'masterkeylog']);

function decodeBase64Flexible(input: string): string {
  const normalized = input.trim().replace(/-/g, '+').replace(/_/g, '/');
  const pad = normalized.length % 4 === 0 ? '' : '='.repeat(4 - (normalized.length % 4));
  const bin = atob(normalized + pad);
  const bytes = Uint8Array.from(bin, (ch) => ch.charCodeAt(0));
  return new TextDecoder().decode(bytes);
}

function decodeURIComponentSafe(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

function sanitizeTag(raw: string, fallback: string): string {
  const cleaned = decodeURIComponentSafe(raw)
    .trim()
    .replace(/\s+/g, '-')
    .replace(/[^\w.-]/g, '-');
  if (!cleaned || cleaned === 'mcui-api') return fallback;
  return cleaned.slice(0, 48);
}

function asBool(s: string | null): boolean | undefined {
  if (s === null) return undefined;
  return s === 'true' || s === '1';
}

function firstParam(params: URLSearchParams, ...keys: string[]): string | null {
  for (const k of keys) {
    const v = params.get(k);
    if (v !== null && v !== '') return v;
  }
  return null;
}

function applyXhttpFromJson(xhttp: Raw, json: Raw): void {
  for (const k of XHTTP_STRING_KEYS) {
    if (typeof json[k] === 'string') xhttp[k] = json[k];
  }
  for (const [legacy, renamed] of Object.entries(XHTTP_LEGACY_ALIASES)) {
    if (xhttp[renamed] === undefined && typeof json[legacy] === 'string') {
      xhttp[renamed] = json[legacy];
    }
  }
  for (const k of XHTTP_NUMBER_KEYS) {
    if (typeof json[k] === 'number' || (k === 'uplinkChunkSize' && typeof json[k] === 'string')) {
      xhttp[k] = json[k];
    }
  }
  for (const k of XHTTP_BOOL_KEYS) {
    if (typeof json[k] === 'boolean') xhttp[k] = json[k];
  }
  for (const k of XHTTP_OBJECT_KEYS) {
    const v = json[k];
    if (v && typeof v === 'object' && !Array.isArray(v)) xhttp[k] = v;
  }
}

function applyXhttpFromParams(xhttp: Raw, params: URLSearchParams): void {
  const padAlt = params.get('x_padding_bytes');
  if (padAlt) xhttp.xPaddingBytes = padAlt;

  const extra = params.get('extra');
  if (extra) {
    try {
      const parsed = JSON.parse(extra) as Raw;
      applyXhttpFromJson(xhttp, parsed);
      if (parsed.headers && typeof parsed.headers === 'object') {
        xhttp.headers = parsed.headers;
      }
    } catch {
      // ignore malformed extra json
    }
  }
  for (const k of XHTTP_STRING_KEYS) {
    const v = params.get(k);
    if (v !== null && v !== '') xhttp[k] = v;
  }
  for (const k of XHTTP_NUMBER_KEYS) {
    const v = params.get(k);
    if (v !== null && v !== '') {
      xhttp[k] = k === 'uplinkChunkSize' && v.includes('-') ? v : Number(v) || 0;
    }
  }
  for (const k of XHTTP_BOOL_KEYS) {
    const v = params.get(k);
    if (v !== null && v !== '') xhttp[k] = asBool(v);
  }
  for (const [legacy, renamed] of Object.entries(XHTTP_LEGACY_ALIASES)) {
    if (xhttp[renamed] === undefined) {
      const v = params.get(legacy);
      if (v !== null && v !== '') xhttp[renamed] = v;
    }
  }
}

function buildStream(network: string, security: string): Raw {
  const stream: Raw = { network, security };
  switch (network) {
    case 'tcp':
      stream.tcpSettings = { header: { type: 'none' } };
      break;
    case 'kcp':
      stream.kcpSettings = {
        mtu: 1350,
        tti: 20,
        uplinkCapacity: 5,
        downlinkCapacity: 20,
        congestion: false,
      };
      break;
    case 'ws':
      stream.wsSettings = { path: '/', headers: {} };
      break;
    case 'grpc':
      stream.grpcSettings = { serviceName: '', authority: '', multiMode: false };
      break;
    case 'httpupgrade':
      stream.httpupgradeSettings = { path: '/', host: '' };
      break;
    case 'xhttp':
      stream.xhttpSettings = { path: '/', host: '', mode: 'auto' };
      break;
    default:
      stream.tcpSettings = { header: { type: 'none' } };
  }
  if (security === 'tls') {
    stream.tlsSettings = {
      serverName: '',
      alpn: [],
      fingerprint: '',
    };
  } else if (security === 'reality') {
    stream.realitySettings = {
      publicKey: '',
      fingerprint: 'chrome',
      serverName: '',
      shortId: '',
      spiderX: '/',
    };
  }
  return stream;
}

function applyTransportParams(stream: Raw, params: URLSearchParams): void {
  const network = String(stream.network || 'tcp');
  const host = params.get('host') ?? '';
  const path = params.get('path') ?? '/';
  switch (network) {
    case 'ws': {
      const ws = stream.wsSettings as Raw;
      ws.path = path;
      ws.headers = host ? { Host: host } : {};
      break;
    }
    case 'grpc': {
      const grpc = stream.grpcSettings as Raw;
      grpc.serviceName = params.get('serviceName') ?? params.get('path') ?? 'grpc';
      grpc.authority = params.get('authority') ?? '';
      grpc.multiMode = params.get('mode') === 'multi';
      break;
    }
    case 'httpupgrade': {
      const hu = stream.httpupgradeSettings as Raw;
      hu.host = host;
      hu.path = path;
      break;
    }
    case 'xhttp': {
      const xhttp = stream.xhttpSettings as Raw;
      xhttp.host = host;
      xhttp.path = path;
      if (params.get('mode')) xhttp.mode = params.get('mode');
      applyXhttpFromParams(xhttp, params);
      break;
    }
    case 'kcp': {
      const kcp = stream.kcpSettings as Raw;
      const mtu = Number(params.get('mtu'));
      if (Number.isInteger(mtu) && mtu >= 21) kcp.mtu = mtu;
      const tti = Number(params.get('tti'));
      if (Number.isInteger(tti) && tti >= 10 && tti <= 1000) kcp.tti = tti;
      break;
    }
    case 'tcp':
      if (params.get('headerType') === 'http' || params.get('type') === 'http') {
        (stream.tcpSettings as Raw).header = {
          type: 'http',
          request: {
            version: '1.1',
            method: 'GET',
            path: path.split(',').filter(Boolean),
            headers: host ? { Host: host.split(',').filter(Boolean) } : {},
          },
        };
      }
      break;
  }
}

function applySecurityParams(stream: Raw, params: URLSearchParams): void {
  if (stream.security === 'tls') {
    const tls = stream.tlsSettings as Raw;
    if (params.get('sni')) tls.serverName = params.get('sni');
    if (params.get('fp')) tls.fingerprint = params.get('fp');
    const alpn = params.get('alpn');
    if (alpn) tls.alpn = alpn.split(',').map((s) => s.trim()).filter(Boolean);
    if (params.get('ech')) tls.echConfigList = params.get('ech');
    if (params.get('vcn')) tls.verifyPeerCertByName = params.get('vcn');
    if (params.get('pcs')) tls.pinnedPeerCertSha256 = params.get('pcs');
    if (params.get('allowInsecure') === '1' || params.get('allowInsecure') === 'true') {
      tls.allowInsecure = true;
    }
  } else if (stream.security === 'reality') {
    const reality = stream.realitySettings as Raw;
    reality.serverName = params.get('sni') ?? '';
    reality.fingerprint = params.get('fp') ?? 'chrome';
    reality.publicKey = params.get('pbk') ?? '';
    reality.shortId = params.get('sid') ?? '';
    reality.spiderX = params.get('spx') || '/';
    if (params.get('pqv')) reality.mldsa65Verify = params.get('pqv');
  }
}

function applyFinalMaskParam(stream: Raw, params: URLSearchParams): void {
  const fm = params.get('fm');
  if (fm) {
    try {
      const parsed = JSON.parse(fm) as Raw;
      if (parsed && typeof parsed === 'object') {
        stream.finalmask = parsed;
      }
    } catch {
      // ignore invalid fm param
    }
  }
}

function applyObfsLocalPluginParams(params: URLSearchParams): void {
  if (params.get('headerType') || params.get('type') === 'http') return;
  const parts = (params.get('plugin') ?? '').split(';');
  if (parts[0] !== 'obfs-local') return;
  let obfs = '';
  let host = '';
  for (const part of parts.slice(1)) {
    const eq = part.indexOf('=');
    if (eq < 0) continue;
    const key = part.slice(0, eq);
    if (key === 'obfs') obfs = part.slice(eq + 1);
    else if (key === 'obfs-host') host = part.slice(eq + 1);
  }
  if (obfs !== 'http') return;
  params.set('type', 'tcp');
  params.set('headerType', 'http');
  if (host) params.set('host', host);
}

function dropHostLocalKeys(value: unknown): void {
  if (Array.isArray(value)) {
    value.forEach(dropHostLocalKeys);
    return;
  }
  if (!value || typeof value !== 'object') return;
  const obj = value as Raw;
  for (const key of Object.keys(obj)) {
    if (HOST_LOCAL_KEYS.has(key.toLowerCase())) delete obj[key];
    else dropHostLocalKeys(obj[key]);
  }
}

function parseVmessLink(link: string, preferredTag?: string): XrayOutbound | null {
  if (!link.startsWith('vmess://')) return null;
  const json = JSON.parse(decodeBase64Flexible(link.slice('vmess://'.length))) as Raw;
  const host = String(json.add || '').trim();
  const port = Number(json.port || 443);
  const id = String(json.id || '').trim();
  if (!host || !id) throw new Error(tr('VMess 链接缺少主机或 UUID', 'VMess link is missing host or UUID'));
  const network = String(json.net || 'tcp').toLowerCase();
  const security = json.tls === 'tls' ? 'tls' : 'none';
  const stream = buildStream(network, security);

  if (network === 'tcp' && json.type === 'http') {
    (stream.tcpSettings as Raw).header = {
      type: 'http',
      request: {
        version: '1.1',
        method: 'GET',
        path: String(json.path ?? '/').split(',').filter(Boolean),
        headers: json.host ? { Host: String(json.host).split(',').filter(Boolean) } : {},
      },
    };
  } else if (network === 'ws') {
    (stream.wsSettings as Raw).path = json.path ?? '/';
    (stream.wsSettings as Raw).headers = json.host ? { Host: json.host } : {};
  } else if (network === 'grpc') {
    (stream.grpcSettings as Raw).serviceName = json.path ?? 'grpc';
    (stream.grpcSettings as Raw).authority = json.authority ?? '';
    (stream.grpcSettings as Raw).multiMode = json.type === 'multi';
  } else if (network === 'httpupgrade') {
    (stream.httpupgradeSettings as Raw).host = json.host ?? '';
    (stream.httpupgradeSettings as Raw).path = json.path ?? '/';
  } else if (network === 'xhttp') {
    const xhttp = stream.xhttpSettings as Raw;
    xhttp.host = json.host ?? '';
    xhttp.path = json.path ?? '/';
    if (json.mode) xhttp.mode = json.mode;
    applyXhttpFromJson(xhttp, json);
  }
  if (typeof json.fm === 'string') {
    applyFinalMaskParam(stream, new URLSearchParams({ fm: json.fm }));
  }
  if (security === 'tls') {
    const tls = stream.tlsSettings as Raw;
    if (json.sni || json.host) tls.serverName = json.sni || json.host;
    if (json.fp) tls.fingerprint = json.fp;
    if (json.alpn) tls.alpn = String(json.alpn).split(',').map((s) => s.trim()).filter(Boolean);
    if (typeof json.ech === 'string' && json.ech) tls.echConfigList = json.ech;
    if (typeof json.vcn === 'string' && json.vcn) tls.verifyPeerCertByName = json.vcn;
    if (typeof json.pcs === 'string' && json.pcs) tls.pinnedPeerCertSha256 = json.pcs;
  }
  const rawScy = String(json.scy || 'auto');
  const userSecurity = rawScy === 'none' || rawScy === 'zero' ? 'auto' : rawScy;
  return {
    tag: sanitizeTag(preferredTag || String(json.ps || ''), `vmess-${port}`),
    protocol: 'vmess',
    settings: {
      vnext: [{ address: host, port, users: [{ id, security: userSecurity, level: 0 }] }],
    },
    streamSettings: stream,
  };
}

function parseVlessLink(link: string, preferredTag?: string): XrayOutbound | null {
  if (!link.startsWith('vless://')) return null;
  const url = new URL(link);
  const id = decodeURIComponentSafe(url.username);
  const host = url.hostname.replace(/^\[|\]$/g, '');
  const port = Number(url.port || 443);
  if (!id || !host) throw new Error(tr('VLESS 链接缺少服务器地址或 UUID', 'VLESS link is missing server address or UUID'));
  const params = url.searchParams;
  const network = (params.get('type') ?? 'tcp').toLowerCase();
  const security = (params.get('security') ?? 'none').toLowerCase();
  const stream = buildStream(network, security);
  applyTransportParams(stream, params);
  applySecurityParams(stream, params);
  applyFinalMaskParam(stream, params);
  const user: Raw = {
    id,
    encryption: params.get('encryption') ?? 'none',
    level: 0,
  };
  if (params.get('flow')) user.flow = params.get('flow');
  return {
    tag: sanitizeTag(preferredTag || url.hash.replace(/^#/, ''), `vless-${port}`),
    protocol: 'vless',
    settings: { vnext: [{ address: host, port, users: [user] }] },
    streamSettings: stream,
  };
}

function parseTrojanLink(link: string, preferredTag?: string): XrayOutbound | null {
  if (!link.startsWith('trojan://')) return null;
  const url = new URL(link);
  const password = decodeURIComponentSafe(url.username);
  const host = url.hostname.replace(/^\[|\]$/g, '');
  const port = Number(url.port || 443);
  if (!password || !host) throw new Error(tr('Trojan 链接缺少服务器地址或密码', 'Trojan link is missing server address or password'));
  const params = url.searchParams;
  const network = (params.get('type') ?? 'tcp').toLowerCase();
  const security = (params.get('security') ?? 'tls').toLowerCase();
  const stream = buildStream(network, security);
  applyTransportParams(stream, params);
  applySecurityParams(stream, params);
  applyFinalMaskParam(stream, params);
  return {
    tag: sanitizeTag(preferredTag || url.hash.replace(/^#/, ''), `trojan-${port}`),
    protocol: 'trojan',
    settings: { servers: [{ address: host, port, password, level: 0 }] },
    streamSettings: stream,
  };
}

function parseShadowsocksLink(link: string, preferredTag?: string): XrayOutbound | null {
  if (!link.startsWith('ss://')) return null;
  const hashIdx = link.indexOf('#');
  const remark = hashIdx >= 0 ? link.slice(hashIdx + 1) : '';
  const noHash = hashIdx >= 0 ? link.slice(0, hashIdx) : link;
  const qIdx = noHash.indexOf('?');
  const rawQuery = qIdx >= 0 ? noHash.slice(qIdx + 1) : '';
  const core = qIdx >= 0 ? noHash.slice(0, qIdx) : noHash;

  let userInfo: string;
  let host: string;
  let port = 8388;

  const atIdx = core.lastIndexOf('@');
  if (atIdx >= 0) {
    const rawUser = core.slice('ss://'.length, atIdx);
    userInfo = rawUser.includes(':')
      ? decodeURIComponentSafe(rawUser)
      : decodeBase64Flexible(rawUser);
    const parsedAddr = new URL(`http://${core.slice(atIdx + 1).replace(/\/+$/, '')}`);
    host = parsedAddr.hostname.replace(/^\[|\]$/g, '');
    port = Number(parsedAddr.port || 8388);
  } else {
    const decoded = decodeBase64Flexible(core.slice('ss://'.length));
    const at = decoded.lastIndexOf('@');
    if (at < 0) throw new Error(tr('Shadowsocks 链接格式无效', 'Invalid Shadowsocks link format'));
    userInfo = decoded.slice(0, at);
    const parsedAddr = new URL(`http://${decoded.slice(at + 1)}`);
    host = parsedAddr.hostname.replace(/^\[|\]$/g, '');
    port = Number(parsedAddr.port || 8388);
  }
  const sep = userInfo.indexOf(':');
  if (sep <= 0) throw new Error(tr('Shadowsocks 链接缺少加密方式或密码', 'Shadowsocks link is missing cipher method or password'));
  const method = userInfo.slice(0, sep);
  const password = userInfo.slice(sep + 1);

  const params = new URLSearchParams(rawQuery);
  applyObfsLocalPluginParams(params);
  const hasStreamParams =
    params.has('type') || params.has('security') || params.has('headerType') || params.has('fm');
  const out: XrayOutbound = {
    tag: sanitizeTag(preferredTag || remark, `ss-${port}`),
    protocol: 'shadowsocks',
    settings: { servers: [{ address: host, port, method, password, level: 0 }] },
  };
  if (hasStreamParams) {
    const network = (params.get('type') ?? 'tcp').toLowerCase();
    const security = (params.get('security') ?? 'none').toLowerCase();
    const stream = buildStream(network, security);
    applyTransportParams(stream, params);
    applySecurityParams(stream, params);
    applyFinalMaskParam(stream, params);
    out.streamSettings = stream;
  }
  return out;
}

function parseHysteria2Link(link: string, preferredTag?: string): XrayOutbound | null {
  if (!link.startsWith('hysteria2://') && !link.startsWith('hy2://')) return null;
  const url = new URL(link);
  const auth = decodeURIComponentSafe(url.username);
  const address = url.hostname.replace(/^\[|\]$/g, '');
  const port = Number(url.port || 443);
  if (!address) throw new Error(tr('Hysteria2 链接缺少服务器地址', 'Hysteria2 link is missing server address'));
  const params = url.searchParams;
  const alpn = params.get('alpn');
  const stream: Raw = {
    network: 'hysteria',
    security: 'tls',
    hysteriaSettings: {
      version: 2,
      auth,
      udpIdleTimeout: 60,
    },
    tlsSettings: {
      serverName: params.get('sni') ?? '',
      alpn: alpn ? alpn.split(',').map((s) => s.trim()).filter(Boolean) : ['h3'],
      fingerprint: params.get('fp') ?? '',
      ...(params.get('ech') ? { echConfigList: params.get('ech') } : {}),
      ...(params.get('vcn') ? { verifyPeerCertByName: params.get('vcn') } : {}),
      ...(params.get('pinSHA256') ? { pinnedPeerCertSha256: params.get('pinSHA256') } : {}),
      ...(params.get('insecure') === '1' || params.get('allowInsecure') === '1'
        ? { allowInsecure: true }
        : {}),
    },
  };
  applyFinalMaskParam(stream, params);
  const obfs = (params.get('obfs') ?? '').toLowerCase();
  const obfsPass = firstParam(params, 'obfs-password', 'obfs_password', 'obfsPassword');
  if ((obfs === 'salamander' || obfs === 'gecko') && obfsPass) {
    const fm = (stream.finalmask as Raw) ?? {};
    const udp = Array.isArray(fm.udp) ? [...(fm.udp as Raw[])] : [];
    udp.push({ type: 'salamander', settings: { password: obfsPass } });
    fm.udp = udp;
    stream.finalmask = fm;
  }
  const mport = firstParam(params, 'mport');
  if (mport) {
    const fm = (stream.finalmask as Raw) ?? {};
    const udp = Array.isArray(fm.udp) ? [...(fm.udp as Raw[])] : [];
    udp.push({
      type: 'udphop',
      settings: { mode: 'intervalremote', interval: '5-10', remotePorts: mport },
    });
    fm.udp = udp;
    stream.finalmask = fm;
  }
  return {
    tag: sanitizeTag(preferredTag || url.hash.replace(/^#/, ''), `hy2-${port}`),
    protocol: 'hysteria',
    settings: { address, port, version: 2 },
    streamSettings: stream,
  };
}

function parseWireguardLink(link: string, preferredTag?: string): XrayOutbound | null {
  if (!link.startsWith('wireguard://') && !link.startsWith('wg://')) return null;
  const url = new URL(link);
  const secretKey = decodeURIComponentSafe(url.username);
  const params = url.searchParams;
  const host = url.hostname;
  const port = url.port;
  const endpoint = host ? (port ? `${host}:${port}` : host) : '';
  const address = (firstParam(params, 'address', 'ip') ?? '')
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
  const allowedRaw = firstParam(params, 'allowedips', 'allowed_ips');
  const allowedIPs = allowedRaw
    ? allowedRaw.split(',').map((s) => s.trim()).filter(Boolean)
    : ['0.0.0.0/0', '::/0'];

  const peer: Raw = {
    publicKey: firstParam(params, 'publickey', 'publicKey', 'public_key', 'peerPublicKey') ?? '',
    endpoint,
    allowedIPs,
  };
  const psk = firstParam(params, 'presharedkey', 'preshared_key', 'pre-shared-key', 'psk');
  if (psk) peer.preSharedKey = psk;
  const keepAliveRaw = firstParam(params, 'keepalive', 'persistentkeepalive', 'persistent_keepalive');
  if (keepAliveRaw !== null && Number.isFinite(Number(keepAliveRaw))) {
    peer.keepAlive = Number(keepAliveRaw);
  }
  const settings: Raw = { secretKey, address, peers: [peer] };
  const mtuRaw = firstParam(params, 'mtu');
  if (mtuRaw !== null && Number.isFinite(Number(mtuRaw))) settings.mtu = Number(mtuRaw);
  const reservedRaw = firstParam(params, 'reserved');
  if (reservedRaw) {
    const reserved = reservedRaw
      .split(',')
      .map((s) => Number(s.trim()))
      .filter((n) => Number.isFinite(n));
    if (reserved.length > 0) settings.reserved = reserved;
  }
  return {
    tag: sanitizeTag(preferredTag || url.hash.replace(/^#/, ''), 'wg-outbound'),
    protocol: 'wireguard',
    settings,
  };
}

function parseSocksOrHttpLink(link: string, preferredTag?: string): XrayOutbound | null {
  const url = new URL(link);
  const scheme = url.protocol.replace(/:$/, '').toLowerCase();
  if (!['socks', 'socks5', 'http', 'https'].includes(scheme)) return null;
  const proto = scheme === 'socks5' ? 'socks' : scheme === 'https' ? 'http' : scheme;
  const host = url.hostname.replace(/^\[|\]$/g, '');
  const port = Number(url.port || (proto === 'socks' ? 1080 : 8080));
  if (!host) throw new Error(tr(`${proto.toUpperCase()} 链接缺少主机名`, `${proto.toUpperCase()} link is missing hostname`));
  const srv: Raw = { address: host, port };
  if (url.username || url.password) {
    srv.users = [
      {
        user: decodeURIComponentSafe(url.username),
        pass: decodeURIComponentSafe(url.password),
      },
    ];
  }
  const out: XrayOutbound = {
    tag: sanitizeTag(preferredTag || url.hash.replace(/^#/, ''), `${proto}-${port}`),
    protocol: proto,
    settings: { servers: [srv] },
  };
  if (scheme === 'https') {
    out.streamSettings = { network: 'tcp', security: 'tls' };
  }
  return out;
}

export function parseShareLinkToOutbound(rawLink: string, preferredTag?: string): XrayOutbound {
  const link = rawLink.trim();
  if (!link) throw new Error(tr('请输入分享链接', 'Please enter a share link'));

  const out =
    parseVmessLink(link, preferredTag) ??
    parseVlessLink(link, preferredTag) ??
    parseTrojanLink(link, preferredTag) ??
    parseShadowsocksLink(link, preferredTag) ??
    parseHysteria2Link(link, preferredTag) ??
    parseWireguardLink(link, preferredTag) ??
    parseSocksOrHttpLink(link, preferredTag);

  if (!out) {
    throw new Error(
      tr(
        '无法识别的链接格式，支持 vless:// vmess:// trojan:// ss:// hy2:// wireguard:// socks5:// socks:// http://',
        'Unrecognized link format. Supported: vless:// vmess:// trojan:// ss:// hy2:// wireguard:// socks5:// socks:// http://',
      ),
    );
  }
  dropHostLocalKeys(out);
  return out;
}

export function parseBatchShareLinks(rawText: string): {
  outbounds: XrayOutbound[];
  errors: string[];
} {
  let lines = rawText
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean);

  // Support base64-encoded subscription blocks (e.g. from 3x-ui /sub/)
  if (lines.length === 1 && !lines[0].includes('://')) {
    try {
      const decoded = decodeBase64Flexible(lines[0]);
      if (decoded.includes('://')) {
        lines = decoded
          .split(/\r?\n/)
          .map((l) => l.trim())
          .filter(Boolean);
      }
    } catch {
      // keep single line to report normal parse error
    }
  }

  const outbounds: XrayOutbound[] = [];
  const errors: string[] = [];
  lines.forEach((line, idx) => {
    try {
      outbounds.push(parseShareLinkToOutbound(line));
    } catch (e) {
      const detail = e instanceof Error ? e.message : tr('解析失败', 'Parse failed');
      errors.push(tr(`第 ${idx + 1} 行：${detail}`, `Line ${idx + 1}: ${detail}`));
    }
  });
  return { outbounds, errors };
}
