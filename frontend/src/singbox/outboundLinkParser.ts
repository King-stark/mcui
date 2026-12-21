import { tr } from '../i18n';
import type { SingboxOutbound } from './types';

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
  if (!cleaned) return fallback;
  return cleaned.slice(0, 48);
}

function parseUrlSafe(raw: string): URL {
  return new URL(raw.trim());
}

function buildTls(
  security: string,
  params: URLSearchParams,
  fallbackSni: string,
): Record<string, any> | undefined {
  const sec = (security || '').toLowerCase();
  if (sec !== 'tls' && sec !== 'reality') return undefined;

  const tls: Record<string, any> = {
    enabled: true,
    server_name: params.get('sni') || params.get('peer') || fallbackSni || '',
  };
  if (params.get('allowInsecure') === '1' || params.get('insecure') === '1') {
    tls.insecure = true;
  }
  const alpn = params.get('alpn');
  if (alpn) {
    tls.alpn = alpn
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
  }
  const fp = params.get('fp');
  if (fp) {
    tls.utls = { enabled: true, fingerprint: fp };
  }
  if (sec === 'reality') {
    tls.reality = {
      enabled: true,
      public_key: params.get('pbk') || '',
      short_id: params.get('sid') || '',
    };
    if (!tls.utls) {
      tls.utls = { enabled: true, fingerprint: 'chrome' };
    }
  }
  return tls;
}

function buildTransport(network: string, params: URLSearchParams): Record<string, any> | undefined {
  const net = (network || 'tcp').toLowerCase();
  if (net === 'tcp' || net === 'raw' || !net) return undefined;
  if (net === 'ws') {
    const host = params.get('host') || '';
    const path = params.get('path') || '/';
    return {
      type: 'ws',
      path,
      ...(host ? { headers: { Host: host } } : {}),
    };
  }
  if (net === 'grpc') {
    return {
      type: 'grpc',
      service_name: params.get('serviceName') || params.get('path') || '',
    };
  }
  if (net === 'httpupgrade') {
    const host = params.get('host') || '';
    return {
      type: 'httpupgrade',
      path: params.get('path') || '/',
      ...(host ? { host } : {}),
    };
  }
  if (net === 'http' || net === 'h2') {
    const host = params.get('host') || '';
    return {
      type: 'http',
      path: params.get('path') || '/',
      ...(host ? { host: host.split(',').map((s) => s.trim()).filter(Boolean) } : {}),
    };
  }
  return undefined;
}

export function parseShareLinkToSingboxOutbound(
  link: string,
  preferredTag?: string,
): SingboxOutbound {
  const trimmed = link.trim();
  if (!trimmed) throw new Error(tr('链接不能为空', 'Link cannot be empty'));

  const schemeMatch = /^([a-zA-Z0-9+.-]+):\/\//.exec(trimmed);
  if (!schemeMatch) throw new Error(tr('无法识别的分享链接格式', 'Unrecognized share link format'));
  const scheme = schemeMatch[1].toLowerCase();

  if (scheme === 'vmess') {
    const body = trimmed.slice('vmess://'.length);
    const json = JSON.parse(decodeBase64Flexible(body)) as Record<string, any>;
    const server = String(json.add || '').trim();
    const port = Number(json.port || 443);
    const uuid = String(json.id || '').trim();
    if (!server || !uuid) throw new Error(tr('VMess 链接缺少服务器或 UUID', 'VMess link is missing server or UUID'));
    const tag = sanitizeTag(preferredTag || String(json.ps || ''), `vmess-${server}`);
    const net = String(json.net || 'tcp').toLowerCase();
    const tlsEnabled = String(json.tls || '').toLowerCase() === 'tls';
    const ob: SingboxOutbound = {
      type: 'vmess',
      tag,
      server,
      server_port: port,
      uuid,
      security: String(json.scy || 'auto'),
      alter_id: Number(json.aid || 0),
    };
    if (tlsEnabled) {
      ob.tls = {
        enabled: true,
        server_name: String(json.sni || json.host || server),
        ...(json.fp ? { utls: { enabled: true, fingerprint: String(json.fp) } } : {}),
      };
    }
    if (net === 'ws') {
      ob.transport = {
        type: 'ws',
        path: String(json.path || '/'),
        ...(json.host ? { headers: { Host: String(json.host) } } : {}),
      };
    } else if (net === 'grpc') {
      ob.transport = { type: 'grpc', service_name: String(json.path || '') };
    } else if (net === 'httpupgrade') {
      ob.transport = {
        type: 'httpupgrade',
        path: String(json.path || '/'),
        ...(json.host ? { host: String(json.host) } : {}),
      };
    }
    return ob;
  }

  const u = parseUrlSafe(trimmed);
  const server = u.hostname.replace(/^\[|\]$/g, '');
  const explicitPort = u.port ? Number(u.port) : 0;
  const port = explicitPort || 443;
  const tag = sanitizeTag(preferredTag || u.hash.slice(1), `${scheme}-${server}`);

  if (scheme === 'vless') {
    const uuid = decodeURIComponentSafe(u.username);
    if (!server || !uuid) throw new Error(tr('VLESS 链接缺少服务器或 UUID', 'VLESS link is missing server or UUID'));
    const sec = u.searchParams.get('security') || 'none';
    const net = u.searchParams.get('type') || 'tcp';
    const flow = u.searchParams.get('flow') || '';
    const ob: SingboxOutbound = {
      type: 'vless',
      tag,
      server,
      server_port: port,
      uuid,
      ...(flow ? { flow } : {}),
    };
    const tls = buildTls(sec, u.searchParams, server);
    if (tls) ob.tls = tls;
    const transport = buildTransport(net, u.searchParams);
    if (transport) ob.transport = transport;
    return ob;
  }

  if (scheme === 'trojan') {
    const password = decodeURIComponentSafe(u.username);
    if (!server || !password) throw new Error(tr('Trojan 链接缺少服务器或密码', 'Trojan link is missing server or password'));
    const sec = u.searchParams.get('security') || 'tls';
    const net = u.searchParams.get('type') || 'tcp';
    const ob: SingboxOutbound = {
      type: 'trojan',
      tag,
      server,
      server_port: port,
      password,
    };
    const tls = buildTls(sec, u.searchParams, server);
    if (tls) ob.tls = tls;
    const transport = buildTransport(net, u.searchParams);
    if (transport) ob.transport = transport;
    return ob;
  }

  if (scheme === 'ss') {
    let method = '';
    let password = '';
    if (u.password) {
      method = decodeURIComponentSafe(u.username);
      password = decodeURIComponentSafe(u.password);
    } else if (u.username) {
      const decoded = decodeBase64Flexible(decodeURIComponentSafe(u.username));
      const idx = decoded.indexOf(':');
      if (idx > 0) {
        method = decoded.slice(0, idx);
        password = decoded.slice(idx + 1);
      }
    }
    if (!server || !method) throw new Error(tr('Shadowsocks 链接解析失败', 'Failed to parse Shadowsocks link'));
    return {
      type: 'shadowsocks',
      tag,
      server,
      server_port: port,
      method,
      password,
    };
  }

  if (scheme === 'hysteria2' || scheme === 'hy2') {
    const password = decodeURIComponentSafe(u.username);
    if (!server) throw new Error(tr('Hysteria2 链接缺少服务器', 'Hysteria2 link is missing server'));
    const ob: SingboxOutbound = {
      type: 'hysteria2',
      tag,
      server,
      server_port: port,
      password,
      tls: {
        enabled: true,
        server_name: u.searchParams.get('sni') || server,
        ...(u.searchParams.get('insecure') === '1' ? { insecure: true } : {}),
      },
    };
    const obfs = u.searchParams.get('obfs');
    const obfsPass = u.searchParams.get('obfs-password');
    if (obfs) {
      ob.obfs = { type: obfs, ...(obfsPass ? { password: obfsPass } : {}) };
    }
    return ob;
  }

  if (scheme === 'tuic') {
    const uuid = decodeURIComponentSafe(u.username);
    const password = decodeURIComponentSafe(u.password);
    if (!server || !uuid) throw new Error(tr('TUIC 链接缺少服务器或 UUID', 'TUIC link is missing server or UUID'));
    return {
      type: 'tuic',
      tag,
      server,
      server_port: port,
      uuid,
      password,
      congestion_control: u.searchParams.get('congestion_control') || 'bbr',
      tls: {
        enabled: true,
        server_name: u.searchParams.get('sni') || server,
        ...(u.searchParams.get('allow_insecure') === '1' || u.searchParams.get('insecure') === '1'
          ? { insecure: true }
          : {}),
        ...(u.searchParams.get('alpn')
          ? { alpn: u.searchParams.get('alpn')!.split(',').map((s) => s.trim()).filter(Boolean) }
          : { alpn: ['h3'] }),
      },
    };
  }

  if (scheme === 'socks' || scheme === 'socks5') {
    return {
      type: 'socks',
      version: '5',
      tag,
      server,
      server_port: explicitPort || 1080,
      ...(u.username ? { username: decodeURIComponentSafe(u.username) } : {}),
      ...(u.password ? { password: decodeURIComponentSafe(u.password) } : {}),
    };
  }

  if (scheme === 'http' || scheme === 'https') {
    return {
      type: 'http',
      tag,
      server,
      server_port: explicitPort || (scheme === 'https' ? 443 : 80),
      ...(u.username ? { username: decodeURIComponentSafe(u.username) } : {}),
      ...(u.password ? { password: decodeURIComponentSafe(u.password) } : {}),
      ...(scheme === 'https' ? { tls: { enabled: true, server_name: server } } : {}),
    };
  }

  throw new Error(tr(`暂不支持该协议链接: ${scheme}://`, `Unsupported protocol link: ${scheme}://`));
}

export function parseBatchSingboxLinks(rawText: string): {
  outbounds: SingboxOutbound[];
  errors: string[];
} {
  let content = rawText.trim();
  if (!content) return { outbounds: [], errors: [tr('请输入分享链接或订阅内容', 'Please enter share links or subscription content')] };

  if (!content.includes('://')) {
    try {
      content = decodeBase64Flexible(content);
    } catch {
      // keep raw
    }
  }

  const lines = content
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter((l) => Boolean(l) && !l.startsWith('#'));

  const outbounds: SingboxOutbound[] = [];
  const errors: string[] = [];

  lines.forEach((line, idx) => {
    try {
      outbounds.push(parseShareLinkToSingboxOutbound(line));
    } catch (err) {
      errors.push(
        tr(
          `第 ${idx + 1} 行: ${err instanceof Error ? err.message : '解析失败'}`,
          `Line ${idx + 1}: ${err instanceof Error ? err.message : 'Parse failed'}`,
        ),
      );
    }
  });

  return { outbounds, errors };
}
