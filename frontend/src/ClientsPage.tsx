import { useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  DatePicker,
  Dropdown,
  Form,
  Input,
  InputNumber,
  Modal,
  Popover,
  Progress,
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
  BarChartOutlined,
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  HistoryOutlined,
  KeyOutlined,
  MoreOutlined,
  PlusOutlined,
  QrcodeOutlined,
  RetweetOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useSearchParams } from 'react-router-dom';
import ClientTrafficDrawer from './ClientTrafficDrawer';
import SubscriptionModal, { useDefaultProfiles } from './SubscriptionModal';
import type { Group } from './subscriptions/model';
import dayjs from 'dayjs';
import {
  apiRequest,
  copyToClipboard,
  formatBytes,
  generateUUID,
  type ConfigSyncResult,
  type ClientItem,
  type InboundItem,
  type SecuritySettings,
  type SubAccessLogItem,
} from './api';
import { formatInboundPort, formatProtocolLabel, getCoreDescriptor } from './cores';
import { tr, useI18n } from './i18n';

interface ClientFormValues {
  email: string;
  subId: string;
  uuid: string;
  password: string;
  flow: string;
  totalGB: number;
  expiryDate?: dayjs.Dayjs | null;
  trafficReset: 'never' | 'daily' | 'weekly' | 'monthly';
  trafficResetDay: number;
  enable: boolean;
  comment: string;
  inboundIds: number[];
  flowOverrides?: Record<number, string>;
}

const bytesPerGB = 1024 ** 3;

function GroupInboundPicker({ inboundMap }: { inboundMap: Map<number, InboundItem> }) {
  const { tx } = useI18n();
  const form = Form.useFormInstance<ClientFormValues>();
  const groups = useQuery({
    queryKey: ['subscription-groups'],
    queryFn: ({ signal }) => apiRequest<Group[]>('/api/subscriptions/groups', { signal }),
    staleTime: 0,
  });
  if (groups.isError) {
    return <div>{tx('无法加载订阅分组', 'Could not load subscription groups')}
      <Button size="small" type="link" onClick={() => groups.refetch()}>{tx('重试', 'Retry')}</Button>
    </div>;
  }
  const options = (groups.data ?? []).map(group => {
    const ids = [...new Set(group.inboundIds)].filter(id => id > 0 && inboundMap.has(id));
    return { label: `${group.name} (${ids.length})`, value: group.id, ids, disabled: !ids.length };
  });
  const append = (ids: number[]) => {
    const current: number[] = form.getFieldValue('inboundIds') ?? [];
    const selected = new Set(current);
    const before = selected.size;
    ids.forEach(id => selected.add(id));
    const added = selected.size - before;
    form.setFieldValue('inboundIds', [...selected]);
    if (!added) {
      message.info(tx('该分组的入站已全部选中', 'All inbounds in this group are already selected'));
      return;
    }
    message.success(tx(`已追加 ${added} 个入站，保存后生效`, `Added ${added} inbounds. Save to apply.`));
  };
  const label = tx('从订阅中心分组追加入站', 'Add inbounds from a subscription group');
  return (
    <div style={{ marginTop: 8 }}>
      <Select<number, typeof options[number]>
        size="small" showSearch optionFilterProp="label" value={null} style={{ width: '100%' }}
        aria-label={label} placeholder={label} options={options} loading={groups.isFetching} disabled={groups.isFetching}
        notFoundContent={tx('没有匹配的分组', 'No matching groups')}
        onSelect={(_, option) => append(option.ids)}
      />
      {tx('仅一次性复制当前分组成员，后续不随分组变更。保存客户端后生效。',
        'Copies current members once. Later group changes do not sync. Save the client to apply.')}
    </div>
  );
}

function FlowOverridesField({ inbounds, value = {}, onChange }: {
  inbounds: InboundItem[];
  value?: Record<number, string>;
  onChange?: (next: Record<number, string>) => void;
}) {
  const { tx } = useI18n();
  if (!inbounds.length) return null;
  return (
    <div
      className="code-box"
      style={{ padding: '10px 12px', marginBottom: 16, display: 'flex', flexDirection: 'column', gap: 8 }}
    >
      <Typography.Text strong style={{ fontSize: 12.5 }}>
        {tx('单入站 VLESS 流控覆盖 (FlowOverride · 可选)', 'Per-Inbound VLESS Flow Override (optional)')}
      </Typography.Text>
      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
        {tx(
          '当客户端同时绑定 REALITY 与 WS/gRPC 等不同传输的 VLESS 入站时，可按入站单独覆盖或禁用流控。',
          'Override or disable flow per VLESS inbound when mixing REALITY with WS/gRPC transports.',
        )}
      </Typography.Text>
      {inbounds.map((ib) => (
        <div
          key={ib.id}
          style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}
        >
          <Space size={6} style={{ minWidth: 0, overflow: 'hidden' }}>
            <Tag style={{ marginInlineEnd: 0 }}>{ib.nodeName || `#${ib.nodeId}`}</Tag>
            <Typography.Text className="mcui-ellipsis" style={{ fontSize: 12.5 }}>
              {ib.remark} (:{ib.port})
            </Typography.Text>
          </Space>
          <Select
            size="small"
            style={{ width: 200, flexShrink: 0 }}
            value={value[ib.id] || ''}
            onChange={(flow) => onChange?.({ ...value, [ib.id]: flow })}
            options={[
              { value: '', label: tx('跟随默认流控', 'Inherit default') },
              { value: 'none', label: tx('强制禁用流控 (none)', 'Force none') },
              { value: 'xtls-rprx-vision', label: 'xtls-rprx-vision' },
              { value: 'xtls-rprx-vision-udp443', label: 'xtls-rprx-vision-udp443' },
            ]}
          />
        </div>
      ))}
    </div>
  );
}

function normalizeClientSubPath(subPath?: string): string {
  const trimmed = (subPath || '').trim().replace(/\/+$/, '');
  if (!trimmed || trimmed === '/') return '/sub';
  return trimmed.startsWith('/') ? trimmed : `/${trimmed}`;
}

function buildSubscriptionURL(subId: string, subBaseUrl?: string, subPath?: string): string {
  const base = (subBaseUrl || '').trim().replace(/\/+$/, '') || window.location.origin;
  const path = normalizeClientSubPath(subPath);
  return `${base}${path}/${encodeURIComponent(subId)}`;
}

function showClientSyncResult(result: ConfigSyncResult, savedMessage: string, pendingMessage: string) {
  if (result.syncStatus === 'pending') {
    const details = result.syncErrors?.join(tr('；', '; '));
    message.warning(`${pendingMessage}${details ? `${tr('：', ': ')}${details}` : ''}`, 8);
    return;
  }
  message.success(savedMessage);
}

// The edit switch controls the administrator's intent, not temporary restrictions.
function adminEnabled(client: ClientItem) {
  return client.enable || ['quota', 'expired', 'ldap'].includes(client.disableReason ?? '');
}

export default function ClientsPage() {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const focusedId = searchParams.get('clientId');
  const keyword = searchParams.get('q') ?? '';
  const statusParam = searchParams.get('status');
  const statusFilter: 'all' | 'enabled' | 'disabled' =
    statusParam === 'enabled' || statusParam === 'disabled' ? statusParam : 'all';
  const updateClientFilters = (patch: { q?: string; status?: 'all' | 'enabled' | 'disabled' }) => {
    const next = new URLSearchParams(searchParams);
    next.delete('clientId');
    if (patch.q !== undefined) {
      if (patch.q) next.set('q', patch.q);
      else next.delete('q');
    }
    if (patch.status !== undefined) {
      if (patch.status !== 'all') next.set('status', patch.status);
      else next.delete('status');
    }
    setSearchParams(next, { replace: true });
  };
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<ClientItem | null>(null);
  const [trafficClient, setTrafficClient] = useState<ClientItem | null>(null);
  const [subClient, setSubClient] = useState<ClientItem | null>(null);
  const [subLogsClient, setSubLogsClient] = useState<ClientItem | null>(null);
  const profiles = useDefaultProfiles();
  const [form] = Form.useForm<ClientFormValues>();
  const watchedTrafficReset = Form.useWatch('trafficReset', form) ?? 'never';
  const watchedInboundIds = Form.useWatch('inboundIds', form) ?? [];

  const { data: clients = [], isLoading } = useQuery({
    queryKey: ['clients'],
    queryFn: () => apiRequest<ClientItem[]>('/api/clients'),
    refetchInterval: 5000,
  });

  const { data: inbounds = [] } = useQuery({
    queryKey: ['inbounds'],
    queryFn: () => apiRequest<InboundItem[]>('/api/inbounds'),
  });

  const { data: securitySettings } = useQuery({
    queryKey: ['security-settings'],
    queryFn: () => apiRequest<SecuritySettings>('/api/settings/security'),
  });

  const { data: clientSubLogs = [], isLoading: loadingSubLogs } = useQuery({
    queryKey: ['client-sub-logs', subLogsClient?.id],
    queryFn: () => apiRequest<SubAccessLogItem[]>(`/api/clients/${subLogsClient!.id}/sub-logs?limit=50`),
    enabled: !!subLogsClient,
  });

  const subscriptionURL = (subId: string) =>
    buildSubscriptionURL(subId, securitySettings?.subBaseUrl, securitySettings?.subPath);

  const inboundMap = useMemo(() => {
    const m = new Map<number, InboundItem>();
    for (const ib of inbounds) m.set(ib.id, ib);
    return m;
  }, [inbounds]);

  const selectedVless = watchedInboundIds
    .map((id) => inboundMap.get(id))
    .filter((ib): ib is InboundItem => ib?.protocol === 'vless');
  const selectedTsubasa = watchedInboundIds.filter((id) => inboundMap.get(id)?.protocol === 'tsubasa');

  const inboundGroupedOptions = useMemo(() => {
    const byNode = new Map<string, { label: string; value: number; inbound: InboundItem }[]>();
    for (const ib of inbounds) {
      const groupName = ib.nodeName || `Node #${ib.nodeId}`;
      const coreName = getCoreDescriptor(ib.coreType).name;
      const arr = byNode.get(groupName) ?? [];
      arr.push({
        label: `[${groupName}] ${ib.remark} (${coreName} · ${formatProtocolLabel(ib.protocol)} :${formatInboundPort(ib)})`,
        value: ib.id,
        inbound: ib,
      });
      byNode.set(groupName, arr);
    }
    return Array.from(byNode.entries()).map(([label, options]) => ({ label, options }));
  }, [inbounds]);

  const profileLink = (clientId: number) => {
    const profile = profiles.data?.get(clientId);
    const manage = tx('管理订阅方案', 'Manage profiles');
    const label = profiles.isError ? tx('默认方案加载失败', 'Profile unavailable')
      : profiles.isPending ? manage
      : !profile ? tx('订阅：全部授权入站', 'Subscription: all authorized inbounds')
      : profile.enabled ? tx(`默认方案：${profile.name}`, `Default: ${profile.name}`)
      : tx(`默认方案已停用：${profile.name}`, `Disabled default: ${profile.name}`);
    const detail = profiles.isSuccess && profile?.enabled === false
      ? tx('原订阅地址不输出任何条目', 'The original URL returns no entries') : '';
    return (
      <Tooltip title={[manage, label, detail].filter(Boolean).join(' · ')}>
        <Link to={`/subscriptions?clientId=${clientId}`} className="mcui-ellipsis"
          style={{ fontSize: 12, display: 'block' }} aria-label={`${manage}: ${label}`}>
          {label}
        </Link>
      </Tooltip>
    );
  };

  const filteredClients = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return clients.filter((cl) => {
      if (focusedId && String(cl.id) !== focusedId) return false;
      if (statusFilter === 'enabled' && !cl.enable) return false;
      if (statusFilter === 'disabled' && cl.enable) return false;
      if (!q) return true;
      return (
        cl.email.toLowerCase().includes(q) ||
        cl.subId.toLowerCase().includes(q) ||
        (cl.comment || '').toLowerCase().includes(q)
      );
    });
  }, [clients, keyword, statusFilter, focusedId]);

  const saveMutation = useMutation({
    mutationFn: (v: ClientFormValues) => {
      const cleanOverrides: Record<number, string> = {};
      const selectedIds = new Set(v.inboundIds || []);
      for (const [k, ov] of Object.entries(v.flowOverrides || {})) {
        const ibId = Number(k);
        if (selectedIds.has(ibId) && ov) {
          cleanOverrides[ibId] = ov;
        }
      }
      const payload = {
        email: v.email,
        subId: v.subId,
        uuid: v.uuid,
        password: v.password,
        flow: v.flow || '',
        totalBytes: v.totalGB > 0 ? Math.max(1, Math.round(v.totalGB * bytesPerGB)) : 0,
        expiryTime: v.expiryDate ? v.expiryDate.valueOf() : 0,
        trafficReset: v.trafficReset || 'never',
        trafficResetDay: v.trafficResetDay || 1,
        comment: v.comment || '',
        inboundIds: v.inboundIds || [],
        flowOverrides: cleanOverrides,
        ...(!editing || v.enable !== adminEnabled(editing) ? { enable: v.enable } : {}),
      };
      if (editing) {
        return apiRequest<ClientItem>(`/api/clients/${editing.id}`, { method: 'PUT', body: JSON.stringify(payload) });
      }
      return apiRequest<ClientItem>('/api/clients', { method: 'POST', body: JSON.stringify(payload) });
    },
    onSuccess: (result) => {
      setModalOpen(false);
      setEditing(null);
      qc.invalidateQueries({ queryKey: ['clients'] });
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      showClientSyncResult(
        result,
        editing
          ? tx('客户端配置已保存，节点已同步', 'Client saved and synced to nodes')
          : tx('客户端已创建并下发至所选节点', 'Client created and synced to selected nodes'),
        editing
          ? tx(
              '客户端配置已保存，但部分节点仍未生效；离线节点重新上线后会自动同步',
              'Client saved, but sync is pending on some nodes; offline nodes will sync when online',
            )
          : tx(
              '客户端已创建，但部分节点仍未生效；离线节点重新上线后会自动同步',
              'Client created, but sync is pending on some nodes; offline nodes will sync when online',
            ),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const resetMutation = useMutation({
    mutationFn: (id: number) => apiRequest<ClientItem>(`/api/clients/${id}/reset-traffic`, { method: 'POST' }),
    onSuccess: (result) => {
      qc.invalidateQueries({ queryKey: ['clients'] });
      showClientSyncResult(
        result,
        tx('客户端流量已清零，节点已同步', 'Client traffic reset and synced'),
        tx(
          '客户端流量已清零，但部分节点仍未同步；已停用客户可能尚未在节点恢复',
          'Client traffic reset, but sync is pending on some nodes; disabled clients may not be restored on nodes yet',
        ),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const resetSubIdMutation = useMutation({
    mutationFn: (id: number) => apiRequest<ClientItem>(`/api/clients/${id}/reset-sub-id`, { method: 'POST' }),
    onSuccess: () => {
      qc.resetQueries({ queryKey: ['subscription-profiles'] });
      qc.invalidateQueries({ queryKey: ['clients'] });
      message.success(tx('订阅 SubID 已重置，旧订阅链接已立即失效', 'Subscription SubID reset; previous links are now invalid'));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: number) => apiRequest<ConfigSyncResult>(`/api/clients/${id}`, { method: 'DELETE' }),
    onSuccess: (result) => {
      qc.resetQueries({ queryKey: ['subscription-profiles'] });
      qc.invalidateQueries({ queryKey: ['clients'] });
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      showClientSyncResult(
        result,
        tx('客户端已从主控与关联节点移除', 'Client removed from master and nodes'),
        tx(
          '客户端已从主控移除，但部分节点可能仍保留旧凭据；请确认同步状态',
          'Client removed from master, but some nodes may retain stale credentials; verify sync status',
        ),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const openCreate = () => {
    setEditing(null);
    form.resetFields();
    form.setFieldsValue({
      email: '',
      subId: '',
      uuid: generateUUID(),
      password: '',
      flow: 'xtls-rprx-vision',
      totalGB: 0,
      expiryDate: null,
      trafficReset: 'never',
      trafficResetDay: 1,
      enable: true,
      inboundIds: inbounds.map((i) => i.id),
      flowOverrides: {},
    });
    setModalOpen(true);
  };

  const openEdit = (cl: ClientItem) => {
    setEditing(cl);
    form.resetFields();
    const flowOverrides: Record<number, string> = {};
    for (const [k, v] of Object.entries(cl.flowOverrides || {})) {
      flowOverrides[Number(k)] = v;
    }
    form.setFieldsValue({
      email: cl.email,
      subId: cl.subId,
      uuid: cl.uuid,
      password: cl.password,
      flow: cl.flow,
      totalGB: cl.totalBytes / bytesPerGB,
      expiryDate: cl.expiryTime > 0 ? dayjs(cl.expiryTime) : null,
      trafficReset: cl.trafficReset || 'never',
      trafficResetDay: cl.trafficResetDay || 1,
      enable: adminEnabled(cl),
      comment: cl.comment,
      inboundIds: cl.inboundIds ?? [],
      flowOverrides,
    });
    setModalOpen(true);
  };

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('全局客户与跨节点入站绑定', 'Clients & Cross-Node Bindings')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx(
              '客户端仅在主控定义一次，自由勾选任意节点的入站，自动聚合到同一个订阅地址',
              'Define a client once and bind inbounds from any nodes into a unified subscription URL',
            )}
          </Typography.Text>
        </div>
        <div className="mcui-filter-bar">
          <Input
            allowClear
            autoComplete="off"
            prefix={<SearchOutlined />}
            placeholder={tx('搜索 Email / SubID / 备注', 'Search Email / SubID / remark')}
            value={keyword}
            onChange={(e) => updateClientFilters({ q: e.target.value })}
            style={{ flex: '1 1 190px', minWidth: 180, maxWidth: 260 }}
          />
          <Select
            value={statusFilter}
            onChange={(val) => updateClientFilters({ status: val })}
            style={{ width: 124 }}
            options={[
              { label: tx('全部状态', 'All Status'), value: 'all' },
              { label: tx('已启用', 'Enabled'), value: 'enabled' },
              { label: tx('已停用', 'Disabled'), value: 'disabled' },
            ]}
          />
          {focusedId && <Tag>{tx('客户端', 'Client')} #{focusedId}</Tag>}
          {(focusedId || keyword.trim().length > 0 || statusFilter !== 'all') && (
            <Button
              onClick={() => updateClientFilters({ q: '', status: 'all' })}
            >
              {tx('重置筛选', 'Reset Filters')}
            </Button>
          )}
          <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
            {tx('新建客户端', 'Add Client')}
          </Button>
        </div>
      </div>

      <Card className="mcui-card" size="small">
        <Table
          rowKey="id"
          size="small"
          loading={isLoading}
          dataSource={filteredClients}
          scroll={{ x: 1040 }}
          pagination={{ pageSize: 20, hideOnSinglePage: true }}
          columns={[
            {
              title: tx('状态', 'Status'),
              width: 144,
              render: (_, r) => (
                <Tag color={r.enable ? 'success' : 'default'} style={{ marginInlineEnd: 0 }}>
                  {r.enable ? tx('启用', 'Enabled') : ({
                    manual: tx('手动停用', 'Manual hold'),
                    quota: tx('流量耗尽', 'Quota reached'),
                    expired: tx('已过期', 'Expired'),
                    ldap: tx('LDAP 停用', 'LDAP hold'),
                    unknown: tx('停用（原因未知）', 'Unknown hold'),
                  })[r.disableReason ?? 'unknown']}
                </Tag>
              ),
            },
            {
              title: tx('标识 (Email)', 'Identifier (Email)'),
              dataIndex: 'email',
              width: 180,
              render: (v, r) => (
                <div style={{ minWidth: 0 }}>
                  <Tooltip title={v}>
                    <div className="mcui-ellipsis" style={{ fontWeight: 600 }}>
                      {v}
                    </div>
                  </Tooltip>
                  {profileLink(r.id)}
                  {r.comment && (
                    <Tooltip title={r.comment}>
                      <Typography.Text type="secondary" className="mcui-ellipsis" style={{ fontSize: 12, display: 'block' }}>
                        {r.comment}
                      </Typography.Text>
                    </Tooltip>
                  )}
                </div>
              ),
            },
            {
              title: tx('已绑定节点入站', 'Bound Inbounds'),
              key: 'inbounds',
              width: 240,
              render: (_, r) => {
                const ids = r.inboundIds ?? [];
                if (!ids.length) {
                  return <Typography.Text type="secondary">{tx('未绑定入站', 'No inbounds bound')}</Typography.Text>;
                }
                const visible = ids.slice(0, 2);
                const hidden = ids.slice(2);
                const formatTagText = (id: number) => {
                  const ib = inboundMap.get(id);
                  return ib ? `${ib.nodeName || `#${ib.nodeId}`} · ${ib.remark}` : `Inbound #${id}`;
                };
                const formatTagDetail = (id: number) => {
                  const ib = inboundMap.get(id);
                  if (!ib) return `Inbound #${id}`;
                  const coreName = getCoreDescriptor(ib.coreType).name;
                  const ip = r.tunnelIps?.[id];
                  return `[${coreName}] ${ib.nodeName || `#${ib.nodeId}`} · ${ib.remark} (${formatProtocolLabel(ib.protocol)} :${formatInboundPort(ib)})${ip ? ` · TUN ${ip}` : ''}`;
                };
                return (
                  <Space size={[4, 4]} wrap>
                    {visible.map((id) => (
                      <Tooltip key={id} title={formatTagDetail(id)}>
                        <Tag
                          color="blue"
                          style={{
                            marginInlineEnd: 0,
                            maxWidth: 180,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                          }}
                        >
                          {formatTagText(id)}
                        </Tag>
                      </Tooltip>
                    ))}
                    {hidden.length > 0 && (
                      <Popover
                        title={tx(`全部已绑入站 (${ids.length})`, `All Bound Inbounds (${ids.length})`)}
                        content={
                          <div style={{ maxHeight: 240, overflowY: 'auto', maxWidth: 380 }}>
                            <Space orientation="vertical" size={4} style={{ width: '100%' }}>
                              {ids.map((id) => (
                                <Tag key={id} color="blue" style={{ marginInlineEnd: 0 }}>
                                  {formatTagDetail(id)}
                                </Tag>
                              ))}
                            </Space>
                          </div>
                        }
                      >
                        <Tag style={{ cursor: 'pointer', marginInlineEnd: 0 }}>+{hidden.length}{tx(' 个', ' more')}</Tag>
                      </Popover>
                    )}
                  </Space>
                );
              },
            },
            {
              title: tx('已用流量 / 配额', 'Traffic / Quota'),
              width: 210,
              render: (_, r) => {
                const used = r.up + r.down;
                const pct = r.totalBytes > 0 ? Math.min(100, (used / r.totalBytes) * 100) : 0;
                const strokeColor = pct >= 100 ? 'var(--mcui-danger)' : pct >= 80 ? 'var(--mcui-warning)' : 'var(--mcui-accent)';
                const label = `${formatBytes(used)} / ${r.totalBytes > 0 ? formatBytes(r.totalBytes) : tx('无限制', 'Unlimited')}`;
                return (
                  <Tooltip title={tx('查看流量统计', 'View traffic history')}>
                    <button type="button" className="client-traffic-link" onClick={() => setTrafficClient(r)}
                      aria-label={tx(`${r.email} 流量统计：${label}`, `Traffic history for ${r.email}: ${label}`)}>
                      <span className="mono"><BarChartOutlined /> {label}</span>
                      {r.totalBytes > 0 && <Progress percent={pct} size="small" showInfo={false} strokeColor={strokeColor} />}
                    </button>
                  </Tooltip>
                );
              },
            },
            {
              title: tx('到期时间', 'Expiry'),
              width: 200,
              render: (_, r) => {
                if (r.expiryTime <= 0) {
                  return <Typography.Text type="secondary" className="mcui-nowrap">{tx('长期有效', 'Never')}</Typography.Text>;
                }
                const now = Date.now();
                const expired = r.expiryTime <= now;
                const expiringSoon = !expired && r.expiryTime - now < 7 * 86400 * 1000;
                return (
                  <Space size={6} wrap={false}>
                    <span className="mono mcui-nowrap" style={{ fontSize: 12.5 }}>
                      {dayjs(r.expiryTime).format('YYYY-MM-DD HH:mm')}
                    </span>
                    {expired && <Tag color="error" style={{ marginInlineEnd: 0 }}>{tx('已过期', 'Expired')}</Tag>}
                    {expiringSoon && <Tag color="warning" style={{ marginInlineEnd: 0 }}>{tx('临期', 'Soon')}</Tag>}
                  </Space>
                );
              },
            },
            {
              title: tx('操作', 'Actions'),
              width: 136,
              fixed: 'right',
              align: 'right',
              render: (_, r) => {
                const subUrl = subscriptionURL(r.subId);
                return (
                  <div className="mcui-table-actions">
                    <Tooltip title={tx('复制聚合订阅链接', 'Copy subscription URL')}>
                      <Button
                        size="small"
                        type="text"
                        icon={<CopyOutlined />}
                        aria-label={tx('复制聚合订阅链接', 'Copy subscription URL')}
                        onClick={async () => {
                          try {
                            await copyToClipboard(subUrl);
                            message.success(tx('订阅地址已复制', 'Subscription URL copied'));
                          } catch (e) {
                            message.error(e instanceof Error ? e.message : tx('复制失败', 'Copy failed'));
                          }
                        }}
                      />
                    </Tooltip>
                    <Tooltip title={tx('订阅预览、二维码与单节点链接', 'Subscription preview, QR code & node links')}>
                      <Button
                        size="small"
                        type="text"
                        icon={<QrcodeOutlined />}
                        aria-label={tx('订阅预览、二维码与单节点链接', 'Subscription preview, QR code & node links')}
                        onClick={() => setSubClient(r)}
                      />
                    </Tooltip>
                    <Tooltip title={tx('编辑与分配节点', 'Edit & assign inbounds')}>
                      <Button
                        size="small"
                        type="text"
                        icon={<EditOutlined />}
                        aria-label={tx('编辑与分配节点', 'Edit & assign inbounds')}
                        onClick={() => openEdit(r)}
                      />
                    </Tooltip>
                    <Dropdown
                      trigger={['click']}
                      menu={{
                        items: [
                          {
                            key: 'traffic',
                            icon: <BarChartOutlined />,
                            label: tx('流量统计', 'Traffic history'),
                            onClick: () => setTrafficClient(r),
                          },
                          {
                            key: 'logs',
                            icon: <HistoryOutlined />,
                            label: tx('订阅访问日志', 'Subscription access logs'),
                            onClick: () => setSubLogsClient(r),
                          },
                          {
                            key: 'reset-sub',
                            icon: <KeyOutlined />,
                            label: tx('重置 SubID', 'Reset SubID'),
                            onClick: () => {
                              Modal.confirm({
                                title: tx(`重置客户端 ${r.email} 的 SubID？`, `Reset SubID for ${r.email}?`),
                                content: tx('原订阅链接和该客户端所有方案的分享链接将立即失效，请重新分发。', 'The original URL and all profile URLs for this client will stop working immediately. Share the new URLs after resetting.'),
                                okText: tx('确认重置', 'Reset SubID'),
                                cancelText: tx('取消', 'Cancel'),
                                okButtonProps: { danger: true },
                                onOk: () => resetSubIdMutation.mutate(r.id),
                              });
                            },
                          },
                          {
                            key: 'reset-traffic',
                            icon: <RetweetOutlined />,
                            label: tx('重置流量', 'Reset traffic'),
                            onClick: () => {
                              Modal.confirm({
                                title: tx(`清零客户端 ${r.email} 的已用流量？`, `Reset used traffic for ${r.email}?`),
                                content: tx('清零当前周期用量并同步至节点。仅因配额耗尽而停用的客户端将自动恢复。', 'Reset current usage and sync nodes. Only clients blocked solely by quota will resume.'),
                                okText: tx('确认清零', 'Reset'),
                                cancelText: tx('取消', 'Cancel'),
                                onOk: () => resetMutation.mutate(r.id),
                              });
                            },
                          },
                          { type: 'divider' },
                          {
                            key: 'delete',
                            icon: <DeleteOutlined />,
                            label: tx('删除客户端', 'Delete client'),
                            danger: true,
                            onClick: () => {
                              Modal.confirm({
                                title: tx(`确认删除客户端 ${r.email}？`, `Delete client ${r.email}?`),
                                content: tx('将删除该客户端的所有订阅方案，并从主控与关联节点移除凭据。', 'This deletes all subscription profiles for this client and removes credentials from the master and bound nodes.'),
                                okText: tx('确认删除', 'Delete'),
                                cancelText: tx('取消', 'Cancel'),
                                okButtonProps: { danger: true },
                                onOk: () => deleteMutation.mutate(r.id),
                              });
                            },
                          },
                        ],
                      }}
                    >
                      <Button
                        size="small"
                        type="text"
                        icon={<MoreOutlined />}
                        title={tx('更多操作', 'More actions')}
                        aria-label={tx('更多操作', 'More actions')}
                      />
                    </Dropdown>
                  </div>
                );
              },
            },
          ]}
        />
      </Card>

      <Modal
        title={editing ? tx(`编辑客户端 — ${editing.email}`, `Edit Client — ${editing.email}`) : tx('新建客户端', 'Add Client')}
        open={modalOpen}
        onCancel={() => setModalOpen(false)}
        onOk={() => form.submit()}
        confirmLoading={saveMutation.isPending}
        width={640}
      >
        <Form form={form} layout="vertical" autoComplete="off" onFinish={(v) => saveMutation.mutate(v)}>
          <div className="mcui-form-grid-2-switch">
            <Form.Item name="email" label={tx('客户端标识 (Email / Mieru 用户名)', 'Identifier (Email / Mieru Username)')} rules={[{ required: true }]}>
              <Input placeholder="alice@team" />
            </Form.Item>
            <Form.Item name="subId" label={tx('订阅 ID (SubID)', 'Subscription ID (SubID)')}>
              <Input className="mono" placeholder={tx('留空时由服务端安全生成', 'Leave blank to auto-generate')} />
            </Form.Item>
            <Form.Item name="enable" label={tx('允许启用', 'Allow access')} valuePropName="checked"
              tooltip={tx('关闭后保持手动停用。开启后仍受配额、到期时间和 LDAP 限制。', 'Off sets a manual hold. On still respects quota, expiry and LDAP.')}>
              <Switch />
            </Form.Item>
          </div>

          <Form.Item
            name="inboundIds"
            label={
              <Space size={10} wrap>
                <span>{tx('绑定节点入站 (支持跨节点及多内核多选)', 'Bind Node Inbounds (multi-node & multi-core)')}</span>
                {inbounds.length > 0 && (
                  <Space size={4}>
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0, height: 'auto' }}
                      onClick={() => form.setFieldValue('inboundIds', inbounds.map((i) => i.id))}
                    >
                      {tx(`全选 (${inbounds.length})`, `Select All (${inbounds.length})`)}
                    </Button>
                    <Typography.Text type="secondary">/</Typography.Text>
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0, height: 'auto' }}
                      onClick={() => form.setFieldValue('inboundIds', [])}
                    >
                      {tx('清空', 'Clear')}
                    </Button>
                  </Space>
                )}
              </Space>
            }
            extra={
              <>
                {tx('保存后自动下发至所选入站；同节点 Mieru 入站共享用户凭证', 'Synced to selected inbounds on save; Mieru inbounds on the same node share user credentials')}
                {modalOpen && <GroupInboundPicker inboundMap={inboundMap} />}
              </>
            }
          >
            <Select
              mode="multiple"
              allowClear
              showSearch
              optionFilterProp="label"
              placeholder={tx('搜索或选择要开通的节点入站...', 'Search or select node inbounds...')}
              options={inboundGroupedOptions}
              maxTagCount="responsive"
              optionRender={(option) => {
                const ib = (option.data as { inbound?: InboundItem }).inbound;
                if (!ib) return option.label;
                const coreMeta = getCoreDescriptor(ib.coreType);
                return (
                  <Space size={6} wrap>
                    <Tag color={coreMeta.tagColor} style={{ marginInlineEnd: 0 }}>
                      {coreMeta.name}
                    </Tag>
                    <span style={{ fontWeight: 500 }}>{ib.remark}</span>
                    <Tag style={{ marginInlineEnd: 0 }}>{formatProtocolLabel(ib.protocol)}</Tag>
                    <Typography.Text type="secondary" className="mono" style={{ fontSize: 12 }}>
                      :{formatInboundPort(ib)}
                    </Typography.Text>
                  </Space>
                );
              }}
            />
          </Form.Item>

          {watchedInboundIds.some((id) => inboundMap.get(id)?.protocol === 'socks') && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 16 }}
              title={tx('SOCKS5 使用客户端标识（Email）和连接密码明文认证。请在可信网络中使用专用账号。', 'SOCKS5 sends the client email and password in plain text. Use a dedicated account on a trusted network.')}
            />
          )}

          {selectedTsubasa.length > 0 && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 16 }}
              title={tx('变更用户会重启 Tsubasa，且该内核不支持按用户统计流量或执行流量配额', 'User changes restart Tsubasa. Per-user traffic metering and quotas are not supported.')}
              description={
                <Space orientation="vertical" size={4}>
                  {tx('同一入站最多 64 个客户端，密码不能重复。绑定时自动分配固定 IPv4。', 'Up to 64 clients per inbound. Passwords must be unique. Fixed IPv4 addresses are assigned on binding.')}
                  {selectedTsubasa.map((id) => {
                    const ip = editing?.tunnelIps?.[id];
                    const ib = inboundMap.get(id);
                    return ip && ib && <Tag key={id}>{ib.nodeName || `#${ib.nodeId}`} · {ib.remark} · TUN {ip}</Tag>;
                  })}
                </Space>
              }
            />
          )}

          <div className="mcui-form-grid-2-1">
            <Form.Item name="uuid" label={tx('UUID (VLESS / VMess 等)', 'UUID (VLESS / VMess, etc.)')}>
              <Input className="mono" placeholder={tx('留空时由 Master 安全生成', 'Leave blank to auto-generate')} />
            </Form.Item>
            <Form.Item name="flow" label={tx('默认流控 (VLESS Flow)', 'Default VLESS Flow')}>
              <Select
                allowClear
                options={[
                  { label: tx('xtls-rprx-vision (Reality 推荐)', 'xtls-rprx-vision (Recommended for Reality)'), value: 'xtls-rprx-vision' },
                  { label: 'xtls-rprx-vision-udp443', value: 'xtls-rprx-vision-udp443' },
                  { label: tx('无 (WS / gRPC / 其他传输)', 'None (WS / gRPC / etc.)'), value: '' },
                ]}
              />
            </Form.Item>
          </div>

          <Form.Item name="flowOverrides" noStyle>
            <FlowOverridesField inbounds={selectedVless} />
          </Form.Item>

          <Form.Item name="password" label={tx('连接密码 (SOCKS5 / Trojan / Shadowsocks / Hysteria2 / TUIC / AnyTLS / Mieru / Tsubasa)', 'Password (SOCKS5 / Trojan / Shadowsocks / Hysteria2 / TUIC / AnyTLS / Mieru / Tsubasa)')}>
            <Input className="mono" placeholder={tx('新建时留空可由服务端安全生成', 'Leave blank on create to auto-generate')} />
          </Form.Item>

          <div className="mcui-form-grid-2">
            <Form.Item name="totalGB" label={tx('总流量配额 (GB, 0 为不限)', 'Traffic Quota (GB, 0 = unlimited)')}>
              <InputNumber min={0} step={10} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="expiryDate" label={tx('到期时间 (留空长期有效)', 'Expiry Time (blank = never)')}>
              <DatePicker showTime style={{ width: '100%' }} />
            </Form.Item>
          </div>

          <div className="mcui-form-grid-2">
            <Form.Item name="trafficReset" label={tx('流量自动重置周期 (UTC)', 'Auto Traffic Reset (UTC)')}>
              <Select
                options={[
                  { label: tx('不自动重置', 'Never'), value: 'never' },
                  { label: tx('每日 00:00', 'Daily 00:00'), value: 'daily' },
                  { label: tx('每周重置', 'Weekly'), value: 'weekly' },
                  { label: tx('每月重置', 'Monthly'), value: 'monthly' },
                ]}
              />
            </Form.Item>
            {(watchedTrafficReset === 'monthly' || watchedTrafficReset === 'weekly') && (
              <Form.Item
                name="trafficResetDay"
                label={watchedTrafficReset === 'weekly' ? tx('重置星期 (1=周一 ~ 7=周日)', 'Reset Weekday (1=Mon ~ 7=Sun)') : tx('每月重置日 (1 ~ 31)', 'Reset Day of Month (1 ~ 31)')}
              >
                <InputNumber min={1} max={watchedTrafficReset === 'weekly' ? 7 : 31} style={{ width: '100%' }} />
              </Form.Item>
            )}
          </div>

          <Form.Item name="comment" label={tx('备注', 'Remark')}>
            <Input placeholder={tx('选填备注', 'Optional remark')} />
          </Form.Item>
        </Form>
      </Modal>

      {trafficClient && (
        <ClientTrafficDrawer client={trafficClient} onClose={() => setTrafficClient(null)} />
      )}

      {subClient && (
        <SubscriptionModal
          client={subClient}
          subscriptionURL={subscriptionURL}
          onClose={() => setSubClient(null)}
        />
      )}

      <Modal
        title={subLogsClient ? tx(`订阅访问日志 — ${subLogsClient.email}`, `Subscription Access Logs — ${subLogsClient.email}`) : tx('订阅访问日志', 'Subscription Access Logs')}
        open={!!subLogsClient}
        onCancel={() => setSubLogsClient(null)}
        footer={null}
        width={720}
      >
        <Table
          rowKey="id"
          size="small"
          loading={loadingSubLogs}
          pagination={{ pageSize: 10, hideOnSinglePage: true }}
          dataSource={clientSubLogs}
          locale={{ emptyText: tx('暂无订阅访问记录', 'No subscription access logs') }}
          columns={[
            {
              title: tx('时间', 'Time'),
              dataIndex: 'createdAt',
              width: 155,
              render: (v: number) => <span className="mono">{dayjs(v).format('YYYY-MM-DD HH:mm:ss')}</span>,
            },
            {
              title: tx('来源 IP', 'Source IP'),
              dataIndex: 'ip',
              width: 130,
              render: (v: string) => <span className="mono">{v}</span>,
            },
            {
              title: tx('格式', 'Format'),
              dataIndex: 'format',
              width: 90,
              render: (v: string) => <Tag>{v || 'base64'}</Tag>,
            },
            {
              title: tx('状态', 'Status'),
              dataIndex: 'statusCode',
              width: 80,
              render: (v: number) => <Tag color={v === 200 ? 'success' : v === 429 ? 'warning' : 'error'}>{v}</Tag>,
            },
            {
              title: 'User-Agent',
              dataIndex: 'userAgent',
              ellipsis: true,
            },
          ]}
        />
      </Modal>
    </Space>
  );
}
