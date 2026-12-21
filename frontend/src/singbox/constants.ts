import { tr, type TxFn } from '../i18n';
import type { SingboxDnsConfig, SingboxRouteRule, SingboxRuleSet } from './types';

export function getSingboxOutboundProtocols(tx: TxFn = tr) {
  return [
    { value: 'direct', label: tx('direct (直连)', 'direct (Direct)') },
    { value: 'block', label: tx('block (阻断)', 'block (Block)') },
    { value: 'vless', label: 'vless' },
    { value: 'vmess', label: 'vmess' },
    { value: 'trojan', label: 'trojan' },
    { value: 'shadowsocks', label: 'shadowsocks' },
    { value: 'hysteria2', label: 'hysteria2' },
    { value: 'tuic', label: 'tuic' },
    { value: 'anytls', label: 'anytls' },
    { value: 'socks', label: 'SOCKS5' },
    { value: 'http', label: 'http' },
  ];
}

export const SINGBOX_OUTBOUND_PROTOCOLS = getSingboxOutboundProtocols();

export const SINGBOX_PROTOCOL_COLOR: Record<string, string> = {
  vless: 'blue',
  vmess: 'cyan',
  trojan: 'purple',
  shadowsocks: 'geekblue',
  hysteria2: 'magenta',
  tuic: 'volcano',
  anytls: 'lime',
  socks: 'gold',
  http: 'gold',
  wireguard: 'orange',
  urltest: 'processing',
  selector: 'processing',
  direct: 'green',
  block: 'red',
};

export function getSingboxTransports(tx: TxFn = tr) {
  return [
    { value: '', label: tx('默认 (TCP / 无传输层)', 'Default (TCP / None)') },
    { value: 'ws', label: 'WebSocket (ws)' },
    { value: 'grpc', label: 'gRPC (grpc)' },
    { value: 'httpupgrade', label: 'HTTPUpgrade (httpupgrade)' },
    { value: 'http', label: 'HTTP (http)' },
  ];
}

export const SINGBOX_TRANSPORTS = getSingboxTransports();

export const SINGBOX_FINGERPRINTS = [
  { value: 'chrome', label: 'chrome' },
  { value: 'firefox', label: 'firefox' },
  { value: 'safari', label: 'safari' },
  { value: 'ios', label: 'ios' },
  { value: 'android', label: 'android' },
  { value: 'edge', label: 'edge' },
  { value: 'random', label: 'random' },
];

export const SINGBOX_SS_METHODS = [
  '2022-blake3-aes-128-gcm',
  '2022-blake3-aes-256-gcm',
  '2022-blake3-chacha20-poly1305',
  'aes-128-gcm',
  'aes-256-gcm',
  'chacha20-ietf-poly1305',
  'none',
].map((m) => ({ value: m, label: m }));

export function getSingboxRuleActions(tx: TxFn = tr) {
  return [
    { value: 'route', label: tx('route (路由至出站)', 'route (Route to Outbound)') },
    { value: 'reject', label: tx('reject (拒绝连接)', 'reject (Reject Connection)') },
    { value: 'sniff', label: tx('sniff (协议嗅探)', 'sniff (Protocol Sniff)') },
    { value: 'hijack-dns', label: tx('hijack-dns (劫持 DNS)', 'hijack-dns (Hijack DNS)') },
    { value: 'resolve', label: tx('resolve (解析域名)', 'resolve (Resolve Domain)') },
  ];
}

export const SINGBOX_RULE_ACTIONS = getSingboxRuleActions();

export function getSingboxDnsStrategies(tx: TxFn = tr) {
  return [
    { value: '', label: tx('默认', 'Default') },
    { value: 'prefer_ipv4', label: tx('prefer_ipv4 (优先 IPv4)', 'prefer_ipv4 (Prefer IPv4)') },
    { value: 'prefer_ipv6', label: tx('prefer_ipv6 (优先 IPv6)', 'prefer_ipv6 (Prefer IPv6)') },
    { value: 'ipv4_only', label: tx('ipv4_only (仅 IPv4)', 'ipv4_only (IPv4 Only)') },
    { value: 'ipv6_only', label: tx('ipv6_only (仅 IPv6)', 'ipv6_only (IPv6 Only)') },
  ];
}

export const SINGBOX_DNS_STRATEGIES = getSingboxDnsStrategies();

export function getSingboxDnsServerTypes(tx: TxFn = tr) {
  return [
    { value: 'local', label: tx('local (系统本地 DNS)', 'local (System Local DNS)') },
    { value: 'udp', label: 'udp (UDP DNS)' },
    { value: 'tcp', label: 'tcp (TCP DNS)' },
    { value: 'tls', label: 'tls (DoT)' },
    { value: 'https', label: 'https (DoH)' },
    { value: 'quic', label: 'quic (DoQ)' },
    { value: 'h3', label: 'h3 (DoH3)' },
    { value: 'fakeip', label: 'fakeip' },
    { value: 'hosts', label: 'hosts' },
    { value: 'dhcp', label: 'dhcp' },
  ];
}

export const SINGBOX_DNS_SERVER_TYPES = getSingboxDnsServerTypes();

export function getSingboxRulePresets(tx: TxFn = tr): {
  key: string;
  label: string;
  rule: SingboxRouteRule;
  requiredRuleSet?: SingboxRuleSet;
}[] {
  return [
    {
      key: 'sniff',
      label: tx('协议嗅探 (sniff)', 'Protocol Sniff (sniff)'),
      rule: { action: 'sniff' },
    },
    {
      key: 'hijack-dns',
      label: tx('劫持 DNS (hijack-dns)', 'Hijack DNS (hijack-dns)'),
      rule: { protocol: ['dns'], action: 'hijack-dns' },
    },
    {
      key: 'block-bt',
      label: tx('拦截 BitTorrent', 'Block BitTorrent'),
      rule: { protocol: ['bittorrent'], action: 'reject' },
    },
    {
      key: 'block-private',
      label: tx('拦截私有 IP (防内网穿透)', 'Block Private IP (Anti-Intranet Probe)'),
      rule: { ip_is_private: true, action: 'reject' },
    },
    {
      key: 'block-ads',
      label: tx('拦截广告 (SRS)', 'Block Ads (SRS)'),
      rule: { rule_set: ['geosite-category-ads-all'], action: 'reject' },
      requiredRuleSet: {
        tag: 'geosite-category-ads-all',
        type: 'remote',
        format: 'binary',
        url: 'https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-category-ads-all.srs',
        update_interval: '1d',
      },
    },
    {
      key: 'direct-cn',
      label: tx('中国域名与 IP 直连 (SRS)', 'Direct China Domains & IPs (SRS)'),
      rule: { rule_set: ['geosite-cn', 'geoip-cn'], action: 'route', outbound: 'direct' },
      requiredRuleSet: {
        tag: 'geosite-cn',
        type: 'remote',
        format: 'binary',
        url: 'https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-cn.srs',
        update_interval: '1d',
      },
    },
  ];
}

export const SINGBOX_RULE_PRESETS = getSingboxRulePresets();

export function getSingboxSrsPresets(tx: TxFn = tr): { label: string; ruleSet: SingboxRuleSet }[] {
  return [
    {
      label: tx('geosite-cn (中国域名)', 'geosite-cn (China Domains)'),
      ruleSet: {
        tag: 'geosite-cn',
        type: 'remote',
        format: 'binary',
        url: 'https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-cn.srs',
        update_interval: '1d',
      },
    },
    {
      label: tx('geoip-cn (中国 IP)', 'geoip-cn (China IPs)'),
      ruleSet: {
        tag: 'geoip-cn',
        type: 'remote',
        format: 'binary',
        url: 'https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/geoip-cn.srs',
        update_interval: '1d',
      },
    },
    {
      label: tx('geosite-category-ads-all (广告拦截)', 'geosite-category-ads-all (Ad Blocking)'),
      ruleSet: {
        tag: 'geosite-category-ads-all',
        type: 'remote',
        format: 'binary',
        url: 'https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-category-ads-all.srs',
        update_interval: '1d',
      },
    },
    {
      label: 'geosite-openai (OpenAI)',
      ruleSet: {
        tag: 'geosite-openai',
        type: 'remote',
        format: 'binary',
        url: 'https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-openai.srs',
        update_interval: '1d',
      },
    },
    {
      label: 'geosite-youtube (YouTube)',
      ruleSet: {
        tag: 'geosite-youtube',
        type: 'remote',
        format: 'binary',
        url: 'https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-youtube.srs',
        update_interval: '1d',
      },
    },
  ];
}

export const SINGBOX_SRS_PRESETS = getSingboxSrsPresets();

export function getSingboxDnsPresets(tx: TxFn = tr): { label: string; config: SingboxDnsConfig }[] {
  return [
    {
      label: tx('系统本地 DNS (默认)', 'System Local DNS (Default)'),
      config: {
        servers: [{ type: 'local', tag: 'local' }],
        final: 'local',
      },
    },
    {
      label: 'Cloudflare + Google DoH',
      config: {
        servers: [
          { tag: 'cf-doh', type: 'https', server: '1.1.1.1', server_port: 443 },
          { tag: 'google-doh', type: 'https', server: '8.8.8.8', server_port: 443 },
          { tag: 'local', type: 'local' },
        ],
        final: 'cf-doh',
        strategy: 'prefer_ipv4',
      },
    },
    {
      label: tx('纯 IPv4 优先 (1.1.1.1 UDP)', 'IPv4 Only (1.1.1.1 UDP)'),
      config: {
        servers: [
          { tag: 'dns-1111', type: 'udp', server: '1.1.1.1', server_port: 53 },
          { tag: 'local', type: 'local' },
        ],
        final: 'dns-1111',
        strategy: 'ipv4_only',
      },
    },
  ];
}

export const SINGBOX_DNS_PRESETS = getSingboxDnsPresets();
