import { useState } from 'react';
import { Alert, Button, Checkbox, Empty, Input, Modal, Pagination, Select, Skeleton, Tabs, Tag, message } from 'antd';
import { CopyOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { QRCodeSVG } from 'qrcode.react';
import { apiRequest, copyToClipboard, type SecuritySettings, type SubscriptionBundle } from '../api';
import { formatProtocolLabel } from '../cores';
import { useI18n, type TxFn } from '../i18n';
import { hasClashOptions, type Profile, type ProfileDraft } from './model';

const formats = ['raw', 'clash', 'singbox', 'surge', 'loon', 'qx'] as const;
type Format = typeof formats[number];
function formatOptions(tx: TxFn) {
  const labels = {
    raw: tx('通用链接 · Raw', 'Raw links'), clash: 'Clash / Mihomo', singbox: 'sing-box',
    surge: 'Surge', loon: 'Loon', qx: 'Quantumult X',
  };
  return formats.map(value => ({ value, label: labels[value] }));
}

function CopyButton({ value, label }: { value: string; label: string }) {
  const { tx } = useI18n();
  return <Button icon={<CopyOutlined />} disabled={!value} onClick={async () => {
    try {
      await copyToClipboard(value);
      message.success(tx('已复制', 'Copied'));
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('复制失败', 'Copy failed'));
    }
  }}>{label}</Button>;
}

export function ShareModal({ profile, onClose }: { profile: Profile; onClose: () => void }) {
  const { tx } = useI18n();
  const [format, setFormat] = useState<Format | 'auto'>(hasClashOptions(profile.options) ? 'clash' : 'auto');
  const { data, isPending, error, refetch } = useQuery({
    queryKey: ['security-settings'],
    queryFn: () => apiRequest<SecuritySettings>('/api/settings/security'),
  });
  const base = data?.subBaseUrl?.trim().replace(/\/+$/, '') || window.location.origin;
  const path = data?.subPath?.trim().replace(/^\/+|\/+$/g, '') || 'sub';
  const url = `${base}/${path}/p/${encodeURIComponent(profile.shareId)}${format === 'auto' ? '' : `?format=${format}`}`;
  return (
    <Modal open className="sub-modal" title={tx(`分享订阅 · ${profile.name}`, `Share subscription · ${profile.name}`)}
      onCancel={onClose} footer={null} width={620}>
      {isPending ? <Skeleton active /> : error ? (
        <Alert type="error" showIcon title={error.message} action={<Button onClick={() => refetch()}>{tx('重试', 'Retry')}</Button>} />
      ) : <>
        {!profile.enabled && <Alert type="warning" showIcon title={tx('该订阅已停用，启用后地址才可用。', 'This URL will work once the profile is enabled.')} />}
        {hasClashOptions(profile.options) && format !== 'clash' && <Alert type="info" showIcon
          title={tx('分流和覆写仅随 Clash / Mihomo 格式下发。', 'Routing and overrides only apply to Clash / Mihomo output.')} />}
        <div className="sub-hero">
          <div className="sub-qr"><QRCodeSVG value={url} size={156} marginSize={4} title={tx('订阅二维码', 'Subscription QR code')} /></div>
          <div className="sub-controls">
            <div className="sub-actions">
              <Select aria-label={tx('订阅格式', 'Subscription format')} value={format} onChange={setFormat}
                options={[{ value: 'auto', label: tx('自动识别客户端', 'Auto-detect client') }, ...formatOptions(tx)]} />
              <CopyButton value={url} label={tx('复制订阅地址', 'Copy URL')} />
            </div>
            <div className="code-box mono">{url}</div>
            <div className="sub-meta">{tx('地址包含访问凭据，请仅分享给该客户端。', 'This URL contains credentials. Share it only with this client.')}</div>
          </div>
        </div>
      </>}
    </Modal>
  );
}

interface PreviewResponse {
  preview: NonNullable<SubscriptionBundle['preview']>;
  output: string;
}

function Results({ preview, format }: { preview: PreviewResponse['preview']; format: Format }) {
  const { tx } = useI18n();
  const [page, setPage] = useState(1);
  const pageSize = 8;
  const [search, setSearch] = useState('');
  const [omitted, setOmitted] = useState(false);
  const query = search.trim().toLowerCase();
  const all = preview.rows ?? [];
  const rows = all.filter(row => (!omitted || row[format] !== 'included') && (!query ||
    [row.name, row.nodeName, row.protocol, `#${row.inboundId}`].join(' ').toLowerCase().includes(query)));
  const current = Math.min(page, Math.ceil(rows.length / pageSize) || 1);
  const reasons: Record<string, string> = {
    included: tx('已输出', 'Included'),
    excluded: tx('已排除', 'Excluded'),
    unsupported: tx('不支持此配置', 'Unsupported configuration'),
    missing_address: tx('缺少可用地址', 'No available address'),
    inbound_disabled: tx('入站已停用', 'Inbound disabled'),
    node_unavailable: tx('节点不可用', 'Node unavailable'),
    invalid_host_rule: tx('Host 规则地址无效', 'Invalid Host rule address'),
  };
  return <div className="sub-rows">
    <div className="sub-actions">
      <Input allowClear placeholder={tx('搜索节点、名称、协议或入站 ID', 'Search node, name, protocol or inbound ID')}
        value={search} onChange={e => { setSearch(e.target.value); setPage(1); }} />
      <Checkbox checked={omitted} onChange={e => { setOmitted(e.target.checked); setPage(1); }}>{tx('只看未输出', 'Omitted only')}</Checkbox>
      <span className="sub-meta">{rows.length} / {all.length}</span>
    </div>
    {!rows.length && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tx('没有匹配的订阅条目', 'No matching entries')} />}
    {rows.slice((current - 1) * pageSize, current * pageSize).map((row, i) => {
      const status = row[format];
      return <div className="sc-result" key={i}>
        <div>
          <strong>{row.name || `#${row.inboundId}`}</strong>
          <div className="sub-meta">{[row.nodeName, formatProtocolLabel(row.protocol || ''), row.inboundId ? `#${row.inboundId}` : tx('远程订阅', 'Remote subscription')].filter(Boolean).join(' · ')}</div>
        </div>
        <Tag color={status === 'included' ? 'success' : 'warning'}>{reasons[status] ?? status}</Tag>
      </div>;
    })}
    <Pagination size="small" align="end" hideOnSinglePage showSizeChanger={false} pageSize={pageSize}
      current={current} total={rows.length} onChange={setPage} />
  </div>;
}

function PreviewContent({ data, format, routing }: { data: PreviewResponse; format: Format; routing: boolean }) {
  const { tx } = useI18n();
  const { output, preview } = data;
  const notices = {
    active: tx('客户端有效', 'Active client'), disabled: tx('客户端已停用', 'Client disabled'),
    expired: tx('客户端已过期', 'Client expired'), exhausted: tx('流量已用尽', 'Quota exhausted'),
  };
  const rows = preview.rows ?? [];
  const included = rows.filter(row => row[format] === 'included').length;
  // The server emits these top-level sections after proxies. Only use exact
  // section boundaries; never fall back to showing node credentials here.
  const start = format === 'clash' ? output.indexOf('\nproxy-groups:\n') : -1;
  const rules = start >= 0 ? output.indexOf('\nrules:\n', start) : -1;
  const sections = rules < 0 ? [] : [{ key: 'routing', label: tx('分流规则', 'Routing'), children: <div className="sub-rows">
    <pre className="code-box mono sc-output">{output.slice(rules + 1)}</pre>
    <details><summary>{tx('策略组与规则集地址', 'Policy groups and provider URLs')}</summary>
      <pre className="code-box mono sc-output">{output.slice(start + 1, rules)}</pre>
    </details>
  </div> }];
  return <>
    <div className="mcui-inline-row" aria-live="polite">
      <Tag color={preview.status === 'active' ? 'success' : 'warning'}>{notices[preview.status] ?? preview.status}</Tag>
      <strong>{tx(`已输出 ${included} / ${rows.length} 条`, `${included} / ${rows.length} included`)}</strong>
      {!included && <Tag color="warning">{tx('该格式无可用节点', 'No nodes in this format')}</Tag>}
    </div>
    <Tabs defaultActiveKey={routing && sections.length ? 'routing' : 'output'} items={[
      ...sections,
      { key: 'output', label: tx('完整输出', 'Full output'), children: output ? <pre className="code-box mono sc-output">{output}</pre>
        : <Alert showIcon type="warning" title={tx('当前格式没有输出', 'No output in this format')} /> },
      { key: 'results', label: tx(`节点检查 · ${rows.length - included} 未输出`, `Node check · ${rows.length - included} omitted`),
        children: <Results preview={preview} format={format} /> },
    ]} />
  </>;
}

export function PreviewModal({ draft, initialFormat, onClose }: {
  draft: ProfileDraft; initialFormat?: Format; onClose: () => void;
}) {
  const { tx } = useI18n();
  const [format, setFormat] = useState<Format>(initialFormat ?? 'raw');
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ['subscription-draft-preview', format, draft],
    queryFn: ({ signal }) => apiRequest<PreviewResponse>(`/api/subscriptions/preview?format=${format}`, {
      method: 'POST', body: JSON.stringify(draft), signal,
    }),
    retry: false, refetchOnWindowFocus: false, gcTime: 0,
  });
  return (
    <Modal open className="sub-modal" title={tx(`订阅预览 · ${draft.name}`, `Subscription preview · ${draft.name}`)}
      onCancel={onClose} footer={null} width={760}>
      <div className="sub-rows">
        {!draft.enabled && <Alert type="info" showIcon title={tx('仅预览启用后的效果，不会启用该订阅。', 'Previewing as enabled. The profile will stay disabled.')} />}
        <div className="sub-actions">
          <Select aria-label={tx('预览格式', 'Preview format')} value={format} options={formatOptions(tx)} onChange={setFormat} />
          <Button icon={<ReloadOutlined />} loading={isFetching} onClick={() => refetch()}>{tx('刷新预览', 'Refresh preview')}</Button>
          <CopyButton value={!error && !isFetching ? data?.output ?? '' : ''} label={tx('复制完整输出', 'Copy full output')} />
        </div>
        {isFetching ? <Skeleton active /> : error || !data ? (
          <Alert type="error" showIcon title={tx('无法生成预览', 'Could not generate preview')} description={error?.message} />
        ) : <>
          {data.output && <div className="sub-meta">{tx('预览可能包含真实客户端凭据，请勿公开。', 'This preview may contain real client credentials. Keep it private.')}</div>}
          <PreviewContent key={format} data={data} format={format} routing={hasClashOptions(draft.options)} />
        </>}
      </div>
    </Modal>
  );
}
