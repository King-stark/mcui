import { useState } from 'react';
import { Alert, Button, Empty, Modal, Pagination, Select, Skeleton, Tag, message } from 'antd';
import { CopyOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { QRCodeSVG } from 'qrcode.react';
import { apiRequest, copyToClipboard, type SecuritySettings, type SubscriptionBundle } from '../api';
import { formatProtocolLabel } from '../cores';
import { useI18n, type TxFn } from '../i18n';
import type { Profile, ProfileDraft } from './model';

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
  const [format, setFormat] = useState<Format | 'auto'>('auto');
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
  const rows = preview.rows ?? [];
  const current = Math.min(page, Math.ceil(rows.length / pageSize) || 1);
  const notices = {
    active: tx('客户端有效', 'Active client'),
    disabled: tx('客户端已停用', 'Client disabled'),
    expired: tx('客户端已过期', 'Client expired'),
    exhausted: tx('流量已用尽', 'Quota exhausted'),
  };
  const reasons: Record<string, string> = {
    included: tx('已输出', 'Included'),
    excluded: tx('已排除', 'Excluded'),
    unsupported: tx('不支持此配置', 'Unsupported configuration'),
    missing_address: tx('缺少可用地址', 'No available address'),
    inbound_disabled: tx('入站已停用', 'Inbound disabled'),
    node_unavailable: tx('节点不可用', 'Node unavailable'),
    invalid_host_rule: tx('Host 规则地址无效', 'Invalid Host rule address'),
  };
  const included = rows.filter(row => row[format] === 'included').length;
  return <>
    <div className="mcui-inline-row" aria-live="polite">
      <strong>{tx('条目结果', 'Entry results')} · {rows.length}</strong>
      <Tag color={preview.status === 'active' ? 'success' : 'warning'}>{notices[preview.status] ?? preview.status}</Tag>
      <span>{tx(`已输出 ${included} 条`, `${included} included`)}</span>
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
          <CopyButton value={!error && !isFetching ? data?.output ?? '' : ''} label={tx('复制输出', 'Copy output')} />
        </div>
        {isFetching ? <Skeleton active /> : error || !data ? (
          <Alert type="error" showIcon title={tx('无法生成预览', 'Could not generate preview')} description={error?.message} />
        ) : <>
          {data.output && <div className="sub-meta">{tx('预览可能包含真实客户端凭据，请勿公开。', 'This preview may contain real client credentials. Keep it private.')}</div>}
          {data.output ? <pre className="code-box mono sc-output">{data.output}</pre>
            : <Alert showIcon type="warning" title={tx('当前格式没有输出', 'No output in this format')} />}
          <Results key={format} preview={data.preview} format={format} />
        </>}
      </div>
    </Modal>
  );
}
