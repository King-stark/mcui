import { useState } from 'react';
import { Alert, Button, Card, Empty, InputNumber, Modal, Segmented, Space, Typography, message } from 'antd';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { apiRequest, formatSpeed } from './api';
import { useI18n } from './i18n';

type Metric = 'cpu' | 'memory' | 'disk' | 'upload' | 'download';
type Point = { timestamp: number; samples: number } & Record<Metric, number | null>;
interface History { series: Point[]; retentionDays: number; stepMs: number }

function Plot({ data, metrics }: { data: History; metrics: { key: Metric; label: string; color: string }[] }) {
  const { tx } = useI18n();
  const [cursor, setCursor] = useState<number | null>(null);
  const points = data.series;
  const speed = metrics[0].key === 'upload';
  const upper = speed ? Math.max(1, ...points.flatMap((p) => [p.upload ?? 0, p.download ?? 0])) : 100;
  const format = (v: number | null) => v === null ? '—' : speed ? formatSpeed(v) : `${v.toFixed(1)}%`;
  const x = (i: number) => 8 + i * 584 / (points.length - 1);
  const y = (value: number) => 128 - Math.min(value / upper, 1) * 120;
  const stamp = (p: Point) => new Date(p.timestamp).toISOString().slice(5, 16).replace('T', ' ');
  const index = cursor ?? Math.max(0, points.map((p) => p.samples > 0).lastIndexOf(true));
  const active = points[index];
  return <div style={{ width: '100%' }}>
    <Space wrap size={[16, 4]} aria-live="polite">
      {metrics.map(({ key, color, label }) => <span key={key}><span style={{ color }}>● </span>{label} <strong>{format(active[key])}</strong></span>)}
    </Space>
    <div style={{ display: 'flex', alignItems: 'stretch', gap: 6 }}>
      <div style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', fontSize: 11 }}>
        {[upper, upper / 2, 0].map((value) => <span key={value}>{format(value)}</span>)}
      </div>
      <svg width="100%" height="136" style={{ minWidth: 0, touchAction: 'pan-y' }} viewBox="0 0 600 136" preserveAspectRatio="none"
        role="slider" tabIndex={0} aria-label={tx('性能时段，左右键浏览', 'Performance interval, use left and right keys')}
        aria-valuemin={0} aria-valuemax={points.length - 1} aria-valuenow={index} aria-valuetext={stamp(active)}
        onKeyDown={(event) => {
          if (!['ArrowRight', 'ArrowLeft', 'Home', 'End'].includes(event.key)) return;
          event.preventDefault();
          const next = event.key === 'Home' ? 0 : event.key === 'End' ? points.length - 1 : index + (event.key === 'ArrowRight' ? 1 : -1);
          setCursor(Math.max(0, Math.min(points.length - 1, next)));
        }}
        onPointerMove={(event) => {
          const rect = event.currentTarget.getBoundingClientRect();
          const fraction = ((event.clientX - rect.left) * 600 / rect.width - 8) / 584;
          setCursor(Math.max(0, Math.min(points.length - 1, Math.round(fraction * (points.length - 1)))));
        }}>
        {[8, 68, 128].map((v) => <line key={v} x1={8} x2={592} y1={v} y2={v} stroke="currentColor" opacity={0.14} />)}
        <line x1={x(index)} x2={x(index)} y1={6} y2={130} stroke="currentColor" opacity={0.4} strokeDasharray="4 3" />
        {metrics.map(({ key, color }) => <g key={key} stroke={color} fill={color}>
          {points.map((p, i) => {
            const v = p[key];
            if (v === null) return null;
            const prior = points[i - 1]?.[key];
            return <g key={i}>
              {prior != null && <line x1={x(i - 1)} x2={x(i)} y1={y(prior)} y2={y(v)} strokeWidth={2} vectorEffect="non-scaling-stroke" />}
              <circle cx={x(i)} cy={y(v)} r={index === i ? 4 : 1.5} />
            </g>;
          })}
        </g>)}
      </svg>
    </div>
    <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11 }}><span>{stamp(points[0])}</span><span>{stamp(points[points.length - 1])}</span></div>
    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
      {stamp(active)} UTC · {data.stepMs / 3600000}h · {tx(`${active.samples} 次采样`, `${active.samples} samples`)}
    </Typography.Text>
  </div>;
}

export default function NodePerformance({ nodeId }: { nodeId: number }) {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const [period, setPeriod] = useState('24h');
  const [network, setNetwork] = useState(false);
  const [days, setDays] = useState<number | null>(null);
  const history = useQuery({
    queryKey: ['node-performance', nodeId, period],
    queryFn: () => apiRequest<History>(`/api/nodes/${nodeId}/performance?range=${period}`),
    refetchInterval: 60_000,
  });
  const save = useMutation({
    mutationFn: () => apiRequest<number>('/api/settings/performance', { method: 'PUT', body: JSON.stringify({ retentionDays: days }) }),
    onSuccess: () => { setDays(null); qc.invalidateQueries({ queryKey: ['node-performance'] }); message.success(tx('已保存', 'Saved')); },
    onError: (error: Error) => message.error(error.message),
  });
  const metrics: { key: Metric; label: string; color: string }[] = network ? [
    { key: 'upload', label: tx('上行', 'Upload'), color: '#18ac82' },
    { key: 'download', label: tx('下行', 'Download'), color: '#488dff' },
  ] : [
    { key: 'cpu', label: 'CPU', color: '#488dff' },
    { key: 'memory', label: tx('内存', 'Memory'), color: '#18ac82' },
    { key: 'disk', label: tx('磁盘', 'Disk'), color: '#ee9636' },
  ];
  return <Card className="mcui-card" size="small" title={tx('性能历史', 'Performance history')}
    extra={history.data && <Button type="link" size="small" onClick={() => setDays(history.data!.retentionDays)}>{tx('全局保留策略', 'Global retention')}</Button>}>
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Space wrap>
        <Segmented size="small" options={['24h', '7d', '30d']} value={period} onChange={setPeriod} />
        <Segmented size="small" options={[{ value: 'usage', label: tx('使用率', 'Usage') }, { value: 'net', label: tx('网卡速率', 'Network') }]}
          value={network ? 'net' : 'usage'} onChange={(v) => setNetwork(v === 'net')} />
      </Space>
      {history.isError ? <Alert type="error" title={tx('历史加载失败', 'History unavailable')} /> : history.isLoading ? tx('加载中…', 'Loading…') :
        history.data?.series.some((p) => p.samples > 0) ? <Plot key={period} data={history.data} metrics={metrics} /> :
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tx('暂无样本，在线后每分钟采样一次', 'No samples. Sampled every minute while online.')} />}
    </Space>
    <Modal title={tx('所有节点的性能保留天数', 'Performance retention for all nodes')} open={days !== null} onCancel={() => setDays(null)}
      onOk={() => save.mutate()} confirmLoading={save.isPending}>
      <Typography.Paragraph>{tx('缩短后超期数据将被清理，不可恢复。流量与在线率不受影响。', 'Reducing retention permanently prunes older samples. Traffic and uptime are unaffected.')}</Typography.Paragraph>
      <InputNumber min={1} max={365} precision={0} value={days} onChange={(value) => { if (value !== null) setDays(value); }} /> {tx('天', 'days')}
    </Modal>
  </Card>;
}
