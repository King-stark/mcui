import { useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { Alert, Button, Card, Empty, Input, Modal, Pagination, Select, Skeleton, Tabs, Tag, Tooltip, message } from 'antd';
import { DeleteOutlined, EditOutlined, EyeOutlined, PlusOutlined, QrcodeOutlined, SearchOutlined } from '@ant-design/icons';
import { apiRequest, type ClientItem, type InboundItem } from './api';
import { useI18n } from './i18n';
import Remotes from './subscriptions/Remotes';
import SubscriptionTemplates from './SubscriptionTemplates';
import { GroupEditor, ProfileEditor } from './subscriptions/Editors';
import { PreviewModal, ShareModal } from './subscriptions/Output';
import { presetLabels } from './subscriptions/ClashRoutingEditor';
import { hasClashOptions, profileDraft, useSubscriptionMutation, type Group, type Profile, type Remote, type Resource, type Template } from './subscriptions/model';
import './subscriptions/styles.css';

function useList<T>(key: string, path: string, enabled = true) {
  return useQuery({ queryKey: [key], queryFn: ({ signal }) => apiRequest<T[]>(path, { signal }), enabled });
}

function CatalogTab({ resource }: { resource: Resource }) {
  const { tx } = useI18n();
  const isProfile = resource === 'profiles';
  const [params, setParams] = useSearchParams();
  const clientId = isProfile ? Number(params.get('clientId')) || 0 : 0;
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState('all');
  const [openRouting, setOpenRouting] = useState(false);
  const [editing, setEditing] = useState<Group | Profile | 'new'>();
  const [deleting, setDeleting] = useState<Group | Profile>();
  const [share, setShare] = useState<Profile>();
  const [preview, setPreview] = useState<Profile>();
  const groupList = useList<Group>('subscription-groups', '/api/subscriptions/groups');
  const profileList = useList<Profile>('subscription-profiles', '/api/subscriptions/profiles');
  const inboundList = useList<InboundItem>('inbounds', '/api/inbounds');
  const clientList = useList<ClientItem>('clients', '/api/clients', isProfile);
  const templateList = useList<Template>('subscription-templates', '/api/subscriptions/templates', isProfile);
  const remoteList = useList<Remote>('subscription-remotes', '/api/subscriptions/remotes', isProfile);
  const queries = [groupList, profileList, inboundList, ...(isProfile ? [clientList, templateList, remoteList] : [])];
  const failed = queries.filter(q => q.isError);
  const pending = queries.some(q => q.isPending);
  const remove = useSubscriptionMutation(resource, () => {
    message.success(tx('已删除', 'Deleted'));
    setDeleting(undefined);
  });
  const groups = groupList.data ?? [];
  const profiles = profileList.data ?? [];
  const catalog = { groups, profiles, remotes: remoteList.data ?? [], clients: clientList.data ?? [], inbounds: inboundList.data ?? [], templates: templateList.data ?? [] };
  const remoteNames = new Map(catalog.remotes.map(r => [r.id, r.name]));
  const groupNames = new Map(groups.map(g => [g.id, g.name]));
  const clientNames = new Map(catalog.clients.map(c => [c.id, c.email]));
  const inboundNames = new Map(catalog.inbounds.map(ib => [ib.id, ib.remark || ib.tag || `#${ib.id}`]));
  const templateNames = new Map(catalog.templates.map(t => [t.id, t.name]));
  const references = new Map<number, Profile[]>();
  for (const profile of profiles) {
    for (const id of profile.groupIds ?? []) {
      if (!references.has(id)) references.set(id, []);
      references.get(id)!.push(profile);
    }
  }
  const members = (item: Group | Profile) => 'clientId' in item
    ? [
      ...(item.groupIds ?? []).map(id => groupNames.get(id) || `#${id}`),
      ...(item.inboundIds ?? []).map(id => inboundNames.get(id) || `#${id}`),
      ...(item.followClient ? [tx('全部授权入站', 'All authorized inbounds')] : []),
      ...(item.remoteIds ?? []).map(id => tx('远程：', 'Remote: ') + (remoteNames.get(id) || `#${id}`)),
    ]
    : (item.inboundIds ?? []).map(id => inboundNames.get(id) || `#${id}`);
  const presets = presetLabels(tx);
  const keyword = search.trim().toLowerCase();
  const items = (isProfile ? profiles : groups).filter(item => {
    if ('clientId' in item) {
      if (clientId && item.clientId !== clientId) return false;
      if (status === 'enabled' && !item.enabled || status === 'disabled' && item.enabled || status === 'default' && !item.isDefault ||
        status === 'clash' && !hasClashOptions(item.options)) return false;
    }
    if (!keyword) return true;
    const detail = 'clientId' in item ? [clientNames.get(item.clientId), templateNames.get(item.templateId), presets[item.options.clashRouting?.preset ?? '']] : [item.region];
    return [item.name, `#${item.id}`, ...detail, ...members(item)].join(' ').toLowerCase().includes(keyword);
  });
  const pageSize = 12;
  const current = Math.min(page, Math.ceil(items.length / pageSize) || 1);
  const placeholder = isProfile ? tx('搜索订阅、客户端或来源', 'Search profiles, clients or sources')
    : tx('搜索分组、地区或入站', 'Search groups, region or inbound');
  const create = isProfile ? tx('新建订阅', 'New profile') : tx('新建分组', 'New group');
  const missingClient = isProfile && !catalog.clients.length;
  const missingInbound = !isProfile && !catalog.inbounds.length;
  const prerequisite = missingClient ? { path: '/clients', label: tx('先添加客户端', 'Add a client first') }
    : missingInbound ? { path: '/inbounds', label: tx('先添加入站', 'Add an inbound first') } : undefined;
  const close = () => { setEditing(undefined); setOpenRouting(false); };
  const changeClient = (id?: number) => {
    const next = new URLSearchParams(params);
    if (id) next.set('clientId', String(id));
    else next.delete('clientId');
    setParams(next);
    setPage(1);
  };
  return (
    <div className="sc-catalog">
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          {isProfile ? tx('可独立分享方案，或将方案设为客户端原订阅地址的默认输出。',
            'Share a profile separately or use it for the original client subscription URL.')
            : tx('将不同节点的入站按顺序分组，可在多个订阅中复用。', 'Order inbounds across nodes and reuse the group in multiple profiles.')}
        </div>
        <div className="mcui-filter-bar">
          <Input allowClear prefix={<SearchOutlined />} aria-label={placeholder} placeholder={placeholder} value={search}
            onChange={e => { setSearch(e.target.value); setPage(1); }} />
          {prerequisite && !pending && !failed.length ? (
            <Link to={prerequisite.path}>{prerequisite.label} →</Link>
          ) : <Button type="primary" icon={<PlusOutlined />} disabled={pending || !!failed.length} onClick={() => setEditing('new')}>{create}</Button>}
        </div>
      </div>
      {failed.length ? (
        <Alert type="error" showIcon title={tx('无法加载订阅数据', 'Could not load subscriptions')} description={failed[0].error?.message}
          action={<Button onClick={() => failed.forEach(q => q.refetch())}>{tx('重试', 'Retry')}</Button>} />
      ) : pending ? <Skeleton active /> : <>
        {isProfile && <div className="sub-actions">
          <Select allowClear showSearch={{ optionFilterProp: 'label' }} placeholder={tx('全部客户端', 'All clients')}
            aria-label={tx('按客户端筛选', 'Filter by client')} value={clientId || undefined} onChange={changeClient}
            options={catalog.clients.map(c => ({ value: c.id, label: `${c.email} · #${c.id}` }))} />
          <Select value={status} aria-label={tx('筛选订阅方案', 'Filter profiles')} onChange={value => { setStatus(value); setPage(1); }}
            options={[
              { value: 'all', label: tx('全部方案', 'All profiles') }, { value: 'enabled', label: tx('已启用', 'Enabled') },
              { value: 'disabled', label: tx('已停用', 'Disabled') }, { value: 'default', label: tx('客户端默认', 'Client default') },
              { value: 'clash', label: tx('已配置分流或覆写', 'Clash routing or overrides') },
            ]} />
          <span className="sub-meta">{tx(`${items.length} / ${profiles.length} 个方案`, `${items.length} / ${profiles.length} profiles`)}</span>
          {(keyword || status !== 'all' || !!clientId) && <Button type="link" onClick={() => { changeClient(); setStatus('all'); setSearch(''); }}>
            {tx('重置筛选', 'Reset filters')}
          </Button>}
        </div>}
        {!items.length ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={keyword || (isProfile && status !== 'all') ? tx('没有匹配项', 'No matches')
          : isProfile ? tx('暂无订阅', 'No profiles yet') : tx('暂无分组', 'No groups yet')} /> : <div>
          {items.slice((current - 1) * pageSize, current * pageSize).map(item => {
            const profile = 'clientId' in item ? item : undefined;
            const refs = profile ? [] : references.get(item.id) ?? [];
            const ordered = members(item);
            const label = profile ? tx(`来源 · ${ordered.length}`, `Sources · ${ordered.length}`)
              : tx(`入站 · ${ordered.length}`, `Inbounds · ${ordered.length}`);
            const deleteHint = profile?.isDefault ? tx('请先取消默认或指定其他默认方案', 'Unset or replace the default first')
              : refs.length ? tx('请先在以下订阅中移除此分组：', 'Remove the group from these profiles first: ') + refs.map(p => p.name).join(' · ') : undefined;
            return (
              <div key={item.id} className={profile ? 'sc-entry sc-profile' : 'sc-entry'}>
                <div>
                  <div className="mcui-inline-row">
                    <strong>{item.name}</strong>
                    {profile?.isDefault && <Tag color="blue">{tx('客户端默认', 'Client default')}</Tag>}
                    {profile && <Tag color={profile.enabled ? 'success' : 'default'}>{profile.enabled ? tx('启用', 'Enabled') : tx('停用', 'Disabled')}</Tag>}
                    {'region' in item && item.region && <Tag color="blue">{item.region}</Tag>}
                  </div>
                  <div className="sub-meta">
                    {profile ? [clientNames.get(profile.clientId) || `#${profile.clientId}`,
                      profile.templateId ? templateNames.get(profile.templateId) || `#${profile.templateId}` : tx('内置默认值', 'Built-in defaults')].join(' · ')
                      : <Tooltip title={deleteHint}>{tx(`${refs.length} 个订阅引用`, `Used by ${refs.length} profiles`)}</Tooltip>}
                  </div>
                </div>
                <div>
                  <div className="sub-meta">{label}</div>
                  <div>{ordered.slice(0, 3).join(' → ') || '—'}{ordered.length > 3 && ` … +${ordered.length - 3}`}</div>
                </div>
                {profile && <div className="sc-routing-link">
                  <Button type="link" size="small" onClick={() => { setOpenRouting(true); setEditing(profile); }}>
                    {profile.options.clashRouting?.preset ? presets[profile.options.clashRouting.preset]
                      : hasClashOptions(profile.options) ? tx('自定义 Clash', 'Custom Clash') : tx('配置分流', 'Set routing')}
                  </Button>
                </div>}
                <div className="sc-row-actions">
                  {profile && <>
                    <Button size="small" icon={<QrcodeOutlined />} disabled={!profile.shareId} onClick={() => setShare(profile)}>{tx('分享', 'Share')}</Button>
                    <Button size="small" icon={<EyeOutlined />} onClick={() => setPreview(profile)}>{tx('预览', 'Preview')}</Button>
                  </>}
                  <Button size="small" icon={<EditOutlined />} onClick={() => setEditing(item)}>{tx('编辑', 'Edit')}</Button>
                  <Tooltip title={deleteHint}><Button size="small" danger disabled={!!deleteHint} icon={<DeleteOutlined />}
                    onClick={() => { remove.reset(); setDeleting(item); }}>{tx('删除', 'Delete')}</Button></Tooltip>
                </div>
              </div>
            );
          })}
          <Pagination align="end" hideOnSinglePage showSizeChanger={false} pageSize={pageSize} current={current}
            total={items.length} onChange={setPage} />
        </div>}
      </>}
      {editing && (isProfile ? (
        <ProfileEditor openRouting={openRouting} onShare={setShare} initialClientId={clientId} profile={editing !== 'new' && 'clientId' in editing ? editing : undefined} catalog={catalog} onClose={close} />
      ) : (
        <GroupEditor group={editing !== 'new' && 'region' in editing ? editing : undefined} inbounds={catalog.inbounds}
          refs={editing === 'new' ? [] : references.get(editing.id) ?? []} onClose={close} />
      ))}
      {share && <ShareModal profile={share} onClose={() => setShare(undefined)} />}
      {preview && <PreviewModal draft={profileDraft(preview)} initialFormat={hasClashOptions(preview.options) ? 'clash' : catalog.templates.find(t => t.id === preview.templateId)?.format}
        onClose={() => setPreview(undefined)} />}
      {deleting && <Modal open className="sub-modal" title={isProfile ? tx('删除订阅？', 'Delete profile?') : tx('删除分组？', 'Delete group?')}
        okText={tx('删除', 'Delete')} cancelText={tx('取消', 'Cancel')} okButtonProps={{ danger: true }} confirmLoading={remove.isPending}
        onCancel={() => { if (!remove.isPending) setDeleting(undefined); }} onOk={() => remove.mutate({ id: deleting.id })}>
        <p><strong>{deleting.name}</strong></p>
        <p>{isProfile ? tx('此订阅地址将立即失效，原客户端订阅不受影响。', 'This URL will stop working. The original client subscription is unaffected.')
          : tx('分组将被永久删除，不会删除入站。', 'This permanently removes the group, not its inbounds.')}</p>
        {remove.error && <Alert type="error" showIcon title={remove.error.message} />}
      </Modal>}
    </div>
  );
}

export default function SubscriptionsPage() {
  const { tx } = useI18n();
  const [params, setParams] = useSearchParams();
  const tab = params.get('tab');
  const active = tab === 'groups' || tab === 'remotes' || tab === 'templates' ? tab : 'profiles';
  return (
    <Card size="small" className="mcui-card">
      <Tabs destroyOnHidden activeKey={active} onChange={key => {
        const next = new URLSearchParams(params);
        next.set('tab', key);
        setParams(next);
      }} items={[
        { key: 'profiles', label: tx('订阅方案', 'Profiles'), children: <CatalogTab resource="profiles" /> },
        { key: 'groups', label: tx('分组', 'Groups'), children: <CatalogTab resource="groups" /> },
        { key: 'remotes', label: tx('远程订阅', 'Remote subscriptions'), children: <Remotes /> },
        { key: 'templates', label: tx('模板', 'Templates'), children: <SubscriptionTemplates /> },
      ]} />
    </Card>
  );
}
