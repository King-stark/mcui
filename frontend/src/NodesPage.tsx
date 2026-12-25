import { useMemo, useState } from 'react';
import {
  Alert,
  Badge,
  Button,
  Card,
  Collapse,
  Descriptions,
  Drawer,
  Empty,
  Form,
  Input,
  Modal,
  Popconfirm,
  Progress,
  Segmented,
  Skeleton,
  Space,
  Spin,
  Switch,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import {
  ApartmentOutlined,
  CloudUploadOutlined,
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  SearchOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AssetSummary, NodeAssetCard, useNodeAssets } from './NodeAssets';
import NodePerformance from './NodePerformance';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import {
  ApiError,
  apiRequest,
  copyToClipboard,
  formatBytes,
  formatSpeed,
  formatUptime,
  type CoreType,
  type NodeItem,
  type NodeWithEnroll,
} from './api';
import { canUpdateAgent } from './agentUpdate';
import CoreSlotCard from './CoreSlotCard';
import { NodeCoreSummary } from './CoreWidgets';
import { getCoreDescriptor, getInstalledCores, sortNodeCores } from './cores';
import { useI18n } from './i18n';
import { useWsConnected } from './wsContext';

type StatusFilter = 'all' | 'online' | 'offline';
type AgentServiceMode = 'default' | 'custom';

const DEFAULT_AGENT_SERVICE = 'mcui-agent';
const CUSTOM_AGENT_SERVICE_PREFIX = 'mcui-agent-';
const AGENT_SERVICE_SUFFIX_RE = /^[a-z0-9][a-z0-9_-]{0,35}$/;

function extractAgentServiceSuffix(fullName?: string): string {
  const name = (fullName ?? '').trim();
  if (!name || name === DEFAULT_AGENT_SERVICE) return '';
  return name.startsWith(CUSTOM_AGENT_SERVICE_PREFIX) ? name.slice(CUSTOM_AGENT_SERVICE_PREFIX.length) : name;
}

function toFullAgentService(suffix?: string): string {
  const trimmed = (suffix ?? '').trim();
  return trimmed ? `${CUSTOM_AGENT_SERVICE_PREFIX}${trimmed}` : '';
}

function getAgentServiceSuffixError(
  suffix: string | undefined,
  tx: (zh: string, en: string) => string,
  requireNonEmpty = false,
): string | null {
  const trimmed = (suffix ?? '').trim();
  if (!trimmed) {
    return requireNonEmpty
      ? tx('请输入服务名后缀，或切换为默认服务名', 'Enter a service suffix, or switch to the default service')
      : null;
  }
  if (AGENT_SERVICE_SUFFIX_RE.test(trimmed)) return null;
  return tx(
    '后缀须为 1–36 位小写字母、数字、连字符或下划线，且以字母或数字开头',
    'Suffix must be 1–36 lowercase letters, digits, hyphens, or underscores, starting with a letter or digit',
  );
}

function isNodeDeployed(node?: NodeItem | null): boolean {
  return Boolean(node && (node.online || node.lastSeenAt > 0 || node.agentVersion || node.hostname));
}

export default function NodesPage() {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const wsConnected = useWsConnected();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { nodeId } = useParams<{ nodeId?: string }>();

  const keyword = searchParams.get('q') ?? '';
  const statusParam = searchParams.get('status');
  const statusFilter: StatusFilter =
    statusParam === 'online' || statusParam === 'offline' ? statusParam : 'all';
  const updateNodeFilters = (patch: { q?: string; status?: StatusFilter }) => {
    const next = new URLSearchParams(searchParams);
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
  const [reconcilingId, setReconcilingId] = useState<number | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [createAdvancedOpen, setCreateAdvancedOpen] = useState<string[]>([]);
  const [editingNode, setEditingNode] = useState<NodeItem | null>(null);
  const [editingSnapshot, setEditingSnapshot] = useState<{ name: string; publicHost: string; remark: string } | null>(null);
  const [enrollModal, setEnrollModal] = useState<{
    nodeId: number;
    nodeName: string;
    agentService: string;
    token: string;
  } | null>(null);
  const [serviceEditing, setServiceEditing] = useState(false);
  const [serviceMode, setServiceMode] = useState<AgentServiceMode>('default');
  const [serviceSuffix, setServiceSuffix] = useState('');
  const [expectedService, setExpectedService] = useState('');
  const [serviceTouched, setServiceTouched] = useState(false);
  const [rotatingToken, setRotatingToken] = useState(false);
  const [insecure, setInsecure] = useState(false);
  const [logsModal, setLogsModal] = useState<{
    open: boolean;
    coreType: CoreType;
    lines: string[];
    loading: boolean;
  }>({ open: false, coreType: 'xray', lines: [], loading: false });
  const [form] = Form.useForm();
  const [editForm] = Form.useForm();

  const parsedNodeId = useMemo(() => {
    if (!nodeId) return null;
    const n = Number(nodeId);
    return Number.isInteger(n) && n > 0 ? n : -1;
  }, [nodeId]);
  const drawerOpen = parsedNodeId !== null;

  const { data: nodes = [], isLoading } = useQuery({
    queryKey: ['nodes'],
    queryFn: () => apiRequest<NodeItem[]>('/api/nodes'),
    refetchInterval: wsConnected ? 30_000 : 4_000,
  });

  const assets = useNodeAssets();
  const assetMap = assets.data;
  const activeNode = useMemo(
    () => (parsedNodeId && parsedNodeId > 0 ? nodes.find((n) => n.id === parsedNodeId) ?? null : null),
    [nodes, parsedNodeId],
  );
  const activeCoreSlots = useMemo(() => sortNodeCores(activeNode?.cores), [activeNode?.cores]);
  const installedCount = useMemo(() => getInstalledCores(activeNode).length, [activeNode]);

  const updateCount = nodes.filter(canUpdateAgent).length;
  const onlineCount = useMemo(() => nodes.filter((n) => n.online).length, [nodes]);
  const filteredNodes = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return nodes.filter((n) => {
      if (statusFilter === 'online' && !n.online) return false;
      if (statusFilter === 'offline' && n.online) return false;
      if (!q) return true;
      const asset = assetMap?.get(n.id);
      return (
        (asset && [asset.region, asset.provider, ...asset.tags].some((value) => value.toLowerCase().includes(q))) ||
        n.name.toLowerCase().includes(q) ||
        (n.publicHost || '').toLowerCase().includes(q) ||
        (n.agentService || '').toLowerCase().includes(q) ||
        (n.publicIpv4 || '').toLowerCase().includes(q) ||
        (n.hostname || '').toLowerCase().includes(q) ||
        (n.remark || '').toLowerCase().includes(q)
      );
    });
  }, [nodes, keyword, statusFilter, assetMap]);

  const applyNodeToCache = (updated: NodeItem) => {
    qc.setQueryData<NodeItem[]>(['nodes'], (prev) => {
      if (!prev) return prev;
      const idx = prev.findIndex((n) => n.id === updated.id);
      if (idx === -1) return prev;
      const next = [...prev];
      next[idx] = updated;
      return next;
    });
    qc.invalidateQueries({ queryKey: ['nodes'] });
  };

  const syncServiceDraft = (fullService: string) => {
    const normalized = (fullService || '').trim();
    const isCustom = normalized !== '' && normalized !== DEFAULT_AGENT_SERVICE;
    setServiceMode(isCustom ? 'custom' : 'default');
    setServiceSuffix(extractAgentServiceSuffix(normalized));
    setExpectedService(isCustom ? normalized : '');
    setServiceTouched(false);
  };

  const openEditModal = (node: NodeItem) => {
    const snapshot = {
      name: node.name || '',
      publicHost: node.publicHost || '',
      remark: node.remark || '',
    };
    setEditingNode(node);
    setEditingSnapshot(snapshot);
    editForm.setFieldsValue(snapshot);
  };

  const enrollNode = useMemo(
    () => (enrollModal ? nodes.find((n) => n.id === enrollModal.nodeId) ?? null : null),
    [nodes, enrollModal],
  );
  const savedAgentService = enrollNode ? (enrollNode.agentService || '') : (enrollModal?.agentService || '');
  const enrollNodeDeployed = isNodeDeployed(enrollNode);
  const draftAgentService = serviceMode === 'custom' ? toFullAgentService(serviceSuffix) : '';
  const serviceValidationErr = serviceMode === 'custom'
    ? getAgentServiceSuffixError(serviceSuffix, tx, true)
    : null;
  const isServiceDirty = Boolean(enrollModal) && serviceEditing && (
    serviceMode === 'default'
      ? savedAgentService !== ''
      : serviceSuffix.trim() === '' || draftAgentService !== savedAgentService
  );
  const isExternalServiceChanged = Boolean(enrollModal) && serviceEditing && savedAgentService !== expectedService;
  const displayInstanceService = serviceEditing && !serviceValidationErr ? draftAgentService : savedAgentService;

  const createMutation = useMutation({
    mutationFn: (values: { name: string; publicHost?: string; agentServiceSuffix?: string; remark?: string }) =>
      apiRequest<NodeWithEnroll>('/api/nodes', {
        method: 'POST',
        body: JSON.stringify({
          name: values.name,
          publicHost: values.publicHost ?? '',
          agentService: toFullAgentService(values.agentServiceSuffix),
          remark: values.remark ?? '',
        }),
      }),
    onSuccess: (data) => {
      setCreateOpen(false);
      setCreateAdvancedOpen([]);
      form.resetFields();
      qc.invalidateQueries({ queryKey: ['nodes'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      qc.invalidateQueries({ queryKey: ['node-assets'] });
      const initialService = data.node.agentService || '';
      setEnrollModal({
        nodeId: data.node.id,
        nodeName: data.node.name,
        agentService: initialService,
        token: data.enrollToken,
      });
      syncServiceDraft(initialService);
      setServiceEditing(true);
    },
    onError: (e: Error) => message.error(e.message),
  });

  const updateMutation = useMutation({
    mutationFn: (payload: {
      id: number;
      patch: Partial<{ name: string; publicHost: string; remark: string }>;
    }) =>
      apiRequest<NodeItem>(`/api/nodes/${payload.id}`, {
        method: 'PUT',
        body: JSON.stringify(payload.patch),
      }),
    onSuccess: (updated) => {
      setEditingNode(null);
      setEditingSnapshot(null);
      applyNodeToCache(updated);
      message.success(tx('节点信息已更新', 'Node updated'));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const updateAgentServiceMutation = useMutation({
    mutationFn: (payload: { nodeId: number; agentService: string; expectedAgentService: string }) =>
      apiRequest<NodeItem>(`/api/nodes/${payload.nodeId}/agent-service`, {
        method: 'PATCH',
        body: JSON.stringify({
          agentService: payload.agentService,
          expectedAgentService: payload.expectedAgentService,
        }),
      }),
    onSuccess: (updated) => {
      applyNodeToCache(updated);
      const nextSvc = updated.agentService || '';
      setEnrollModal((prev) =>
        prev && prev.nodeId === updated.id ? { ...prev, agentService: nextSvc } : prev,
      );
      syncServiceDraft(nextSvc);
      if (isNodeDeployed(updated)) {
        setServiceEditing(false);
      }
      message.success(tx('Agent 服务名已保存', 'Agent service name saved'));
    },
    onError: (err: Error, vars) => {
      if (err instanceof ApiError && err.status === 409) {
        const latest = err.obj as NodeItem | undefined;
        if (latest && typeof latest.id === 'number') {
          applyNodeToCache(latest);
          const latestSvc = latest.agentService || '';
          setEnrollModal((prev) =>
            prev && prev.nodeId === vars.nodeId ? { ...prev, agentService: latestSvc } : prev,
          );
          syncServiceDraft(latestSvc);
        } else {
          qc.invalidateQueries({ queryKey: ['nodes'] });
        }
        message.warning(
          tx(
            '该节点的 Agent 服务名已被其他操作修改，已刷新为最新值，请确认后再保存',
            'Agent service name was modified by another request; refreshed to the latest value, please review and try again',
          ),
        );
        return;
      }
      message.error(err.message);
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/nodes/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      navigate('/nodes', { replace: true });
      qc.invalidateQueries({ queryKey: ['nodes'] });
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      qc.invalidateQueries({ queryKey: ['node-assets'] });
      qc.invalidateQueries({ queryKey: ['/api/settings/public-status'] });
      qc.invalidateQueries({ queryKey: ['overview-tasks'] });
      message.success(tx('节点已删除', 'Node deleted'));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const updateAgentMutation = useMutation({
    mutationFn: ({ id, latestAgentVersion }: NodeItem) => {
      if (!latestAgentVersion) throw new Error(tx('请刷新版本后再试', 'Refresh the version and try again'));
      return apiRequest<NodeItem>(`/api/nodes/${id}/agent/update?targetVersion=${encodeURIComponent(latestAgentVersion)}`, { method: 'POST' });
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['nodes'] });
      message.success(tx('Agent 更新指令已下发，节点将在数秒内自动重启并重连', 'Agent update sent; node will restart and reconnect in a few seconds'));
    },
    onError: (e: Error) => {
      qc.invalidateQueries({ queryKey: ['nodes'] });
      message.error(e.message);
    },
  });

  const openCommandsModal = (node: NodeItem, opts?: { editService?: boolean }) => {
    const initialService = node.agentService || '';
    setEnrollModal({
      nodeId: node.id,
      nodeName: node.name,
      agentService: initialService,
      token: '',
    });
    syncServiceDraft(initialService);
    setServiceEditing(Boolean(opts?.editService) || !isNodeDeployed(node));
  };

  const closeCommandsModal = () => {
    setEnrollModal(null);
    setInsecure(false);
    setServiceEditing(false);
    setServiceMode('default');
    setServiceSuffix('');
    setExpectedService('');
    setServiceTouched(false);
  };

  const handleSaveAgentService = () => {
    if (!enrollModal) return;
    if (serviceMode === 'custom' && serviceValidationErr) {
      setServiceTouched(true);
      return;
    }
    updateAgentServiceMutation.mutate({
      nodeId: enrollModal.nodeId,
      agentService: draftAgentService,
      expectedAgentService: expectedService,
    });
  };

  const handleEditSubmit = (values: { name: string; publicHost?: string; remark?: string }) => {
    if (!editingNode) return;
    const nextName = (values.name ?? '').trim();
    const nextHost = (values.publicHost ?? '').trim();
    const nextRemark = (values.remark ?? '').trim();
    const patch: Partial<{ name: string; publicHost: string; remark: string }> = {};
    if (!editingSnapshot || nextName !== editingSnapshot.name.trim()) patch.name = nextName;
    if (!editingSnapshot || nextHost !== editingSnapshot.publicHost.trim()) patch.publicHost = nextHost;
    if (!editingSnapshot || nextRemark !== editingSnapshot.remark.trim()) patch.remark = nextRemark;
    if (Object.keys(patch).length === 0) {
      setEditingNode(null);
      setEditingSnapshot(null);
      return;
    }
    updateMutation.mutate({ id: editingNode.id, patch });
  };

  const rotateToken = async (nodeId: number) => {
    setRotatingToken(true);
    try {
      const res = await apiRequest<{ enrollToken: string }>(`/api/nodes/${nodeId}/enroll-token`, { method: 'POST' });
      setEnrollModal((prev) => (prev && prev.nodeId === nodeId ? { ...prev, token: res.enrollToken } : prev));
      message.success(tx('已生成新的安装令牌', 'Generated new enroll token'));
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('生成令牌失败', 'Failed to generate token'));
    } finally {
      setRotatingToken(false);
    }
  };

  const openLogs = async (targetId: number, coreType: CoreType) => {
    setLogsModal({ open: true, coreType, lines: [], loading: true });
    try {
      const lines = await apiRequest<string[]>(
        `/api/nodes/${targetId}/cores/${encodeURIComponent(coreType)}/logs?lines=200`,
      );
      setLogsModal({ open: true, coreType, lines: lines ?? [], loading: false });
    } catch (e) {
      setLogsModal((prev) => ({ ...prev, loading: false }));
      message.error(e instanceof Error ? e.message : tx('读取日志失败', 'Failed to load logs'));
    }
  };

  const buildAgentCmd = (action: 'install' | 'update' | 'uninstall', token: string, agentService?: string) => {
    const origin = window.location.origin;
    const curlInsecure = insecure ? ' -k' : '';
    const scriptInsecure = insecure && action !== 'uninstall' ? ' --insecure' : '';
    const enroll = action === 'install' ? ` --token ${token || '<ENROLL_TOKEN>'}` : '';
    const serviceFlag = agentService ? ` --service ${agentService}` : '';
    return `curl -fsSL${curlInsecure} ${origin}/install-agent.sh | sh -s -- ${action}${enroll}${serviceFlag}${scriptInsecure}`;
  };

  const dockerAgentConfig = enrollModal?.token ? JSON.stringify({
    masterUrl: window.location.origin,
    enrollToken: enrollModal.token,
    ...(insecure && { insecureTls: true }),
  }, null, 2) : '';

  const agentServiceSuffixRule = {
    validator: (_: unknown, value?: string) => {
      const err = getAgentServiceSuffixError(value, tx, false);
      return err ? Promise.reject(new Error(err)) : Promise.resolve();
    },
  };

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('节点与内核管理', 'Nodes & Cores')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx(
              '先部署零端口 Agent 建立反向连接，再按需为节点安装并托管代理内核',
              'Deploy a zero-port Agent to connect back, then install and manage proxy cores on demand',
            )}
          </Typography.Text>
        </div>

        <div className="mcui-filter-bar">
          <Input
            allowClear
            autoComplete="off"
            prefix={<SearchOutlined />}
            placeholder={tx('名称 / IP / 地区 / 标签 / 服务商', 'Name / IP / region / tag / provider')}
            value={keyword}
            onChange={(e) => updateNodeFilters({ q: e.target.value })}
            style={{ flex: '1 1 190px', minWidth: 180, maxWidth: 260 }}
          />
          <Segmented
            value={statusFilter}
            onChange={(v) => updateNodeFilters({ status: v as StatusFilter })}
            options={[
              { label: tx(`全部 (${nodes.length})`, `All (${nodes.length})`), value: 'all' },
              { label: tx(`在线 (${onlineCount})`, `Online (${onlineCount})`), value: 'online' },
              { label: tx(`离线 (${nodes.length - onlineCount})`, `Offline (${nodes.length - onlineCount})`), value: 'offline' },
            ]}
          />
          <Button icon={<CloudUploadOutlined />} disabled={!updateCount} onClick={() => navigate('/nodes/batch-update')}>
            {tx('批量更新', 'Batch update')} ({updateCount})
          </Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>
            {tx('添加节点', 'Add Node')}
          </Button>
        </div>
      </div>

      {nodes.length === 0 && isLoading ? (
        <div className="node-grid">
          {[0, 1, 2].map((key) => (
            <Card key={key} className="mcui-card" size="small">
              <Skeleton active paragraph={{ rows: 3 }} />
            </Card>
          ))}
        </div>
      ) : nodes.length === 0 && !isLoading ? (
        <Card className="mcui-card">
          <Empty description={tx('尚未添加任何节点', 'No nodes yet')}>
            <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>
              {tx('创建第一台节点', 'Add First Node')}
            </Button>
          </Empty>
        </Card>
      ) : filteredNodes.length === 0 ? (
        <Card className="mcui-card">
          <Empty description={tx('没有符合当前筛选条件的节点', 'No nodes match the current filter')}>
            <Button onClick={() => updateNodeFilters({ q: '', status: 'all' })}>
              {tx('重置筛选', 'Reset Filters')}
            </Button>
          </Empty>
        </Card>
      ) : (
        <div className="node-grid">
          {filteredNodes.map((n) => {
            const memPct = n.memTotal > 0 ? Math.min(100, Math.round((n.memUsed / n.memTotal) * 100)) : 0;
            const cpuPct = Math.min(100, Math.round(n.cpuPercent));
            return (
              <Card
                key={n.id}
                className="mcui-node-card"
                size="small"
                hoverable
                onClick={() => navigate(`/nodes/${n.id}`)}
                title={
                  <div className="mcui-node-card-title">
                    <span className={`mcui-dot ${n.online ? 'mcui-dot-online' : 'mcui-dot-offline'}`} />
                    <Tooltip title={n.name}>
                      <span className="mcui-node-card-name">{n.name}</span>
                    </Tooltip>
                    {n.configDirty && (
                      <Tag color="warning" style={{ marginInlineEnd: 0, flexShrink: 0 }}>
                        {tx('待同步', 'Pending Sync')}
                      </Tag>
                    )}
                    {n.agentUpdateState === 'updating' ? (
                      <Tag color="processing" style={{ marginInlineEnd: 0, flexShrink: 0 }}>
                        {tx('更新中', 'Updating')}
                      </Tag>
                    ) : n.agentUpdateAvailable ? (
                      <Tooltip title={tx(`Agent 可更新: ${n.agentVersion || '-'} → ${n.latestAgentVersion}`, `Agent update available: ${n.agentVersion || '-'} → ${n.latestAgentVersion}`)}>
                        <Tag color="processing" style={{ marginInlineEnd: 0, flexShrink: 0 }}>
                          {tx('可更新', 'Update')}
                        </Tag>
                      </Tooltip>
                    ) : null}
                  </div>
                }
                extra={
                  <Space size={2} onClick={(e) => e.stopPropagation()}>
                    {n.agentUpdateAvailable && n.online && (
                      n.agentCanSelfUpdate ? (
                        <Popconfirm
                          key={n.latestAgentVersion}
                          title={tx(`更新 Agent 至 ${n.latestAgentVersion}？`, `Update Agent to ${n.latestAgentVersion}?`)}
                          description={tx('更新期间 Agent 将短暂重启约 3 秒', 'Agent will restart briefly (~3s) during update')}
                          onConfirm={() => updateAgentMutation.mutate(n)}
                          disabled={n.agentUpdateState === 'updating' || updateAgentMutation.isPending}
                        >
                          <Button
                            size="small"
                            type="text"
                            icon={<CloudUploadOutlined />}
                            loading={n.agentUpdateState === 'updating'}
                            title={tx(`一键更新 Agent (${n.latestAgentVersion})`, `Update Agent (${n.latestAgentVersion})`)}
                            aria-label={tx(`一键更新 Agent (${n.latestAgentVersion})`, `Update Agent (${n.latestAgentVersion})`)}
                            style={{ color: 'var(--mcui-accent)' }}
                          />
                        </Popconfirm>
                      ) : (
                        <Tooltip title={tx('当前 Agent 版本不支持远程一键更新，点击查看手动更新命令', 'This Agent version does not support remote self-update; click to view manual update command')}>
                          <Button
                            size="small"
                            type="text"
                            icon={<CloudUploadOutlined />}
                            onClick={() => openCommandsModal(n)}
                          />
                        </Tooltip>
                      )
                    )}
                    <Tooltip title={tx('查看该节点入站', 'View node inbounds')}>
                      <Button
                        size="small"
                        type="text"
                        icon={<ApartmentOutlined />}
                        onClick={() => navigate(`/inbounds?node=${n.id}`)}
                      />
                    </Tooltip>
                    <Tooltip title={tx('操作命令', 'Agent commands')}>
                      <Button size="small" type="text" icon={<CopyOutlined />} onClick={() => openCommandsModal(n)} />
                    </Tooltip>
                    <Tooltip title={tx('编辑节点', 'Edit node')}>
                      <Button
                        size="small"
                        type="text"
                        icon={<EditOutlined />}
                        onClick={() => openEditModal(n)}
                      />
                    </Tooltip>
                  </Space>
                }
              >
                <Space orientation="vertical" size={12} style={{ width: '100%' }}>
                  <AssetSummary asset={assetMap?.get(n.id)} />
                  <div className="mcui-kv-row">
                    <Typography.Text type="secondary" className="mcui-kv-label">
                      {tx('出口地址', 'Endpoint')}
                    </Typography.Text>
                    <Tooltip title={n.publicHost || n.publicIpv4 || tx('等待上报', 'Pending')}>
                      <span className="mono mcui-kv-value">{n.publicHost || n.publicIpv4 || tx('等待上报...', 'Pending...')}</span>
                    </Tooltip>
                  </div>

                  <div className="mcui-kv-row">
                    <Typography.Text type="secondary" className="mcui-kv-label">
                      {tx('代理内核', 'Proxy Cores')}
                    </Typography.Text>
                    <div style={{ textAlign: 'right', minWidth: 0 }}>
                      <NodeCoreSummary
                        cores={n.cores}
                        emptyText={tx('未安装 · 点击部署', 'Not installed · Click to deploy')}
                        maxInline={2}
                        showStateText={false}
                      />
                    </div>
                  </div>

                  <div className="mcui-form-grid-2">
                    <div>
                      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11.5 }}>
                        <Typography.Text type="secondary">CPU</Typography.Text>
                        <span className="mono">{n.cpuPercent.toFixed(1)}%</span>
                      </div>
                      <Progress
                        percent={cpuPct}
                        size="small"
                        showInfo={false}
                        strokeColor={cpuPct >= 85 ? 'var(--mcui-danger)' : cpuPct >= 70 ? 'var(--mcui-warning)' : 'var(--mcui-accent)'}
                      />
                    </div>
                    <div>
                      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11.5 }}>
                        <Typography.Text type="secondary">{tx('内存', 'Memory')}</Typography.Text>
                        <span className="mono">{memPct}%</span>
                      </div>
                      <Progress
                        percent={memPct}
                        size="small"
                        showInfo={false}
                        strokeColor={memPct >= 85 ? 'var(--mcui-danger)' : memPct >= 70 ? 'var(--mcui-warning)' : 'var(--mcui-success)'}
                      />
                    </div>
                  </div>

                  <div
                    className="mono"
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      gap: 8,
                      fontSize: 12,
                      paddingTop: 6,
                      borderTop: '1px solid var(--mcui-border)',
                      color: 'var(--mcui-text-secondary)',
                    }}
                  >
                    <span className="mcui-nowrap">↑ {formatSpeed(n.netUpRate)}</span>
                    <span className="mcui-nowrap">↓ {formatSpeed(n.netDownRate)}</span>
                    <span className="mcui-nowrap">{n.online ? formatUptime(n.uptime) : tx('离线', 'Offline')}</span>
                  </div>
                </Space>
              </Card>
            );
          })}
        </div>
      )}

      {/* Create Node Modal */}
      <Modal
        title={tx('添加 Agent 节点', 'Add Agent Node')}
        open={createOpen}
        onCancel={() => {
          setCreateOpen(false);
          setCreateAdvancedOpen([]);
          form.resetFields();
        }}
        onOk={() => form.submit()}
        confirmLoading={createMutation.isPending}
      >
        <Form form={form} layout="vertical" autoComplete="off" onFinish={(v) => createMutation.mutate(v)}>
          <Form.Item name="name" label={tx('节点名称', 'Node Name')} rules={[{ required: true, message: tx('请输入节点名称', 'Please enter node name') }]}>
            <Input placeholder={tx('例如: HK-BGP-01 / Tokyo-CN2', 'e.g. HK-BGP-01 / Tokyo-CN2')} />
          </Form.Item>
          <Form.Item
            name="publicHost"
            label={tx('客户端连接域名或公网 IP (选填)', 'Public Host / IP (optional)')}
            extra={tx('留空时订阅链接自动使用 Agent 探测上报的公网 IP', 'Leave blank to use the public IP reported by the Agent in subscriptions')}
          >
            <Input placeholder={tx('例如: hk1.example.com 或 203.0.113.8', 'e.g. hk1.example.com or 203.0.113.8')} />
          </Form.Item>
          <Form.Item name="remark" label={tx('备注', 'Remark')}>
            <Input placeholder={tx('机房 / 带宽备注', 'Datacenter / bandwidth note')} />
          </Form.Item>
          <Collapse
            ghost
            size="small"
            activeKey={createAdvancedOpen}
            onChange={(keys) => setCreateAdvancedOpen(Array.isArray(keys) ? keys : [keys])}
            items={[
              {
                key: 'advanced',
                label: (
                  <Typography.Text type="secondary">
                    {tx('高级选项（一机多 Agent）', 'Advanced Options (Multi-Agent Host)')}
                  </Typography.Text>
                ),
                children: (
                  <Form.Item
                    name="agentServiceSuffix"
                    label={tx('Agent 服务名后缀 (选填)', 'Agent Service Suffix (optional)')}
                    rules={[agentServiceSuffixRule]}
                    extra={tx(
                      '留空使用默认服务名 mcui-agent；填写后自动添加固定前缀 mcui-agent-，按服务名隔离二进制、配置、数据与防火墙规则。也可创建后在「Agent 操作命令」弹窗中配置。',
                      'Leave blank for default mcui-agent. Custom values use the fixed mcui-agent- prefix with isolated binary, config, data, and firewall rules. You can also configure this in Agent Commands after creation.',
                    )}
                    style={{ marginBottom: 4 }}
                  >
                    <Input
                      prefix={
                        <Typography.Text type="secondary" className="mono" style={{ userSelect: 'none' }}>
                          {CUSTOM_AGENT_SERVICE_PREFIX}
                        </Typography.Text>
                      }
                      placeholder={tx('例如: node2 / hk-b', 'e.g. node2 / hk-b')}
                    />
                  </Form.Item>
                ),
              },
            ]}
          />
        </Form>
      </Modal>

      {/* Edit Node Modal */}
      <Modal
        title={tx('编辑节点', 'Edit Node')}
        open={!!editingNode}
        onCancel={() => {
          setEditingNode(null);
          setEditingSnapshot(null);
        }}
        onOk={() => editForm.submit()}
        confirmLoading={updateMutation.isPending}
      >
        <Form
          form={editForm}
          layout="vertical"
          autoComplete="off"
          onFinish={handleEditSubmit}
        >
          <Form.Item name="name" label={tx('节点名称', 'Node Name')} rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="publicHost" label={tx('连接域名 / 公网 IP', 'Public Host / IP')}>
            <Input />
          </Form.Item>
          <Form.Item name="remark" label={tx('备注', 'Remark')}>
            <Input />
          </Form.Item>
        </Form>
      </Modal>

      {/* Agent operation commands */}
      <Modal
        title={tx(`Agent 操作命令 — ${enrollNode?.name ?? enrollModal?.nodeName ?? ''}`, `Agent Commands — ${enrollNode?.name ?? enrollModal?.nodeName ?? ''}`)}
        open={!!enrollModal}
        onCancel={closeCommandsModal}
        footer={null}
        width={720}
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <div>
            <Typography.Text strong>{tx('配置选项', 'Options')}</Typography.Text>
            <div style={{ marginTop: 8, display: 'flex', flexDirection: 'column', gap: 8 }}>
              <Space wrap align="center">
                <Typography.Text type="secondary">{tx('Agent 服务名：', 'Agent Service:')}</Typography.Text>
                {!serviceEditing ? (
                  <>
                    <Tag className="mono" style={{ marginInlineEnd: 0 }}>
                      {savedAgentService || DEFAULT_AGENT_SERVICE}
                    </Tag>
                    <Button
                      size="small"
                      type="link"
                      icon={<EditOutlined />}
                      style={{ paddingInline: 4 }}
                      onClick={() => {
                        syncServiceDraft(savedAgentService);
                        setServiceEditing(true);
                      }}
                    >
                      {tx('更改', 'Change')}
                    </Button>
                  </>
                ) : (
                  <Segmented<AgentServiceMode>
                    size="small"
                    value={serviceMode}
                    onChange={(nextMode) => {
                      setServiceMode(nextMode);
                      setServiceTouched(false);
                      if (nextMode === 'custom' && !serviceSuffix && savedAgentService) {
                        setServiceSuffix(extractAgentServiceSuffix(savedAgentService));
                      }
                    }}
                    options={[
                      { label: tx(`默认 (${DEFAULT_AGENT_SERVICE})`, `Default (${DEFAULT_AGENT_SERVICE})`), value: 'default' },
                      { label: tx(`自定义 (${CUSTOM_AGENT_SERVICE_PREFIX}*)`, `Custom (${CUSTOM_AGENT_SERVICE_PREFIX}*)`), value: 'custom' },
                    ]}
                  />
                )}
              </Space>

              {serviceEditing && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                  {serviceMode === 'custom' && (
                    <Input
                      value={serviceSuffix}
                      status={serviceTouched && serviceValidationErr ? 'error' : undefined}
                      onChange={(e) => {
                        setServiceSuffix(e.target.value);
                        setServiceTouched(true);
                      }}
                      prefix={
                        <Typography.Text type="secondary" className="mono" style={{ userSelect: 'none' }}>
                          {CUSTOM_AGENT_SERVICE_PREFIX}
                        </Typography.Text>
                      }
                      placeholder={tx('例如: node2 / hk-b', 'e.g. node2 / hk-b')}
                      aria-label={tx('Agent 服务名后缀', 'Agent service suffix')}
                    />
                  )}
                  {serviceMode === 'custom' && serviceTouched && serviceValidationErr && (
                    <Typography.Text type="danger" style={{ fontSize: 12 }}>
                      {serviceValidationErr}
                    </Typography.Text>
                  )}
                  {isExternalServiceChanged && (
                    <Alert
                      type="warning"
                      showIcon
                      title={tx(
                        `该节点服务名已被其他操作更新为 ${savedAgentService || DEFAULT_AGENT_SERVICE}，保存时将执行并发冲突校验。`,
                        `This node's service name was updated elsewhere to ${savedAgentService || DEFAULT_AGENT_SERVICE}; saving will check for conflicts.`,
                      )}
                      action={
                        <Button size="small" onClick={() => syncServiceDraft(savedAgentService)}>
                          {tx('载入最新值', 'Load latest')}
                        </Button>
                      }
                    />
                  )}
                  <Space size={8} wrap>
                    <Button
                      size="small"
                      type="primary"
                      loading={updateAgentServiceMutation.isPending}
                      disabled={!isServiceDirty || Boolean(serviceValidationErr)}
                      onClick={handleSaveAgentService}
                    >
                      {tx('保存服务名', 'Save Service Name')}
                    </Button>
                    {(enrollNodeDeployed || isServiceDirty) && (
                      <Button
                        size="small"
                        disabled={updateAgentServiceMutation.isPending}
                        onClick={() => {
                          syncServiceDraft(savedAgentService);
                          if (enrollNodeDeployed) {
                            setServiceEditing(false);
                          }
                        }}
                      >
                        {enrollNodeDeployed ? tx('取消', 'Cancel') : tx('还原', 'Revert')}
                      </Button>
                    )}
                    {isServiceDirty && (
                      <Typography.Text type="warning" style={{ fontSize: 12 }}>
                        {tx('有未保存更改，保存后可复制最新命令', 'Unsaved changes; save before copying commands')}
                      </Typography.Text>
                    )}
                  </Space>
                  {enrollNodeDeployed && (
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {tx(
                        '修改仅更新主控记录与操作命令，不会自动重命名服务器上已安装的服务。',
                        'Changing this only updates the saved record and generated commands; it does not rename an installed service on the server.',
                      )}
                    </Typography.Text>
                  )}
                </div>
              )}

              {displayInstanceService && (
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {isServiceDirty ? tx('预览路径：', 'Preview paths: ') : tx('实例路径：', 'Instance paths: ')}
                  <span className="mono">
                    {`/usr/local/bin/${displayInstanceService} · /etc/${displayInstanceService}/agent.json · /var/lib/${displayInstanceService}`}
                  </span>
                </Typography.Text>
              )}
              <Space>
                <Switch checked={insecure} onChange={setInsecure} aria-label={tx('关闭证书校验', 'Skip TLS verification')} />
                <Typography.Text>{tx('关闭证书校验（insecure）', 'Skip TLS certificate verification (insecure)')}</Typography.Text>
              </Space>
            </div>
          </div>
          <Collapse
            key={enrollModal?.nodeId}
            size="small"
            items={[{
              key: 'docker',
              label: tx('Docker Compose 部署（高级）', 'Docker Compose deployment (advanced)'),
              children: (
                <Space orientation="vertical" style={{ width: '100%' }}>
                  <Typography.Text>
                    {tx(
                      '仅首次安装：将配置保存到 agent-config/agent.json（权限 600）。注册后不要覆盖。容器使用宿主机网络，升级请拉取新镜像，不使用服务名和下方脚本。',
                      'First install only: save as agent-config/agent.json (mode 600). Never overwrite after enrollment. Uses host networking. Update by pulling a new image; service names and scripts below do not apply.',
                    )}
                  </Typography.Text>
                  {dockerAgentConfig ? (
                    <Typography.Paragraph className="code-box mono" style={{ whiteSpace: 'pre-wrap', margin: 0 }} copyable={{ text: dockerAgentConfig }}>
                      {dockerAgentConfig}
                    </Typography.Paragraph>
                  ) : (
                    <Typography.Text type="secondary">
                      {tx('如需首次安装，请先在下方生成安装令牌。', 'For a new installation, generate an enroll token below first.')}
                    </Typography.Text>
                  )}
                  <Typography.Link
                    href={tx('https://github.com/hurried9326/mcui#docker-agent', 'https://github.com/hurried9326/mcui/blob/master/README_EN.md#docker-agent')}
                    target="_blank" rel="noopener noreferrer"
                  >
                    {tx('查看 Compose 文件、启动和升级步骤', 'Compose file, startup and upgrade instructions')}
                  </Typography.Link>
                </Space>
              ),
            }]}
          />
          <Alert
            type="info"
            showIcon
            title={tx(
              '以下脚本请在节点服务器上以 root 身份执行。Agent 主动连接主控，默认不安装代理内核。同一台主机部署多个 Agent 时请确保各实例使用不同的服务名与不重叠的入站端口。',
              'Run the scripts below as root on the node server. The Agent connects outbound to the master and installs no proxy cores by default. When running multiple Agents on one host, use distinct service names and non-overlapping inbound ports.',
            )}
          />
          {([['install', tx('安装', 'Install')], ['update', tx('更新', 'Update')], ['uninstall', tx('卸载', 'Uninstall')]] as const).map(([action, label]) => (
            <div key={action}>
              <Space style={{ width: '100%', justifyContent: 'space-between', marginBottom: 6 }}>
                <Typography.Text strong>{label} Agent</Typography.Text>
                <Space size={8}>
                  {action === 'install' && enrollModal && (
                    <Button
                      size="small"
                      icon={<SyncOutlined />}
                      loading={rotatingToken}
                      onClick={() => rotateToken(enrollModal.nodeId)}
                    >
                      {enrollModal.token ? tx('轮换安装令牌', 'Rotate Token') : tx('生成安装令牌', 'Generate Token')}
                    </Button>
                  )}
                  <Button
                    size="small"
                    icon={<CopyOutlined />}
                    disabled={isServiceDirty || (action === 'install' && !enrollModal?.token)}
                    onClick={async () => {
                      if (!enrollModal) return;
                      try {
                        await copyToClipboard(buildAgentCmd(action, enrollModal.token, savedAgentService));
                        message.success(tx(`${label}命令已复制`, `${label} command copied`));
                      } catch (e) {
                        message.error(e instanceof Error ? e.message : tx('复制失败，请手动复制命令', 'Copy failed, please copy manually'));
                      }
                    }}
                  >
                    {tx('复制', 'Copy')}
                  </Button>
                </Space>
              </Space>
              <div className="code-box mono">{enrollModal ? buildAgentCmd(action, enrollModal.token, savedAgentService) : ''}</div>
            </div>
          ))}
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {tx(
              '安装令牌仅可使用一次，有效期 24 小时。更新保留节点配置和凭证；卸载会删除 Agent 程序、服务、配置以及节点上的全部 Agent 数据和内核文件。支持 systemd（Debian / Ubuntu / RHEL 等）与 OpenRC（Alpine Linux）；若无 curl 可先安装 curl 或改用 wget -qO- 拉取脚本。',
              'Enroll tokens are single-use and valid for 24 hours. Update preserves node config and credentials; uninstall removes the Agent binary, service, config, and all core data on the node. Supports systemd (Debian / Ubuntu / RHEL, etc.) and OpenRC (Alpine Linux); if curl is missing, install curl or use wget -qO- to fetch the script.',
            )}
          </Typography.Text>
        </Space>
      </Modal>

      {/* Node Detail & Multi-Core Slots Drawer (synced with /nodes/:nodeId) */}
      <Drawer
        classNames={{ header: 'mcui-node-header' }}
        title={
          activeNode ? (
            <div className="mcui-node-title">
              <Badge status={activeNode.online ? 'success' : 'default'} />
              <span className="mcui-ellipsis" title={activeNode.name}>{activeNode.name}</span>
              <Tag>{activeNode.online ? tx('在线', 'Online') : tx('离线', 'Offline')}</Tag>
            </div>
          ) : (
            tx('节点详情', 'Node Details')
          )
        }
        size="large"
        open={drawerOpen}
        onClose={() => navigate('/nodes')}
        extra={
          activeNode && (
            <Space size={6} wrap>
              <Button
                size="small"
                icon={<EditOutlined />}
                onClick={() => openEditModal(activeNode)}
              >
                {tx('编辑', 'Edit')}
              </Button>
              <Button
                size="small"
                icon={<ApartmentOutlined />}
                onClick={() => navigate(`/inbounds?node=${activeNode.id}`)}
              >
                {tx('入站列表', 'Inbounds')}
              </Button>
              <Button
                size="small"
                icon={<SyncOutlined spin={reconcilingId === activeNode.id} />}
                loading={reconcilingId === activeNode.id}
                onClick={() => {
                  const targetId = activeNode.id;
                  setReconcilingId(targetId);
                  apiRequest(`/api/nodes/${targetId}/reconcile`, { method: 'POST' })
                    .then(() => message.success(tx('节点状态已同步', 'Node state reconciled')))
                    .catch((e: Error) => message.error(e.message))
                    .finally(() => setReconcilingId((prev) => (prev === targetId ? null : prev)));
                }}
              >
                {tx('强制同步', 'Reconcile')}
              </Button>
              <Popconfirm title={tx('确认删除该节点及其关联入站？', 'Delete this node and its associated inbounds?')} onConfirm={() => deleteMutation.mutate(activeNode.id)}>
                <Button size="small" danger icon={<DeleteOutlined />}>
                  {tx('删除', 'Delete')}
                </Button>
              </Popconfirm>
            </Space>
          )
        }
      >
        {!activeNode ? (
          isLoading ? (
            <div style={{ padding: 48, textAlign: 'center' }}>
              <Spin />
            </div>
          ) : (
            <Empty description={tx('未找到该节点，可能已被删除或路径无效', 'Node not found; it may have been deleted or the path is invalid')}>
              <Button type="primary" onClick={() => navigate('/nodes', { replace: true })}>
                {tx('返回节点列表', 'Back to Nodes')}
              </Button>
            </Empty>
          )
        ) : (
          <Space orientation="vertical" size={20} style={{ width: '100%' }}>
            <Descriptions className="mcui-descriptions" size="small" bordered column={{ xs: 1, sm: 2 }}>
              <Descriptions.Item label={tx('主机名', 'Hostname')}>{activeNode.hostname || '-'}</Descriptions.Item>
              <Descriptions.Item label={tx('系统架构', 'OS / Arch')}>
                {activeNode.os ? `${activeNode.os} / ${activeNode.arch}` : '-'}
              </Descriptions.Item>
              <Descriptions.Item label={tx('公网 IPv4', 'Public IPv4')}>{activeNode.publicIpv4 || '-'}</Descriptions.Item>
              <Descriptions.Item label={tx('公网 IPv6', 'Public IPv6')}>{activeNode.publicIpv6 || '-'}</Descriptions.Item>
              <Descriptions.Item label={tx('连接地址', 'Endpoint')}>{activeNode.publicHost || tx('自动使用公网 IP', 'Auto (public IP)')}</Descriptions.Item>
              <Descriptions.Item label={tx('Agent 服务名', 'Agent Service')}>
                <Space size={6} wrap>
                  <span className="mono">{activeNode.agentService || DEFAULT_AGENT_SERVICE}</span>
                  <Button
                    type="link"
                    size="small"
                    icon={<EditOutlined />}
                    style={{ paddingInline: 4, height: 'auto' }}
                    onClick={() => openCommandsModal(activeNode, { editService: true })}
                  >
                    {tx('更改', 'Change')}
                  </Button>
                </Space>
              </Descriptions.Item>
              <Descriptions.Item label={tx('内存占用', 'Memory')}>
                {activeNode.memTotal > 0
                  ? `${formatBytes(activeNode.memUsed)} / ${formatBytes(activeNode.memTotal)}`
                  : '-'}
              </Descriptions.Item>
              <Descriptions.Item label={tx('Agent 版本', 'Agent Version')}>
                <Space size={8} wrap>
                  <span className="mono">{activeNode.agentVersion || '-'}</span>
                  {activeNode.agentUpdateState === 'updating' ? (
                    <Tag color="processing">{tx('更新中...', 'Updating...')}</Tag>
                  ) : activeNode.agentUpdateAvailable ? (
                    <>
                      <Tag color="processing">{tx(`可更新至 ${activeNode.latestAgentVersion}`, `Update to ${activeNode.latestAgentVersion}`)}</Tag>
                      {activeNode.online && (
                        activeNode.agentCanSelfUpdate ? (
                          <Popconfirm
                            key={activeNode.latestAgentVersion}
                            title={tx(`确认将 Agent 更新至 ${activeNode.latestAgentVersion}？`, `Update Agent to ${activeNode.latestAgentVersion}?`)}
                            description={tx('Agent 下载校验完成后将自动重启，期间代理服务可能短暂中断数秒', 'Agent will restart automatically after verifying the download; proxy service may pause for a few seconds')}
                            onConfirm={() => updateAgentMutation.mutate(activeNode)}
                          >
                            <Button
                              size="small"
                              type="primary"
                              icon={<CloudUploadOutlined />}
                              loading={updateAgentMutation.isPending}
                            >
                              {tx('更新 Agent', 'Update Agent')}
                            </Button>
                          </Popconfirm>
                        ) : (
                          <Button size="small" icon={<CloudUploadOutlined />} onClick={() => openCommandsModal(activeNode)}>
                            {tx('手动更新', 'Manual Update')}
                          </Button>
                        )
                      )}
                    </>
                  ) : null}
                </Space>
              </Descriptions.Item>
              <Descriptions.Item label={tx('累计上行', 'Total Upload')}>{formatBytes(activeNode.netUpTotal)}</Descriptions.Item>
              <Descriptions.Item label={tx('累计下行', 'Total Download')}>{formatBytes(activeNode.netDownTotal)}</Descriptions.Item>
            </Descriptions>

            <NodeAssetCard key={`asset-${activeNode.id}`} asset={assetMap?.get(activeNode.id)} failed={assets.isError} />
            <NodePerformance key={activeNode.id} nodeId={activeNode.id} />

            {activeNode.agentUpdateState === 'failed' && activeNode.agentUpdateError && (
              <Alert type="error" showIcon title={tx(`Agent 更新失败: ${activeNode.agentUpdateError}`, `Agent update failed: ${activeNode.agentUpdateError}`)} />
            )}

            <div>
              <div className="mcui-section-header">
                <Space size={8}>
                  <Typography.Text strong style={{ fontSize: 14 }}>
                    {tx('内核插槽 (Core Slots)', 'Core Slots')}
                  </Typography.Text>
                  <Tag style={{ marginInlineEnd: 0 }}>
                    {installedCount} / {activeCoreSlots.length} {tx('已安装', 'installed')}
                  </Tag>
                </Space>
                <Button size="small" icon={<CopyOutlined />} onClick={() => openCommandsModal(activeNode)}>
                  {tx('Agent 命令', 'Agent Commands')}
                </Button>
              </div>

              {activeCoreSlots.length === 0 ? (
                <Card className="mcui-card" size="small">
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description={tx('节点尚未上报可用内核插槽，Agent 首次上线后将自动同步', 'No core slots reported yet; they will sync once the Agent comes online')}
                  >
                    <Button size="small" icon={<CopyOutlined />} onClick={() => openCommandsModal(activeNode)}>
                      {tx('查看 Agent 安装命令', 'View Agent Install Command')}
                    </Button>
                  </Empty>
                </Card>
              ) : (
                <Space orientation="vertical" size={12} style={{ width: '100%' }}>
                  {activeCoreSlots.map((slot) => (
                    <CoreSlotCard
                      key={slot.coreType}
                      nodeId={activeNode.id}
                      nodeOnline={activeNode.online}
                      slot={slot}
                      onOpenLogs={(ct) => openLogs(activeNode.id, ct)}
                      onOpenInbounds={(ct) =>
                        navigate(`/inbounds?node=${activeNode.id}&core=${encodeURIComponent(ct)}`)
                      }
                      onOpenRouting={
                        slot.coreType === 'xray'
                          ? () => navigate(`/routing?node=${activeNode.id}&core=xray`)
                          : undefined
                      }
                      onOpenSingboxRouting={
                        slot.coreType === 'sing-box'
                          ? () => navigate(`/routing?node=${activeNode.id}&core=sing-box`)
                          : undefined
                      }
                    />
                  ))}
                </Space>
              )}
            </div>
          </Space>
        )}
      </Drawer>

      <Modal
        title={
          <Space size={8}>
            <span>{getCoreDescriptor(logsModal.coreType).fullName} {tx('运行日志', 'Logs')}</span>
            {activeNode && (
              <Button
                size="small"
                type="text"
                icon={<SyncOutlined spin={logsModal.loading} />}
                onClick={() => openLogs(activeNode.id, logsModal.coreType)}
              >
                {tx('刷新', 'Refresh')}
              </Button>
            )}
          </Space>
        }
        open={logsModal.open}
        onCancel={() => setLogsModal((prev) => ({ ...prev, open: false }))}
        footer={null}
        width={720}
      >
        {logsModal.loading ? (
          <div style={{ padding: 36, textAlign: 'center' }}>
            <Spin />
          </div>
        ) : (
          <div className="code-box mono" style={{ maxHeight: 420, overflowY: 'auto', whiteSpace: 'pre-wrap' }}>
            {logsModal.lines.length > 0 ? logsModal.lines.join('\n') : tx('暂无日志输出', 'No log output')}
          </div>
        )}
      </Modal>
    </Space>
  );
}
