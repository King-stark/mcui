import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Empty, Form, Input, Modal, Pagination, Skeleton, Tooltip, message } from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { apiRequest } from '../api';
import { useI18n } from '../i18n';
import type { Profile, Remote } from './model';

const path = '/api/subscriptions/remotes';
const queryKey = ['subscription-remotes'];
const pageSize = 12;
type Action = { kind: 'save'; remote?: Remote } | { kind: 'refresh' | 'delete'; remote: Remote };

export function RemoteModal({ action, refs, onClose, onCreate }: {
  action: Action; refs: string[]; onClose: () => void; onCreate?: (id: number) => void;
}) {
  const { tx } = useI18n();
  const cache = useQueryClient();
  const { kind, remote } = action;
  const [name, setName] = useState(remote?.name ?? '');
  const [url, setUrl] = useState('');
  const blocked = kind === 'delete' && refs.length > 0;
  const save = useMutation({
    gcTime: 0,
    mutationFn: () => {
      const endpoint = remote ? `${path}/${remote.id}` : path;
      if (kind === 'delete') return apiRequest<undefined>(endpoint, { method: 'DELETE' });
      if (kind === 'refresh') return apiRequest<Remote>(`${endpoint}/refresh`, { method: 'POST' });
      return apiRequest<Remote>(endpoint, {
        method: remote ? 'PUT' : 'POST', body: JSON.stringify({ name: name.trim(), url: url.trim() }),
      });
    },
    onSuccess: async saved => {
      await cache.invalidateQueries({ queryKey });
      message.success(kind === 'delete' ? tx('已删除', 'Deleted') : kind === 'refresh' ? tx('已刷新', 'Refreshed') : tx('已保存', 'Saved'));
      if (kind === 'save' && !remote && saved?.id) onCreate?.(saved.id);
      onClose();
    },
  });
  const title = kind === 'delete' ? tx('删除远程订阅？', 'Delete remote subscription?')
    : kind === 'refresh' ? tx('刷新远程订阅？', 'Refresh remote subscription?')
    : remote ? tx('编辑远程订阅', 'Edit remote subscription') : tx('新建远程订阅', 'New remote subscription');
  const ok = kind === 'delete' ? tx('删除', 'Delete') : kind === 'refresh' ? tx('刷新', 'Refresh') : tx('保存并拉取', 'Save and fetch');
  const disabled = blocked || (kind === 'save' && (!name.trim() || (!remote && !url.trim())));
  return (
    <Modal open className="sub-modal" title={title} okText={ok} cancelText={tx('取消', 'Cancel')}
      okButtonProps={{ danger: kind === 'delete', disabled }} confirmLoading={save.isPending}
      onCancel={() => { if (!save.isPending) onClose(); }} onOk={() => save.mutate()}>
      {kind === 'save' ? <Form layout="vertical" component="div" disabled={save.isPending}>
        <Form.Item label={tx('名称', 'Name')} htmlFor="sc-remote-name" required>
          <Input id="sc-remote-name" maxLength={64} value={name} onChange={e => setName(e.target.value)} />
        </Form.Item>
        <Form.Item label={tx('订阅地址', 'Subscription URL')} htmlFor="sc-remote-url" required={!remote}
          extra={tx('仅限公网 HTTPS，不允许重定向。上限为 2 MiB、2000 个节点，仅导入支持的节点。',
            'Public HTTPS only. No redirects. Limits: 2 MiB and 2,000 nodes. Only supported nodes are imported.')}>
          <Input.Password id="sc-remote-url" autoComplete="new-password" visibilityToggle={false} value={url}
            placeholder={remote ? tx('地址不回显，留空保留原地址', 'Saved URL hidden. Leave blank to keep it.') : 'https://…'}
            onChange={e => setUrl(e.target.value)} />
        </Form.Item>
      </Form> : <p><strong>{remote.name}</strong></p>}
      {kind === 'delete' ? <p>{tx('将永久删除此远程订阅及其快照。', 'This permanently deletes the remote subscription and its snapshot.')}</p>
        : remote && <p>{tx('拉取成功后将替换快照并影响引用此订阅的方案；失败时保留旧快照。',
          'A successful fetch replaces the snapshot for all linked profiles. A failed fetch keeps the previous snapshot.')}</p>}
      {!!refs.length && <Alert showIcon type="warning" title={blocked ? tx('请先移除以下方案中的引用', 'Unlink these profiles first')
        : tx('受影响的订阅方案', 'Affected profiles')} description={refs.join(' · ')} />}
      {save.isError && <Alert type="error" showIcon title={/https?:\/\//i.test(save.error.message)
        ? tx('操作失败，请检查订阅地址后重试。', 'Request failed. Check the subscription URL and try again.') : save.error.message} />}
    </Modal>
  );
}

export default function Remotes() {
  const { tx } = useI18n();
  const [action, setAction] = useState<Action>();
  const [page, setPage] = useState(1);
  const remotes = useQuery({ queryKey, queryFn: ({ signal }) => apiRequest<Remote[]>(path, { signal }) });
  const profiles = useQuery({ queryKey: ['subscription-profiles'],
    queryFn: ({ signal }) => apiRequest<Profile[]>('/api/subscriptions/profiles', { signal }) });
  const failed = [remotes, profiles].filter(q => q.isError);
  const pending = remotes.isPending || profiles.isPending;
  const references = (id: number) => (profiles.data ?? []).filter(p => p.remoteIds?.includes(id)).map(p => p.name);
  const [search, setSearch] = useState('');
  const keyword = search.trim().toLowerCase();
  const items = (remotes.data ?? []).filter(r => !keyword || `${r.name} #${r.id} ${references(r.id).join(' ')}`.toLowerCase().includes(keyword));
  const current = Math.min(page, Math.ceil(items.length / pageSize) || 1);
  return (
    <div className="sc-catalog">
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          {tx('仅导入支持的节点：URI / Base64 → 原始链接，Clash proxies → Clash。',
            'Only supported nodes are imported: URI / Base64 → raw links, Clash proxies → Clash.')}
        </div>
        <div className="mcui-filter-bar">
          <Input allowClear value={search} placeholder={tx('搜索名称、ID 或引用方案', 'Search by name, ID or profile')}
            onChange={e => { setSearch(e.target.value); setPage(1); }} />
          <Button type="primary" icon={<PlusOutlined />} disabled={pending || !!failed.length} onClick={() => setAction({ kind: 'save' })}>
            {tx('新建远程订阅', 'New remote subscription')}
          </Button>
        </div>
      </div>
      {failed.length ? <Alert type="error" showIcon title={tx('无法加载订阅数据', 'Could not load subscriptions')}
        description={failed[0].error?.message} action={<Button onClick={() => failed.forEach(q => q.refetch())}>{tx('重试', 'Retry')}</Button>} />
        : pending ? <Skeleton active /> : !items.length ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE}
          description={keyword ? tx('没有匹配项', 'No matches') : tx('暂无远程订阅', 'No remote subscriptions yet')} /> : <div>
          {items.slice((current - 1) * pageSize, current * pageSize).map(remote => {
            const refs = references(remote.id);
            const hint = refs.length ? tx('请先在以下方案中移除此订阅：', 'Unlink this subscription first: ') + refs.join(' · ') : undefined;
            return <div key={remote.id} className="sc-entry">
              <div>
                <strong>{remote.name}</strong>
                <div className="sub-meta">{tx(`${remote.count} 个节点`, `Nodes: ${remote.count}`)} · {tx('更新于 ', 'Updated ')}
                  {new Date(remote.updatedAt).toLocaleString()}</div>
              </div>
              <div>
                <div className="sub-meta">{tx('引用方案', 'Linked profiles')} · {refs.length}</div>
                <Tooltip title={hint}>{refs.slice(0, 3).join(' · ') || '—'}{refs.length > 3 && ` … +${refs.length - 3}`}</Tooltip>
              </div>
              <div className="sc-row-actions">
                <Button size="small" icon={<ReloadOutlined />} onClick={() => setAction({ kind: 'refresh', remote })}>{tx('刷新', 'Refresh')}</Button>
                <Button size="small" icon={<EditOutlined />} onClick={() => setAction({ kind: 'save', remote })}>{tx('编辑', 'Edit')}</Button>
                <Tooltip title={hint}><Button size="small" danger disabled={!!refs.length} icon={<DeleteOutlined />}
                  onClick={() => setAction({ kind: 'delete', remote })}>{tx('删除', 'Delete')}</Button></Tooltip>
              </div>
            </div>;
          })}
          <Pagination align="end" hideOnSinglePage showSizeChanger={false} pageSize={pageSize} current={current}
            total={items.length} onChange={setPage} />
        </div>}
      {action && <RemoteModal action={action} refs={action.remote ? references(action.remote.id) : []} onClose={() => setAction(undefined)} />}
    </div>
  );
}
