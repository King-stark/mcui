import { useState, type ReactNode } from 'react';
import { Alert, Button, Checkbox, Empty, Input, Modal, Pagination, Select, Skeleton, Switch, Tabs, Tag, Typography, message } from 'antd';
import { CheckCircleFilled, CopyOutlined, DownloadOutlined, ReloadOutlined, SearchOutlined, SwapOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import type { Profile } from './subscriptions/model';
import { QRCodeSVG } from 'qrcode.react';
import {
  apiRequest, copyToClipboard, type ClientItem, type PreviewResult, type ShareLinkItem,
  type SubscriptionBundle, type SubscriptionPreviewRow,
} from './api';
import { formatProtocolLabel, getCoreDescriptor } from './cores';
import { useI18n, type TxFn } from './i18n';

const autoFormats = ['raw', 'clash', 'singbox'] as const;
const listFormats = ['surge', 'loon', 'qx'] as const;
type Format = typeof autoFormats[number] | typeof listFormats[number];
const pageSize = 8;

function selectDefaults(profiles: Profile[]) {
  return new Map((profiles ?? []).filter(p => p.isDefault).map(p => [p.clientId, p]));
}

export function useDefaultProfiles() {
  return useQuery({
    queryKey: ['subscription-profiles'],
    queryFn: ({ signal }) => apiRequest<Profile[]>('/api/subscriptions/profiles', { signal }),
    select: selectDefaults,
  });
}

function inboundLabel(id: number, tx: TxFn) {
  return id > 0 ? `#${id}` : tx('远程订阅', 'Remote subscription');
}

async function copy(value: string, tx: TxFn) {
  try {
    await copyToClipboard(value);
    message.success(tx('已复制', 'Copied'));
  } catch (e) {
    message.error(e instanceof Error ? e.message : tx('复制失败', 'Copy failed'));
  }
}

function PagedRows<T>({ rows, render }: { rows: T[]; render: (row: T, index: number) => ReactNode }) {
  const { tx } = useI18n();
  const [page, setPage] = useState(1);
  if (!rows.length) return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tx('没有匹配的条目', 'No matching entries')} />;
  const current = Math.min(page, Math.ceil(rows.length / pageSize));
  const start = (current - 1) * pageSize;
  return (
    <div className="sub-rows">
      {rows.slice(start, start + pageSize).map((row, i) => render(row, start + i))}
      <Pagination size="small" align="end" hideOnSinglePage showSizeChanger={false} current={current}
        pageSize={pageSize} total={rows.length} onChange={setPage} />
    </div>
  );
}

function NodeLink({ item }: { item: ShareLinkItem }) {
  const { tx } = useI18n();
  const [configMode, setConfigMode] = useState(false);
  const config = item.yamabikoConfig || item.clashConfig;
  const configLabel = item.yamabikoConfig ? 'Yamabiko TOML' : 'Clash YAML';
  const showConfig = !!config && (configMode || !item.link);
  const value = showConfig ? config : item.link;
  const label = showConfig ? configLabel : tx('分享链接', 'Share link');
  const core = getCoreDescriptor(item.coreType, tx);
  return (
    <div className="code-box sub-node">
      <div className="client-share-link-header">
        <div className="client-share-link-details">
          <strong>{item.inboundRemark || inboundLabel(item.inboundId, tx)}</strong>
          {item.nodeName && <Tag className="client-share-node-tag">{item.nodeName}</Tag>}
          {item.inboundId <= 0 && item.inboundRemark && <Tag>{tx('远程订阅', 'Remote subscription')}</Tag>}
          {item.coreType && <Tag color={core.tagColor}>{core.name}</Tag>}
          <Typography.Text type="secondary">
            {formatProtocolLabel(item.protocol || '')}{item.port > 0 ? ` :${item.port}` : ''}
          </Typography.Text>
        </div>
        {config && item.link && (
          <Button size="small" icon={<SwapOutlined />} onClick={() => setConfigMode(!configMode)}>
            {showConfig ? tx('分享链接', 'Share link') : configLabel}
          </Button>
        )}
      </div>
      {showConfig ? <pre className="mono">{value}</pre> : <span className="mono" title={item.link}>{item.link}</span>}
      <div className="sub-actions">
        {item.yamabikoConfig && (
          <Button size="small" icon={<DownloadOutlined />} download="yamabiko.toml"
            href={`data:application/toml;charset=utf-8,${encodeURIComponent(item.yamabikoConfig)}`}>
            yamabiko.toml
          </Button>
        )}
        <Button size="small" icon={<CopyOutlined />} onClick={() => copy(value, tx)}>{tx(`复制${label}`, `Copy ${label}`)}</Button>
      </div>
    </div>
  );
}

function PreviewRow({ row, labels, formats }: {
  row: SubscriptionPreviewRow;
  labels: Record<Format, string>;
  formats: readonly Format[];
}) {
  const { tx } = useI18n();
  const reasons: Record<PreviewResult, string> = {
    included: tx('已输出', 'Included'),
    excluded: tx('Host 规则排除', 'Excluded by Host rule'),
    unsupported: tx('不支持此配置', 'Unsupported configuration'),
    missing_address: tx('缺少所选地址族的公网 IP 或域名', 'No public address for this IP family or hostname'),
    inbound_disabled: tx('入站已停用', 'Inbound disabled'),
    node_unavailable: tx('节点已停用或不存在', 'Node disabled or missing'),
    invalid_host_rule: tx('Host 规则地址无效', 'Invalid Host rule address'),
  };
  const first = row[formats[0]];
  const common = first !== 'included' && formats.every((format) => row[format] === first);
  return (
    <div className="sub-preview-row">
      <div>
        <strong>{row.name || inboundLabel(row.inboundId, tx)}</strong>
        <div className="sub-meta">{[row.nodeName, formatProtocolLabel(row.protocol || ''), row.name && inboundLabel(row.inboundId, tx)].filter(Boolean).join(' · ')}</div>
      </div>
      {common ? <span className="sub-omission">{reasons[first]}</span> : formats.map((format) => (
        <span key={format} className="sub-result">
          <span className="sub-format-label">{labels[format]}</span>
          {row[format] === 'included' ? (
            <CheckCircleFilled className="sub-check" aria-label={`${labels[format]}: ${reasons.included}`} />
          ) : <span className="sub-omission">{reasons[row[format]]}</span>}
        </span>
      ))}
    </div>
  );
}

interface Props {
  client: ClientItem;
  subscriptionURL: (subId: string) => string;
  onClose: () => void;
}

export default function SubscriptionModal({ client, subscriptionURL, onClose }: Props) {
  const { tx } = useI18n();
  const [suffix, setSuffix] = useState(false);
  const [format, setFormat] = useState<Format | 'auto'>('auto');
  const [search, setSearch] = useState('');
  const [omissions, setOmissions] = useState(false);
  const [tab, setTab] = useState('preview');
  const profiles = useDefaultProfiles();
  const profile = profiles.data?.get(client.id);
  const profileLabel = profiles.isPending ? tx('正在加载默认方案…', 'Loading default profile…')
    : profiles.isError ? tx('无法加载默认方案', 'Could not load the default profile')
    : profile ? tx(`原订阅地址使用默认方案：${profile.name}`, `Default profile for this URL: ${profile.name}`)
    : tx('未设默认方案，原订阅地址使用全部授权入站。', 'No default profile. This URL uses all authorized inbounds.');
  const { data, isPending, isError, isFetching, refetch } = useQuery({
    queryKey: ['subscription-preview', client.id, suffix],
    queryFn: ({ signal }) => apiRequest<SubscriptionBundle>(
      `/api/clients/${client.id}/links?preview=1${suffix ? '&node_suffix=1' : ''}`, { signal },
    ),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const params = new URLSearchParams();
  if (format !== 'auto') params.set('format', format);
  if (suffix) params.set('node_suffix', '1');
  const url = subscriptionURL(data?.client.subId ?? client.subId) + (params.size ? `?${params}` : '');
  const preview = data?.preview;
  const rows = preview?.rows ?? [];
  const labels = { raw: tx('通用链接', 'Raw'), clash: 'Clash', singbox: 'sing-box', surge: 'Surge', loon: 'Loon', qx: 'Quantumult X' };
  const showLists = listFormats.some(f => f === format);
  const formats: readonly Format[] = showLists ? listFormats : autoFormats;
  const count = (f: Format) => rows.filter(row => row[f] === 'included').length;
  const query = search.trim().toLowerCase();
  const matches = (row: SubscriptionPreviewRow) =>
    [row.name, row.nodeName, formatProtocolLabel(row.protocol || ''), inboundLabel(row.inboundId, tx)].join(' ').toLowerCase().includes(query);
  const filtered = rows.filter(row => matches(row) && (!omissions || (format === 'auto'
    ? formats.some(f => row[f] !== 'included') : row[format] !== 'included')));
  const selectedCount = format === 'auto' ? null : count(format);
  // A sing-box-only entry has no exportable per-node text. Never offer an empty copy button.
  const links = (data?.linkItems ?? []).filter(item => item.link || item.clashConfig || item.yamabikoConfig);
  const notices = {
    active: profiles.isSuccess && !profile && !client.inboundIds?.length
      ? tx('尚未绑定入站，请先编辑客户端并分配入站。', 'Edit the client and assign inbounds first.')
      : tx('当前没有订阅条目，请检查订阅方案和入站授权。', 'No subscription entries. Check the profile and inbound authorizations.'),
    disabled: tx('客户端已停用，不输出订阅节点。', 'This client is disabled. No nodes are exported.'),
    expired: tx('客户端已过期，不输出订阅节点。', 'This client has expired. No nodes are exported.'),
    exhausted: tx('流量已用尽，不输出订阅节点。', 'Traffic quota exhausted. No nodes are exported.'),
  };
  const reload = tx('刷新预览', 'Refresh preview');
  return (
    <Modal open title={tx(`订阅预览 · ${client.email}`, `Subscription preview · ${client.email}`)}
      onCancel={onClose} footer={null} width={760} className="sub-modal">
      <div className="sub-hero">
        <div className="sub-qr"><QRCodeSVG value={url} size={128} marginSize={4} title={tx('订阅二维码', 'Subscription QR code')} /></div>
        <div className="sub-controls">
          <div className="sub-actions">
            <span style={{ overflowWrap: 'anywhere' }}>{profileLabel}</span>
            <Link to={`/subscriptions?clientId=${client.id}`}>{tx('管理订阅方案', 'Manage profiles')}</Link>
          </div>
          <div className="sub-actions">
            <Select aria-label={tx('订阅格式', 'Subscription format')} value={format} onChange={setFormat}
              options={[
                { value: 'auto', label: tx('自动识别客户端', 'Auto-detect client') },
                { value: 'raw', label: tx('通用链接 · Raw', 'Raw links') },
                { value: 'clash', label: 'Clash / Mihomo' },
                { value: 'singbox', label: 'sing-box' },
                ...listFormats.map(value => ({ value, label: `${labels[value]} · ${tx('节点列表', 'Node list')}` })),
              ]} />
            <Button type="primary" icon={<CopyOutlined />} onClick={() => copy(url, tx)}>{tx('复制订阅地址', 'Copy URL')}</Button>
          </div>
          <div className="code-box mono">{url}</div>
          <div className="sub-actions">
            <Switch id="sub-suffix" checked={suffix} onChange={setSuffix} size="small" />
            <label htmlFor="sub-suffix">{tx('重名入站添加节点名后缀', 'Append node names to duplicate remarks')}</label>
            <Button type="text" size="small" icon={<ReloadOutlined />} aria-label={reload} title={reload}
              loading={isFetching || profiles.isFetching} onClick={() => { refetch(); profiles.refetch(); }} />
          </div>
        </div>
      </div>
      {profiles.isSuccess && profile?.enabled === false ? (
        <Alert showIcon type="warning" title={tx('默认方案已停用，原订阅地址不输出任何条目。', 'The default profile is disabled. This URL returns no entries.')} />
      ) : isPending ? <Skeleton active /> : isError || !preview ? (
        <Alert showIcon type="error" title={tx('无法加载预览', 'Could not load preview')}
          action={<Button size="small" onClick={() => refetch()}>{tx('重试', 'Retry')}</Button>} />
      ) : !rows.length && (preview.status !== 'active' || !links.length) ? <Alert showIcon type="info" title={notices[preview.status]} /> : (
        <Tabs activeKey={!rows.length ? 'links' : links.length ? tab : 'preview'} onChange={setTab} items={[
          { key: 'preview', label: tx('格式对比', 'Formats'), disabled: !rows.length, children: (
            <div className="sub-rows">
              {showLists && (
                <div className="sub-meta">{tx('仅输出兼容的节点列表，不包含分流规则或策略组。自动识别不会选择这些格式。',
                  'These lists contain compatible nodes only, without rules or policy groups. Auto-detect does not select these formats.')}</div>
              )}
              {selectedCount === 0 && format !== 'auto' && (
                <Alert type="warning" showIcon title={tx(`当前没有可输出到 ${labels[format]} 的条目，请检查下方原因。`,
                  `No entries can be exported to ${labels[format]}. Check the reasons below.`)} />
              )}
              <div className="sub-actions">
                <Input allowClear prefix={<SearchOutlined />} value={search} onChange={e => setSearch(e.target.value)}
                  placeholder={tx('搜索名称、协议或入站 ID', 'Search name, protocol or inbound ID')} />
                <Checkbox checked={omissions} onChange={e => setOmissions(e.target.checked)}>
                  {format === 'auto' ? tx('仅看有遗漏的条目', 'Only entries with omissions')
                    : tx(`仅看 ${labels[format]} 未输出项`, `Only omitted from ${labels[format]}`)}
                </Checkbox>
              </div>
              <div className="sub-counts" aria-live="polite">
                <span>{tx(`显示 ${filtered.length} / ${rows.length} 条`, `Showing ${filtered.length} / ${rows.length}`)}</span>
                {formats.map(f => <strong key={f} className={format === f ? 'sub-selected' : ''}>{labels[f]} · {count(f)}</strong>)}
              </div>
              <PagedRows key={`${query}:${omissions}:${format}`} rows={filtered}
                render={(row, index) => <PreviewRow key={index} row={row} labels={labels} formats={formats} />} />
              <div className="sub-meta">{tx('按 Host 地址展开统计。勾选表示已生成该格式，不代表连接测试通过。筛选仅影响预览。',
                'Counts include expanded Host addresses. A check means generated, not tested for connectivity. Filters only affect this view.')}</div>
            </div>
          ) },
          { key: 'links', label: tx(`单节点分享 (${links.length})`, `Node links (${links.length})`), disabled: !links.length, children: (
            <div className="sub-rows">
              {links.some(item => item.yamabikoConfig) && (
                <Alert type="info" showIcon title={tx('首次使用请下载 Yamabiko TOML。tsubasa:// 不含隧道地址和 FEC 设置。',
                  'Download Yamabiko TOML for first use. tsubasa:// omits tunnel addresses and FEC settings.')} />
              )}
              <PagedRows rows={links} render={(item, i) => <NodeLink key={`${item.inboundId}-${i}`} item={item} />} />
            </div>
          ) },
        ]} />
      )}
    </Modal>
  );
}
