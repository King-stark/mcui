import { useState } from 'react';
import { Alert, Button, Drawer, Empty, Pagination, Progress, Segmented, Skeleton, Tooltip } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { apiRequest, formatBytes, type ClientItem, type ClientTraffic, type TrafficPoint } from './api';
import { useI18n } from './i18n';
import './client-traffic.css';

const pageSize = 6;

function utc(ms: number, dayOnly = false) {
  return new Date(ms).toISOString().slice(5, dayOnly ? 10 : 16).replace('T', ' ');
}

function TrafficReport({ data }: { data: ClientTraffic }) {
  const { tx } = useI18n();
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<number>();
  const { series, quotaBytes, usedBytes, lastTrafficResetAt: reset, stepMs } = data;
  const limited = quotaBytes > 0;
  const percent = limited ? Math.min(100, usedBytes / quotaBytes * 100) : 0;
  const max = Math.max(0, ...series.map(point => point.up + point.down));
  const isReset = (point: TrafficPoint) => reset >= point.timestamp && reset < point.timestamp + stepMs;
  const label = (point: TrafficPoint) => utc(point.timestamp, data.range === '30d');
  const details = (point: TrafficPoint) => [
    `${label(point)} UTC`,
    `${tx('上行', 'Up')} ${formatBytes(point.up)} · ${tx('下行', 'Down')} ${formatBytes(point.down)}`,
    `${tx('合计', 'Total')} ${formatBytes(point.up + point.down)}`,
    isReset(point) ? tx('最近重置所在时段', 'Interval of last reset') : '',
  ].filter(Boolean).join(' · ');
  const recent = series.slice().reverse();
  const step = data.range === '30d' ? tx('每天', 'Daily') : data.range === '7d' ? tx('每 6 小时', 'Every 6 hours') : tx('每小时', 'Hourly');
  return (
    <div className="traffic-report">
      <section className="traffic-quota">
        <div className="traffic-line">
          <strong>{tx('当前配额', 'Current quota')}</strong>
          <span>{limited ? tx(`剩余 ${formatBytes(Math.max(0, quotaBytes - usedBytes))}`, `Remaining ${formatBytes(Math.max(0, quotaBytes - usedBytes))}`) : tx('无限制', 'Unlimited')}</span>
        </div>
        <div className="traffic-used">{formatBytes(usedBytes)} <small>{limited ? `/ ${formatBytes(quotaBytes)}` : tx('已用', 'used')}</small></div>
        {limited && <Progress percent={percent} showInfo={false} size="small" strokeColor={percent >= 100 ? 'var(--mcui-danger)' : percent >= 80 ? 'var(--mcui-warning)' : 'var(--mcui-accent)'} />}
        <div className="traffic-note">
          {reset > 0 && <span>{tx('最近重置', 'Last reset')} {new Date(reset).toISOString().slice(0, 16).replace('T', ' ')} UTC · </span>}
          {tx('重置只清零配额计数，不删除历史用量。', 'Resetting counters keeps historical usage intact.')}
        </div>
      </section>
      <div className="traffic-line">
        <strong>{tx('所选时段', 'Selected range')} · {step}</strong>
        <span className="traffic-note">{utc(series[0].timestamp)} – {utc(data.asOf)} UTC</span>
      </div>
      <div className="traffic-totals">
        <div><span>{tx('合计', 'Total')}</span><strong>{formatBytes(data.totalUp + data.totalDown)}</strong></div>
        <div><span className="traffic-legend up">{tx('上行', 'Upload')}</span><strong>{formatBytes(data.totalUp)}</strong></div>
        <div><span className="traffic-legend down">{tx('下行', 'Download')}</span><strong>{formatBytes(data.totalDown)}</strong></div>
      </div>
      {max === 0 ? (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tx('所选时段暂无客户端流量记录', 'No recorded client traffic in this range')} />
      ) : (
        <>
          <div>
            <div className="traffic-line traffic-note">
              <span>{tx('峰值', 'Peak')} {formatBytes(max)}</span>
              <span>{tx('点击柱形定位明细', 'Select a bar to locate its row')}</span>
            </div>
            <div className="traffic-bars" role="group" aria-label={tx('上下行流量趋势', 'Upload and download history')}>
              {series.map((p, i) => (
                <Tooltip key={p.timestamp} title={details(p)} trigger={['hover', 'focus']}>
                  <button type="button" aria-label={details(p)} aria-pressed={p.timestamp === selected}
                    className={isReset(p) ? 'traffic-reset' : undefined}
                    onClick={() => {
                      setSelected(p.timestamp);
                      setPage(Math.floor((series.length - 1 - i) / pageSize) + 1);
                    }}>
                    <span className="up" style={{ height: `${p.up / max * 100}%` }} />
                    <span className="down" style={{ height: `${p.down / max * 100}%` }} />
                  </button>
                </Tooltip>
              ))}
            </div>
            <div className="traffic-line traffic-note">
              <span>{label(series[0])}</span>
              {series.some(isReset) && <span className="traffic-reset-label">{tx('最近重置', 'Last reset')}</span>}
              <span>{label(recent[0])}</span>
            </div>
          </div>
          <table className="traffic-table">
            <caption>{tx('各时段用量 · 时间为 UTC 起点，最新时段尚未结束', 'Usage by start time (UTC) · Latest interval is partial')}</caption>
            <thead><tr>
              <th scope="col">{tx('时段', 'Start')}</th><th scope="col">{tx('上行', 'Up')}</th>
              <th scope="col">{tx('下行', 'Down')}</th><th scope="col">{tx('合计', 'Total')}</th>
            </tr></thead>
            <tbody>
              {recent.slice((page - 1) * pageSize, page * pageSize).map(p => (
                <tr key={p.timestamp} aria-current={selected === p.timestamp ? 'true' : undefined}>
                  <th scope="row">{label(p)}{isReset(p) && <small className="traffic-reset-label">{tx('重置', 'Reset')}</small>}</th>
                  <td>{formatBytes(p.up)}</td><td>{formatBytes(p.down)}</td><td>{formatBytes(p.up + p.down)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <Pagination current={page} pageSize={pageSize} total={series.length} size="small" showSizeChanger={false}
            align="end" onChange={value => { setSelected(undefined); setPage(value); }} />
        </>
      )}
    </div>
  );
}

export default function ClientTrafficDrawer({ client, onClose }: { client: Pick<ClientItem, 'id' | 'email'>; onClose: () => void }) {
  const { tx } = useI18n();
  const [range, setRange] = useState<ClientTraffic['range']>('24h');
  const { data, isPending, isFetching, isError, refetch } = useQuery({
    queryKey: ['client-traffic', client.id, range],
    queryFn: ({ signal }) => apiRequest<ClientTraffic>(`/api/clients/${client.id}/traffic?range=${range}`, { signal }),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const refresh = tx('刷新流量统计', 'Refresh traffic history');
  return (
    <Drawer open size="min(640px, 100vw)" onClose={onClose}
      title={<span style={{ overflowWrap: 'anywhere' }}>{tx('流量统计', 'Traffic history')} · {client.email}</span>}
      extra={<Button type="text" loading={isFetching} aria-label={refresh} title={refresh} icon={<ReloadOutlined />} onClick={() => refetch()} />}>
      <Segmented<ClientTraffic['range']> block value={range} onChange={setRange} options={[
        { value: '24h', label: tx('24 小时', '24h') },
        { value: '7d', label: tx('7 天', '7 days') },
        { value: '30d', label: tx('30 天', '30 days') },
      ]} />
      {isPending ? <Skeleton active paragraph={{ rows: 8 }} /> : isError ? (
        <Alert type="error" showIcon style={{ marginTop: 16 }} title={tx('无法加载流量统计', 'Could not load traffic history')}
          action={<Button size="small" onClick={() => refetch()}>{tx('重试', 'Retry')}</Button>} />
      ) : <TrafficReport key={range} data={data} />}
    </Drawer>
  );
}
