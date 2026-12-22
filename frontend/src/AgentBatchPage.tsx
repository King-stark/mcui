import { useState } from 'react';
import { Alert, Badge, Button, Card, Checkbox, Empty, Input, Modal, Progress, Skeleton, Space, Tag, Typography } from 'antd';
import { ArrowLeftOutlined, SearchOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { apiRequest, type NodeItem } from './api';
import { canUpdateAgent, updateUnavailableReason } from './agentUpdate';
import { useI18n } from './i18n';
import { useWsConnected } from './wsContext';

type Selection = { nodeIds: number[]; targetVersion: string };
type Batch = { id: string; targetVersion: string; accepted: number[]; skipped: Record<number, string> };

type Attempt = { id: number; batchId: string; skipped?: string };

export default function AgentBatchPage() {
  const { tx } = useI18n();
  const navigate = useNavigate();
  const wsConnected = useWsConnected();
  const { data, error } = useQuery({
    queryKey: ['nodes'],
    queryFn: () => apiRequest<NodeItem[]>('/api/nodes'),
    refetchInterval: wsConnected ? 30_000 : 4_000,
  });
  return (
    <div className="mcui-batch">
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('批量更新 Agent', 'Batch update Agents')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx('筛选目标节点并统一下发远程自更新，实时跟踪各节点状态与失败重试', 'Select eligible nodes, dispatch remote self-updates, and track per-node progress and retries')}
          </Typography.Text>
        </div>
        <Button icon={<ArrowLeftOutlined />} onClick={() => navigate('/nodes')}>
          {tx('返回节点', 'Back to nodes')}
        </Button>
      </div>
      {error && <Alert type="error" showIcon title={error.message} />}
      {data ? (
        <BatchForm nodes={data} />
      ) : (
        !error && (
          <Card className="mcui-card" size="small">
            <Skeleton active paragraph={{ rows: 5 }} />
          </Card>
        )
      )}
    </div>
  );
}

function BatchForm({ nodes }: { nodes: NodeItem[] }) {
  const { tx } = useI18n();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [search, setSearch] = useState('');
  const [onlyAvailable, setOnlyAvailable] = useState(false);
  // Select once, never silently add nodes on WebSocket or polling refreshes.
  const [checked, setChecked] = useState(() => new Set(nodes.filter(canUpdateAgent).map(n => n.id)));
  const [confirm, setConfirm] = useState<Selection>();
  const [batch, setBatch] = useState<{ targetVersion: string; attempts: Map<number, Attempt> }>();
  const submit = useMutation({
    mutationFn: (selection: Selection) => apiRequest<Batch>('/api/nodes/agent/batch-update', {
      method: 'POST', body: JSON.stringify(selection),
    }),
    onSuccess: (result) => {
      // A retry replaces only its own rows, not the other in-flight updates.
      setBatch(previous => {
        const attempts = new Map(previous?.attempts);
        for (const id of result.accepted) attempts.set(id, { id, batchId: result.id });
        for (const [key, skipped] of Object.entries(result.skipped)) {
          const id = Number(key);
          attempts.set(id, { id, batchId: result.id, skipped });
        }
        return { targetVersion: result.targetVersion, attempts };
      });
    },
    onSettled: () => {
      setConfirm(undefined);
      qc.invalidateQueries({ queryKey: ['nodes'] });
    },
  });

  const eligible = nodes.filter(canUpdateAgent);
  const target = batch?.targetVersion ?? eligible[0]?.latestAgentVersion ?? '';
  const selectable = eligible.filter(n => n.latestAgentVersion === target);
  const selected = selectable.filter(n => checked.has(n.id));
  const query = search.trim().toLowerCase();
  const shown = nodes.filter(n => n.name.toLowerCase().includes(query) && (!onlyAvailable || canUpdateAgent(n)));
  const visible = selectable.filter(n => n.name.toLowerCase().includes(query));
  const visibleCount = visible.filter(n => checked.has(n.id)).length;
  const toggle = (items: NodeItem[], value: boolean) => setChecked(prev => {
    const next = new Set(prev);
    for (const item of items) value ? next.add(item.id) : next.delete(item.id);
    return next;
  });

  const byId = new Map(nodes.map(n => [n.id, n]));
  function progress({ id, batchId, skipped }: Attempt) {
    const node = byId.get(id);
    if (skipped) return { state: 'skipped', detail: skipped };
    if (node?.agentVersion === target) return { state: 'success' };
    if (!node) return { state: 'skipped', detail: tx('节点不存在', 'Node not found') };
    if (node.agentUpdateId !== batchId) return { state: 'pending' };
    if (node.agentUpdateState === 'failed') return { state: 'failed', detail: node.agentUpdateError };
    return { state: node.agentUpdateQueued ? 'queued' : 'updating' };
  }
  const results = batch ? Array.from(batch.attempts.values(), item => ({ id: item.id, ...progress(item) })) : [];
  const failed = results.filter(r => r.state === 'failed');
  const retry = failed.filter(r => {
    const node = byId.get(r.id);
    return node && canUpdateAgent(node) && node.latestAgentVersion === target;
  });
  const success = results.filter(r => r.state === 'success').length;
  const skipped = results.filter(r => r.state === 'skipped').length;
  const done = success + skipped + failed.length;
  const labels: Record<string, [string, string]> = {
    skipped: ['default', tx('已跳过', 'Skipped')], success: ['success', tx('更新成功', 'Updated')],
    failed: ['error', tx('更新失败', 'Failed')], queued: ['default', tx('等待下发', 'Queued')],
    updating: ['processing', tx('正在更新', 'Updating')], pending: ['default', tx('等待状态上报', 'Awaiting status')],
  };
  const request = (nodeIds: number[]) => setConfirm({ nodeIds, targetVersion: target });

  return (
    <>
      {submit.error && <Alert showIcon type="error" title={submit.error.message} />}
      <Card size="small" className="mcui-card">
        <Space orientation="vertical" style={{ width: '100%' }}>
          <Typography.Text strong>{tx('目标版本', 'Target version')}: {target || '—'}</Typography.Text>
          {batch ? (
            <>
              <Progress percent={Math.floor(100 * done / results.length)} status={failed.length ? 'exception' : undefined} />
              <span>{tx(`已处理 ${done}/${results.length} · 成功 ${success} · 失败 ${failed.length} · 跳过 ${skipped}`,
                `${done}/${results.length} processed · ${success} updated · ${failed.length} failed · ${skipped} skipped`)}</span>
              <Typography.Text type="secondary">{tx('离开页面不会取消任务。收到目标版本上报后才算成功。',
                'Leaving does not cancel tasks. Success requires a report of the target version.')}</Typography.Text>
            </>
          ) : (
            <>
              <span>{tx(`共 ${nodes.length} 个节点，${selectable.length} 个可更新`, `${selectable.length} of ${nodes.length} nodes eligible`)}</span>
              <Input allowClear prefix={<SearchOutlined />} value={search} onChange={e => setSearch(e.target.value)}
                placeholder={tx('搜索节点名称', 'Search by name')} />
              <div className="mcui-filter-bar">
                <Checkbox disabled={!visible.length} checked={visibleCount > 0 && visibleCount === visible.length}
                  indeterminate={visibleCount > 0 && visibleCount < visible.length} onChange={e => toggle(visible, e.target.checked)}>
                  {query ? tx('全选搜索结果', 'Select matches') : tx('全选', 'Select all')}
                </Checkbox>
                <Checkbox checked={onlyAvailable} onChange={e => setOnlyAvailable(e.target.checked)}>
                  {tx('仅显示可更新节点', 'Eligible only')}
                </Checkbox>
              </div>
            </>
          )}
        </Space>
      </Card>
      <Card size="small" className="mcui-card" styles={{ body: { paddingBlock: 0 } }}>
        {batch ? results.map(({ id, state, detail }) => (
          <div className="mcui-batch-row" key={id}>
            <div>{byId.get(id)?.name ?? `#${id}`}{detail && <div><Typography.Text type="secondary">{detail}</Typography.Text></div>}</div>
            <Tag color={labels[state][0]}>{labels[state][1]}</Tag>
          </div>
        )) : shown.length ? shown.map(n => {
          const reason = updateUnavailableReason(n) || (n.latestAgentVersion !== target ? tx('版本刷新中', 'Refreshing release') : '');
          return (
            <div className="mcui-batch-row" key={n.id}>
              <Checkbox disabled={!!reason} checked={!reason && checked.has(n.id)} onChange={e => toggle([n], e.target.checked)}>
                {n.name}
                <div><Typography.Text type="secondary">{n.agentVersion || '—'}{reason ? ` · ${reason}` : ` → ${target}`}</Typography.Text></div>
              </Checkbox>
              <Badge status={n.online ? 'success' : 'default'} text={n.online ? tx('在线', 'Online') : tx('离线', 'Offline')} />
            </div>
          );
        }) : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />}
      </Card>
      <Card size="small" className="mcui-batch-footer">
        <div className="mcui-filter-bar">
          <Button onClick={() => navigate('/nodes')}>{batch ? tx('返回节点', 'Back to nodes') : tx('取消', 'Cancel')}</Button>
          {batch ? failed.length > 0 && <Button disabled={!retry.length} onClick={() => request(retry.map(r => r.id))}>
            {tx('重试失败节点', 'Retry failed')} ({retry.length})
          </Button> : <Button type="primary" disabled={!selected.length} onClick={() => request(selected.map(n => n.id))}>
            {tx('确认更新', 'Update selected')} ({selected.length})
          </Button>}
        </div>
      </Card>
      <Modal open={!!confirm} title={tx('确认批量更新 Agent？', 'Confirm batch update?')}
        okText={tx('确认下发更新', 'Send updates')} cancelText={tx('取消', 'Cancel')} confirmLoading={submit.isPending}
        onCancel={() => !submit.isPending && setConfirm(undefined)}
        onOk={() => confirm && !submit.isPending && submit.mutate(confirm)}>
        {tx(`即将更新 ${confirm?.nodeIds.length} 个节点至 ${confirm?.targetVersion}，Agent 将短暂重启。`,
          `Update ${confirm?.nodeIds.length} nodes to ${confirm?.targetVersion}? Agents will briefly restart.`)}
      </Modal>
    </>
  );
}
