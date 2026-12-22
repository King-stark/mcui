import { useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { Alert, Button, Card, Empty, Input, Modal, Pagination, Skeleton, Tabs, Tag, Tooltip, message } from 'antd';
import { DeleteOutlined, EditOutlined, EyeOutlined, PlusOutlined, QrcodeOutlined, SearchOutlined } from '@ant-design/icons';
import { apiRequest, type ClientItem, type InboundItem } from './api';
import { useI18n } from './i18n';
import SubscriptionTemplates from './SubscriptionTemplates';
import { GroupEditor, ProfileEditor } from './subscriptions/Editors';
import { PreviewModal, ShareModal } from './subscriptions/Output';
import { profileDraft, useSubscriptionMutation, type Group, type Profile, type Resource, type Template } from './subscriptions/model';
import './subscriptions/styles.css';

function useList<T>(key: string, path: string, enabled = true) {
  return useQuery({ queryKey: [key], queryFn: ({ signal }) => apiRequest<T[]>(path, { signal }), enabled });
}

function CatalogTab({ resource }: { resource: Resource }) {
  const { tx } = useI18n();
  const isProfile = resource === 'profiles';
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [editing, setEditing] = useState<Group | Profile | 'new'>();
  const [deleting, setDeleting] = useState<Group | Profile>();
  const [share, setShare] = useState<Profile>();
  const [preview, setPreview] = useState<Profile>();
  const groupList = useList<Group>('subscription-groups', '/api/subscriptions/groups');
  const profileList = useList<Profile>('subscription-profiles', '/api/subscriptions/profiles');
  const inboundList = useList<InboundItem>('inbounds', '/api/inbounds');
  const clientList = useList<ClientItem>('clients', '/api/clients', isProfile);
  const templateList = useList<Template>('subscription-templates', '/api/subscriptions/templates', isProfile);
  const queries = [groupList, profileList, inboundList, ...(isProfile ? [clientList, templateList] : [])];
  const failed = queries.filter(q => q.isError);
  const pending = queries.some(q => q.isPending);
  const remove = useSubscriptionMutation(resource, () => {
    message.success(tx('已删除', 'Deleted'));
    setDeleting(undefined);
  });
  const groups = groupList.data ?? [];
  const profiles = profileList.data ?? [];
  const catalog = { groups, clients: clientList.data ?? [], inbounds: inboundList.data ?? [], templates: templateList.data ?? [] };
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
    ? (item.groupIds ?? []).map(id => groupNames.get(id) || `#${id}`)
    : (item.inboundIds ?? []).map(id => inboundNames.get(id) || `#${id}`);
  const keyword = search.trim().toLowerCase();
  const items = (isProfile ? profiles : groups).filter(item => {
    if (!keyword) return true;
    const detail = 'clientId' in item ? [clientNames.get(item.clientId), templateNames.get(item.templateId)] : [item.region];
    return [item.name, `#${item.id}`, ...detail, ...members(item)].join(' ').toLowerCase().includes(keyword);
  });
  const pageSize = 12;
  const current = Math.min(page, Math.ceil(items.length / pageSize) || 1);
  const placeholder = isProfile ? tx('搜索订阅、客户端或分组', 'Search profiles, clients or groups')
    : tx('搜索分组、地区或入站', 'Search groups, region or inbound');
  const create = isProfile ? tx('新建订阅', 'New profile') : tx('新建分组', 'New group');
  const missingClient = isProfile && !catalog.clients.length;
  const missingGroup = isProfile && !groups.length;
  const missingInbound = !isProfile && !catalog.inbounds.length;
  const prerequisite = missingClient ? { path: '/clients', label: tx('先添加客户端', 'Add a client first') }
    : missingGroup ? { path: '/subscriptions?tab=groups', label: tx('先创建分组', 'Create a group first') }
    : missingInbound ? { path: '/inbounds', label: tx('先添加入站', 'Add an inbound first') } : undefined;
  const close = () => setEditing(undefined);
  return (
    <div className="sc-catalog">
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          {isProfile ? tx('为客户端生成独立订阅地址，不改变原有订阅或入站授权。',
            'Give a client a separate subscription URL without changing its original subscription or access.')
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
        {isProfile && (!groups.length || !catalog.clients.length) && <Alert showIcon type="info"
          title={tx('新建订阅前，请先添加客户端并创建至少一个分组。', 'Add a client and create at least one group before making a profile.')} />}
        {!items.length ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={keyword ? tx('没有匹配项', 'No matches')
          : isProfile ? tx('暂无订阅', 'No profiles yet') : tx('暂无分组', 'No groups yet')} /> : <div>
          {items.slice((current - 1) * pageSize, current * pageSize).map(item => {
            const profile = 'clientId' in item ? item : undefined;
            const refs = profile ? [] : references.get(item.id) ?? [];
            const ordered = members(item);
            const label = profile ? tx(`分组 · ${ordered.length}`, `Groups · ${ordered.length}`)
              : tx(`入站 · ${ordered.length}`, `Inbounds · ${ordered.length}`);
            const deleteHint = refs.length ? tx('请先在以下订阅中移除此分组：', 'Remove the group from these profiles first: ') + refs.map(p => p.name).join(' · ') : undefined;
            return (
              <div key={item.id} className="sc-entry">
                <div>
                  <div className="mcui-inline-row">
                    <strong>{item.name}</strong>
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
                <div className="sc-row-actions">
                  {profile && <>
                    <Button size="small" icon={<QrcodeOutlined />} disabled={!profile.shareId} onClick={() => setShare(profile)}>{tx('分享', 'Share')}</Button>
                    <Button size="small" icon={<EyeOutlined />} onClick={() => setPreview(profile)}>{tx('预览', 'Preview')}</Button>
                  </>}
                  <Button size="small" icon={<EditOutlined />} onClick={() => setEditing(item)}>{tx('编辑', 'Edit')}</Button>
                  <Tooltip title={deleteHint}><Button size="small" danger disabled={!!refs.length} icon={<DeleteOutlined />}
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
        <ProfileEditor profile={editing !== 'new' && 'clientId' in editing ? editing : undefined} catalog={catalog} onClose={close} />
      ) : (
        <GroupEditor group={editing !== 'new' && 'inboundIds' in editing ? editing : undefined} inbounds={catalog.inbounds}
          refs={editing === 'new' ? [] : references.get(editing.id) ?? []} onClose={close} />
      ))}
      {share && <ShareModal profile={share} onClose={() => setShare(undefined)} />}
      {preview && <PreviewModal draft={profileDraft(preview)} initialFormat={catalog.templates.find(t => t.id === preview.templateId)?.format}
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
  const active = tab === 'groups' || tab === 'templates' ? tab : 'profiles';
  return (
    <Card size="small" className="mcui-card">
      <Tabs destroyOnHidden activeKey={active} onChange={key => {
        const next = new URLSearchParams(params);
        next.set('tab', key);
        setParams(next);
      }} items={[
        { key: 'profiles', label: tx('订阅方案', 'Profiles'), children: <CatalogTab resource="profiles" /> },
        { key: 'groups', label: tx('分组', 'Groups'), children: <CatalogTab resource="groups" /> },
        { key: 'templates', label: tx('模板', 'Templates'), children: <SubscriptionTemplates /> },
      ]} />
    </Card>
  );
}
