import { useMemo, useState } from 'react';
import { Button, Card, Empty, Progress, Segmented, Space, Table, Tag, Tooltip, Typography } from 'antd';
import {
  ApartmentOutlined,
  ArrowUpOutlined,
  BarChartOutlined,
  ClusterOutlined,
  DeploymentUnitOutlined,
  RightOutlined,
  TeamOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Link, useNavigate } from 'react-router-dom';
import dayjs from 'dayjs';
import {
  apiRequest,
  formatBytes,
  formatSpeed,
  formatUptime,
  type AnalyticsOverview,
  type NodeItem,
  type OverviewStats,
} from './api';
import { NodeCoreSummary } from './CoreWidgets';
import { compareCoreType, getCoreDescriptor, isCoreAwaitingConfig } from './cores';
import { useI18n } from './i18n';
import OverviewTasks from './OverviewTasks';
import { useWsConnected } from './wsContext';

function resourceStrokeColor(percent: number, baseColor: string): string {
  if (percent >= 85) return 'var(--mcui-danger)';
  if (percent >= 70) return 'var(--mcui-warning)';
  return baseColor;
}

function formatAxisBytes(value: number): string {
  if (value <= 0) return '0';
  const units = ['B', 'K', 'M', 'G', 'T', 'P'];
  let v = value;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i += 1;
  }
  return v >= 10 || i === 0 ? `${Math.round(v)}${units[i]}` : `${v.toFixed(1)}${units[i]}`;
}

export default function OverviewPage() {
  const { tx } = useI18n();
  const navigate = useNavigate();
  const wsConnected = useWsConnected();
  const [analyticsRange, setAnalyticsRange] = useState<'24h' | '7d' | '30d'>('24h');
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null);

  const { data: stats } = useQuery({
    queryKey: ['overview'],
    queryFn: () => apiRequest<OverviewStats>('/api/overview'),
    refetchInterval: 4000,
  });

  const { data: analytics } = useQuery({
    queryKey: ['overview-analytics', analyticsRange],
    queryFn: () => apiRequest<AnalyticsOverview>(`/api/overview/analytics?range=${analyticsRange}`),
    refetchInterval: 30000,
  });

  const { data: nodes = [], isLoading } = useQuery({
    queryKey: ['nodes'],
    queryFn: () => apiRequest<NodeItem[]>('/api/nodes'),
    refetchInterval: wsConnected ? 30_000 : 5_000,
  });

  const installedCoreSummary = useMemo(() => {
    const types = new Set<string>();
    let awaitingCount = 0;
    for (const n of nodes) {
      for (const c of n.cores ?? []) {
        if (c.installed) {
          types.add(c.coreType);
          if (isCoreAwaitingConfig(c)) awaitingCount++;
        }
      }
    }
    if (types.size === 0) return tx('多代理内核按需部署托管', 'On-demand multi-core proxy deployment');
    const names = Array.from(types)
      .sort(compareCoreType)
      .map((ct) => getCoreDescriptor(ct, tx).name);
    const base = tx(`已部署 ${names.join(' · ')}`, `Deployed: ${names.join(' · ')}`);
    return awaitingCount > 0 ? tx(`${base}（${awaitingCount} 个待配置）`, `${base} (${awaitingCount} awaiting config)`) : base;
  }, [nodes, tx]);

  return (
    <Space orientation="vertical" size={20} style={{ width: '100%' }}>
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('集群运行总览', 'Cluster Overview')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx('汇总全部受控 Agent、代理内核实例与跨节点流量吞吐', 'Aggregated status across managed Agents, core instances, and cluster traffic')}
          </Typography.Text>
        </div>
        <Space size={8} wrap>
          <Button icon={<ClusterOutlined />} onClick={() => navigate('/nodes')}>
            {tx('节点管理', 'Nodes')}
          </Button>
          <Button type="primary" icon={<ApartmentOutlined />} onClick={() => navigate('/inbounds')}>
            {tx('入站管理', 'Inbounds')}
          </Button>
        </Space>
      </div>

      <div className="stat-grid">
        <Card
          className="mcui-kpi-card mcui-kpi-card--interactive"
          size="small"
          role="link"
          tabIndex={0}
          onClick={() => navigate('/nodes')}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              navigate('/nodes');
            }
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
            <div style={{ minWidth: 0, flex: 1 }}>
              <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                {tx('在线节点 / 总节点', 'Online / Total Nodes')}
              </Typography.Text>
              <div className="mono mcui-nowrap" style={{ fontSize: 26, fontWeight: 700, lineHeight: 1.25, marginTop: 6 }}>
                {stats?.onlineNodes ?? 0}
                <Typography.Text type="secondary" style={{ fontSize: 14, fontWeight: 500, marginLeft: 4 }}>
                  / {stats?.totalNodes ?? 0}
                </Typography.Text>
              </div>
              <Typography.Text type="secondary" className="mcui-ellipsis" style={{ fontSize: 12, marginTop: 4, display: 'block' }}>
                {tx('零端口出站 WebSocket 隧道', 'Zero-port outbound WebSocket tunnels')}
              </Typography.Text>
            </div>
            <div className="mcui-kpi-icon" style={{ background: 'var(--mcui-accent-soft)', color: 'var(--mcui-accent)' }}>
              <ClusterOutlined />
            </div>
          </div>
        </Card>

        <Card
          className="mcui-kpi-card mcui-kpi-card--interactive"
          size="small"
          role="link"
          tabIndex={0}
          onClick={() => navigate('/nodes')}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              navigate('/nodes');
            }
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
            <div style={{ minWidth: 0, flex: 1 }}>
              <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                {tx('运行中内核 / 已安装', 'Running / Installed Cores')}
              </Typography.Text>
              <div className="mono mcui-nowrap" style={{ fontSize: 26, fontWeight: 700, lineHeight: 1.25, marginTop: 6 }}>
                {stats?.runningCores ?? 0}
                <Typography.Text type="secondary" style={{ fontSize: 14, fontWeight: 500, marginLeft: 4 }}>
                  / {stats?.installedCores ?? 0}
                </Typography.Text>
              </div>
              <Tooltip title={installedCoreSummary}>
                <Typography.Text type="secondary" className="mcui-ellipsis" style={{ fontSize: 12, marginTop: 4, display: 'block' }}>
                  {installedCoreSummary}
                </Typography.Text>
              </Tooltip>
            </div>
            <div className="mcui-kpi-icon" style={{ background: 'var(--mcui-success-soft)', color: 'var(--mcui-success)' }}>
              <ThunderboltOutlined />
            </div>
          </div>
        </Card>

        <Card
          className="mcui-kpi-card mcui-kpi-card--interactive"
          size="small"
          role="link"
          tabIndex={0}
          onClick={() => navigate('/inbounds')}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              navigate('/inbounds');
            }
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
            <div style={{ minWidth: 0, flex: 1 }}>
              <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                {tx('入站配置 / 活跃客户', 'Inbounds / Active Clients')}
              </Typography.Text>
              <div className="mono mcui-nowrap" style={{ fontSize: 26, fontWeight: 700, lineHeight: 1.25, marginTop: 6 }}>
                {stats?.totalInbounds ?? 0}
                <Typography.Text type="secondary" style={{ fontSize: 14, fontWeight: 500, marginLeft: 6 }}>
                  {tx('入站', 'Inbounds')}
                </Typography.Text>
              </div>
              <Typography.Text type="secondary" className="mcui-ellipsis" style={{ fontSize: 12, marginTop: 4, display: 'block' }}>
                {tx(`活跃客户 ${stats?.activeClients ?? 0} / ${stats?.totalClients ?? 0}`, `Active clients ${stats?.activeClients ?? 0} / ${stats?.totalClients ?? 0}`)}
              </Typography.Text>
            </div>
            <div className="mcui-kpi-icon" style={{ background: 'var(--mcui-info-soft)', color: 'var(--mcui-info)' }}>
              <DeploymentUnitOutlined />
            </div>
          </div>
        </Card>

        <Card className="mcui-kpi-card" size="small">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
            <div style={{ minWidth: 0, flex: 1 }}>
              <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                {tx('全网实时吞吐', 'Cluster Throughput')}
              </Typography.Text>
              <div className="mono mcui-nowrap" style={{ fontSize: 26, fontWeight: 700, lineHeight: 1.25, marginTop: 6 }}>
                {formatSpeed((stats?.netUpRate ?? 0) + (stats?.netDownRate ?? 0))}
              </div>
              <Tooltip title={tx(`累计上行 ${formatBytes(stats?.totalTrafficUp ?? 0)} / 累计下行 ${formatBytes(stats?.totalTrafficDn ?? 0)}`, `Total Up ${formatBytes(stats?.totalTrafficUp ?? 0)} / Down ${formatBytes(stats?.totalTrafficDn ?? 0)}`)}>
                <Typography.Text type="secondary" className="mono mcui-ellipsis" style={{ fontSize: 12, marginTop: 4, display: 'block' }}>
                  <span style={{ color: 'var(--mcui-success)' }}>↑{formatSpeed(stats?.netUpRate ?? 0)}</span>
                  {' · '}
                  <span style={{ color: 'var(--mcui-accent)' }}>↓{formatSpeed(stats?.netDownRate ?? 0)}</span>
                </Typography.Text>
              </Tooltip>
            </div>
            <div className="mcui-kpi-icon" style={{ background: 'var(--mcui-accent-soft)', color: 'var(--mcui-accent-2)' }}>
              <ArrowUpOutlined />
            </div>
          </div>
        </Card>
      </div>

      <OverviewTasks />

      <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8} wrap>
            <BarChartOutlined />
            <span>{tx('流量历史趋势与排行', 'Traffic History & Rankings')}</span>
            {analytics && (
              <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                {tx('周期总计', 'Period Total')} {formatBytes(analytics.totalUp + analytics.totalDown)}
              </Tag>
            )}
            {analytics && (
              <Tag color={analytics.averageUptimePct >= 99 ? 'success' : analytics.averageUptimePct >= 95 ? 'warning' : 'error'} style={{ marginInlineEnd: 0 }}>
                {tx('平均在线率', 'Avg Uptime')} {analytics.averageUptimePct.toFixed(1)}%
              </Tag>
            )}
          </Space>
        }
        extra={
          <Segmented<'24h' | '7d' | '30d'>
            size="small"
            value={analyticsRange}
            onChange={(v) => {
              setHoveredIdx(null);
              setAnalyticsRange(v);
            }}
            options={[
              { label: tx('24 小时', '24h'), value: '24h' },
              { label: tx('7 天', '7d'), value: '7d' },
              { label: tx('30 天', '30d'), value: '30d' },
            ]}
          />
        }
      >
        {(() => {
          const series = analytics?.series ?? [];
          const rawMax = Math.max(0, ...series.map((p) => p.up + p.down));
          const maxTotal = Math.max(1, rawMax);
          const hasData = series.length > 0 && rawMax > 0;
          const activePoint = hoveredIdx !== null ? series[hoveredIdx] : null;
          const chartW = 720;
          const padLeft = 56;
          const plotW = chartW - padLeft - 8;
          const plotBottom = 142;
          const plotHeight = 118;
          const slotW = plotW / Math.max(1, series.length);
          const tooltipPct =
            hoveredIdx !== null && series.length > 0
              ? Math.min(88, Math.max(16, ((padLeft + (hoveredIdx + 0.5) * slotW) / chartW) * 100))
              : 50;
          const topNodeMax = Math.max(1, ...(analytics?.topNodes ?? []).slice(0, 5).map((n) => n.total));
          const topClientMax = Math.max(1, ...(analytics?.topClients ?? []).slice(0, 5).map((c) => c.total));
          return (
            <Space orientation="vertical" size={16} style={{ width: '100%' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                <Space size={16} wrap>
                  <span style={{ fontSize: 12.5 }}>
                    <span style={{ display: 'inline-block', width: 10, height: 10, borderRadius: 2, background: 'var(--mcui-success)', marginRight: 6 }} />
                    {tx('上行', 'Upload')} {formatBytes(analytics?.totalUp ?? 0)}
                  </span>
                  <span style={{ fontSize: 12.5 }}>
                    <span style={{ display: 'inline-block', width: 10, height: 10, borderRadius: 2, background: 'var(--mcui-accent)', marginRight: 6 }} />
                    {tx('下行', 'Download')} {formatBytes(analytics?.totalDown ?? 0)}
                  </span>
                </Space>
                <Typography.Text type="secondary" className="mono" style={{ fontSize: 12 }}>
                  {tx('累计', 'All-time')} ↑{formatBytes(stats?.totalTrafficUp ?? 0)} / ↓{formatBytes(stats?.totalTrafficDn ?? 0)}
                </Typography.Text>
              </div>

              <div className="mcui-chart-wrap" style={{ overflowX: 'auto' }}>
                {activePoint && hasData && (
                  <div className="mcui-chart-tooltip mono" style={{ left: `${tooltipPct}%` }}>
                    <div style={{ fontWeight: 600, marginBottom: 2 }}>
                      {dayjs(activePoint.timestamp).format(analyticsRange === '30d' ? 'MM-DD' : 'MM-DD HH:mm')}
                    </div>
                    <div>
                      <span style={{ color: 'var(--mcui-success)' }}>↑ {formatBytes(activePoint.up)}</span>
                      {' · '}
                      <span style={{ color: 'var(--mcui-accent)' }}>↓ {formatBytes(activePoint.down)}</span>
                    </div>
                  </div>
                )}
                {!hasData && (
                  <div className="mcui-chart-empty">
                    <Empty
                      image={Empty.PRESENTED_IMAGE_SIMPLE}
                      description={tx('当前时间范围内暂无流量趋势数据', 'No traffic history in selected range')}
                    />
                  </div>
                )}
                <svg
                  viewBox={`0 0 ${chartW} 174`}
                  style={{ width: '100%', height: 174, display: 'block', minWidth: 360 }}
                  role="img"
                  aria-label={tx('流量历史趋势柱状图', 'Traffic history bar chart')}
                >
                  {[0, 0.5, 1].map((ratio) => {
                    const y = plotBottom - ratio * plotHeight;
                    const labelVal = hasData ? rawMax * ratio : 0;
                    return (
                      <g key={ratio}>
                        <line
                          x1={padLeft}
                          y1={y}
                          x2={chartW - 8}
                          y2={y}
                          stroke="var(--mcui-border)"
                          strokeDasharray={ratio === 0 ? undefined : '3 3'}
                        />
                        <text
                          x={padLeft - 8}
                          y={y + 3.5}
                          textAnchor="end"
                          fontSize="10"
                          fill="currentColor"
                          opacity={0.55}
                          className="mono"
                        >
                          {ratio === 0 ? '0' : hasData ? formatAxisBytes(labelVal) : ''}
                        </text>
                      </g>
                    );
                  })}
                  {hasData &&
                    series.map((pt, idx) => {
                      const barW = Math.max(4, Math.min(18, slotW * 0.62));
                      const x = padLeft + idx * slotW + (slotW - barW) / 2;
                      const downH = (pt.down / maxTotal) * plotHeight;
                      const upH = (pt.up / maxTotal) * plotHeight;
                      const isHover = hoveredIdx === idx;
                      const showLabel =
                        series.length <= 12 || idx === 0 || idx === series.length - 1 || idx % Math.ceil(series.length / 6) === 0;
                      return (
                        <g
                          key={pt.timestamp}
                          onMouseEnter={() => setHoveredIdx(idx)}
                          onMouseLeave={() => setHoveredIdx(null)}
                          style={{ cursor: 'pointer' }}
                        >
                          <rect
                            x={padLeft + idx * slotW}
                            y={plotBottom - plotHeight - 4}
                            width={slotW}
                            height={plotHeight + 4}
                            rx={3}
                            fill={isHover ? 'var(--mcui-accent-soft)' : 'transparent'}
                          />
                          <rect
                            x={x}
                            y={plotBottom - downH}
                            width={barW}
                            height={Math.max(pt.down > 0 ? 2 : 0, downH)}
                            rx={2}
                            fill="var(--mcui-accent)"
                            opacity={isHover ? 1 : 0.82}
                          />
                          <rect
                            x={x}
                            y={plotBottom - downH - upH}
                            width={barW}
                            height={Math.max(pt.up > 0 ? 2 : 0, upH)}
                            rx={2}
                            fill="var(--mcui-success)"
                            opacity={isHover ? 1 : 0.85}
                          />
                          {showLabel && (
                            <text
                              x={x + barW / 2}
                              y={162}
                              textAnchor="middle"
                              fontSize="10"
                              fill="currentColor"
                              opacity={isHover ? 0.9 : 0.55}
                            >
                              {dayjs(pt.timestamp).format(analyticsRange === '24h' ? 'HH:mm' : 'MM/DD')}
                            </text>
                          )}
                        </g>
                      );
                    })}
                </svg>
              </div>

              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: 16 }}>
                <div className="mcui-rank-card">
                  <Typography.Text strong style={{ display: 'block', marginBottom: 10 }}>
                    {tx('Top 节点排行', 'Top Nodes')} ({analyticsRange})
                  </Typography.Text>
                  {analytics && analytics.topNodes.length > 0 ? (
                    <Space orientation="vertical" size={10} style={{ width: '100%' }}>
                      {analytics.topNodes.slice(0, 5).map((item, idx) => (
                        <div
                          key={item.id}
                          className="mcui-rank-row mcui-rank-row--interactive"
                          role="link"
                          tabIndex={0}
                          onClick={() => navigate(`/nodes/${item.id}`)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault();
                              navigate(`/nodes/${item.id}`);
                            }
                          }}
                        >
                          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                            <Space size={6} style={{ minWidth: 0 }}>
                              <Tag style={{ marginInlineEnd: 0 }}>#{idx + 1}</Tag>
                              <Typography.Text ellipsis style={{ maxWidth: 140 }}>
                                {item.name}
                              </Typography.Text>
                              {item.uptimePct !== undefined && (
                                <Tag color={item.uptimePct >= 99 ? 'success' : 'warning'} style={{ marginInlineEnd: 0 }}>
                                  {item.uptimePct.toFixed(1)}%
                                </Tag>
                              )}
                            </Space>
                            <Typography.Text className="mono" style={{ fontSize: 12.5 }}>
                              {formatBytes(item.total)}
                            </Typography.Text>
                          </div>
                          <div className="mcui-rank-track">
                            <div
                              className="mcui-rank-fill"
                              style={{ width: `${Math.max(2, Math.round((item.total / topNodeMax) * 100))}%` }}
                            />
                          </div>
                        </div>
                      ))}
                    </Space>
                  ) : (
                    <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tx('暂无周期节点流量记录', 'No node traffic records in range')} />
                  )}
                </div>

                <div className="mcui-rank-card">
                  <Typography.Text strong style={{ display: 'block', marginBottom: 10 }}>
                    {tx('Top 客户端排行', 'Top Clients')} ({analyticsRange})
                  </Typography.Text>
                  {analytics && analytics.topClients.length > 0 ? (
                    <Space orientation="vertical" size={10} style={{ width: '100%' }}>
                      {analytics.topClients.slice(0, 5).map((item, idx) => (
                        <div key={item.id} className="mcui-rank-row">
                          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                            <Space size={6} style={{ minWidth: 0 }}>
                              <Tag style={{ marginInlineEnd: 0 }}>#{idx + 1}</Tag>
                              <Typography.Text ellipsis style={{ maxWidth: 180 }}>
                                {item.name}
                              </Typography.Text>
                            </Space>
                            <Typography.Text className="mono" style={{ fontSize: 12.5 }}>
                              {formatBytes(item.total)}
                            </Typography.Text>
                          </div>
                          <div className="mcui-rank-track">
                            <div
                              className="mcui-rank-fill"
                              style={{ width: `${Math.max(2, Math.round((item.total / topClientMax) * 100))}%` }}
                            />
                          </div>
                        </div>
                      ))}
                    </Space>
                  ) : (
                    <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tx('暂无周期客户端流量记录', 'No client traffic records in range')} />
                  )}
                </div>
              </div>
            </Space>
          );
        })()}
      </Card>

      <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8}>
            <TeamOutlined />
            <span>{tx('节点实时矩阵', 'Live Node Matrix')}</span>
            <Tag>{tx(`${nodes.length} 台`, `${nodes.length}`)}</Tag>
          </Space>
        }
        extra={
          <Button type="link" size="small" onClick={() => navigate('/nodes')}>
            {tx('全部节点', 'All Nodes')} <RightOutlined />
          </Button>
        }
      >
        <Table
          rowKey="id"
          size="small"
          loading={isLoading}
          pagination={{ pageSize: 12, hideOnSinglePage: true }}
          dataSource={nodes}
          scroll={{ x: 960 }}
          onRow={(record) => ({
            onClick: () => navigate(`/nodes/${record.id}`),
            className: 'mcui-clickable-row',
          })}
          locale={{ emptyText: tx('暂无节点，请前往「节点与内核」添加首台 Agent', 'No nodes yet — go to Nodes & Cores to add your first Agent') }}
          columns={[
            {
              title: tx('节点', 'Node'),
              key: 'name',
              width: 240,
              render: (_, r) => (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                    <span className={`mcui-dot ${r.online ? 'mcui-dot-online' : 'mcui-dot-offline'}`} />
                    <Tooltip title={r.name}>
                      <Link
                        to={`/nodes/${r.id}`}
                        className="mcui-ellipsis mcui-row-link"
                        onClick={(e) => e.stopPropagation()}
                      >
                        {r.name}
                      </Link>
                    </Tooltip>
                    {r.configDirty && <Tag color="warning" style={{ marginInlineEnd: 0 }}>{tx('待同步', 'Pending Sync')}</Tag>}
                    {r.agentUpdateState === 'updating' ? (
                      <Tag color="processing" style={{ marginInlineEnd: 0 }}>{tx('更新中', 'Updating')}</Tag>
                    ) : r.agentUpdateAvailable ? (
                      <Tooltip title={`${tx('Agent 可更新', 'Agent update available')}: ${r.agentVersion || '-'} → ${r.latestAgentVersion}`}>
                        <Tag color="processing" style={{ marginInlineEnd: 0 }}>{tx('可更新', 'Update')}</Tag>
                      </Tooltip>
                    ) : null}
                  </div>
                  {(r.publicHost || r.publicIpv4) && (
                    <Typography.Text type="secondary" className="mono mcui-ellipsis" style={{ fontSize: 12, paddingLeft: 19 }}>
                      {r.publicHost || r.publicIpv4}
                    </Typography.Text>
                  )}
                </div>
              ),
            },
            {
              title: tx('内核状态', 'Cores'),
              key: 'cores',
              width: 220,
              render: (_, r) => <NodeCoreSummary cores={r.cores} emptyText={tx('未安装内核', 'No core installed')} maxInline={2} />,
            },
            {
              title: tx('CPU / 内存', 'CPU / Memory'),
              key: 'res',
              width: 210,
              render: (_, r) => {
                const cpuPct = Math.min(100, Math.round(r.cpuPercent));
                const memPct = r.memTotal > 0 ? Math.min(100, Math.round((r.memUsed / r.memTotal) * 100)) : 0;
                return (
                  <Space size={12} style={{ width: '100%' }}>
                    <div style={{ width: 88 }}>
                      <Typography.Text style={{ fontSize: 11 }} className="mcui-nowrap" type="secondary">
                        CPU {r.cpuPercent.toFixed(0)}%
                      </Typography.Text>
                      <Progress
                        percent={cpuPct}
                        size="small"
                        showInfo={false}
                        strokeColor={resourceStrokeColor(cpuPct, 'var(--mcui-accent)')}
                      />
                    </div>
                    <div style={{ width: 88 }}>
                      <Typography.Text style={{ fontSize: 11 }} className="mcui-nowrap" type="secondary">
                        MEM {memPct}%
                      </Typography.Text>
                      <Progress
                        percent={memPct}
                        size="small"
                        showInfo={false}
                        strokeColor={resourceStrokeColor(memPct, 'var(--mcui-success)')}
                      />
                    </div>
                  </Space>
                );
              },
            },
            {
              title: tx('实时速率', 'Throughput'),
              key: 'rate',
              width: 190,
              render: (_, r) => (
                <span className="mono mcui-nowrap" style={{ fontSize: 12.5 }}>
                  ↑ {formatSpeed(r.netUpRate)} / ↓ {formatSpeed(r.netDownRate)}
                </span>
              ),
            },
            {
              title: tx('在线时长', 'Uptime'),
              key: 'uptime',
              width: 100,
              render: (_, r) => (
                <span className="mono mcui-nowrap" style={{ fontSize: 12.5 }}>
                  {r.online ? formatUptime(r.uptime) : tx('离线', 'Offline')}
                </span>
              ),
            },
            {
              title: tx('快捷操作', 'Actions'),
              key: 'actions',
              width: 112,
              fixed: 'right',
              align: 'right',
              render: (_, r) => (
                <div className="mcui-table-actions" onClick={(e) => e.stopPropagation()}>
                  <Button type="link" size="small" style={{ paddingInline: 4 }} onClick={() => navigate(`/nodes/${r.id}`)}>
                    {tx('详情', 'Details')}
                  </Button>
                  <Button type="link" size="small" style={{ paddingInline: 4 }} onClick={() => navigate(`/inbounds?node=${r.id}`)}>
                    {tx('入站', 'Inbounds')}
                  </Button>
                </div>
              ),
            },
          ]}
        />
      </Card>
    </Space>
  );
}
