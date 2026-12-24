import { useRef, useState, type ReactNode } from 'react';
import { Alert, Button, Drawer, Form, Input, Modal, Select, Switch, Tabs, message } from 'antd';
import { ArrowDownOutlined, ArrowUpOutlined, CloseOutlined, EyeOutlined, PlusOutlined } from '@ant-design/icons';
import { formatInboundPort, formatProtocolLabel } from '../cores';
import { useI18n } from '../i18n';
import ClashRoutingEditor, { routingError } from './ClashRoutingEditor';
import { hasClashOptions, profileDraft, useSubscriptionMutation, type Catalog, type Group, type Profile, type ProfileOptions } from './model';
import { RemoteModal } from './Remotes';
import OrderedPicker from './OrderedPicker';
import { PreviewModal } from './Output';

const regionCode = /^[A-Z]{2}$/;

interface EditorProps {
  title: string;
  children: ReactNode;
  error?: string;
  pending: boolean;
  onSave: () => void;
  onClose: () => void;
  onPreview?: () => void;
  onShare?: () => void;
  dirty?: boolean;
}

function Editor({ title, children, error, pending, onSave, onClose, onPreview, onShare, dirty }: EditorProps) {
  const { tx } = useI18n();
  const [confirm, setConfirm] = useState(false);
  const close = () => dirty ? setConfirm(true) : onClose();
  return (
    <Drawer open title={title} size={820} mask={{ closable: false }} onClose={pending ? undefined : close}
      footer={<div className="sub-rows">
        {error && <Alert type="error" showIcon title={error} />}
        <div className="sc-editor-actions">
          <Button disabled={pending} onClick={close}>{tx('取消', 'Cancel')}</Button>
          {onPreview && <Button disabled={pending} icon={<EyeOutlined />} onClick={onPreview}>{tx('预览草稿', 'Preview draft')}</Button>}
          {onShare && <Button disabled={pending} onClick={onShare}>{tx('保存并分享', 'Save and share')}</Button>}
          <Button type="primary" loading={pending} onClick={onSave}>{tx('保存', 'Save')}</Button>
        </div>
      </div>}>
      {confirm && <Modal open title={tx('放弃未保存的更改？', 'Discard unsaved changes?')}
        okText={tx('放弃', 'Discard')} cancelText={tx('继续编辑', 'Keep editing')} okButtonProps={{ danger: true }}
        onOk={onClose} onCancel={() => setConfirm(false)} />}
      <Form layout="vertical" component="div" className="sc-editor">{children}</Form>
    </Drawer>
  );
}

export function GroupEditor({ group, inbounds, refs, onClose, onCreate }: {
  group?: Group; inbounds: Catalog['inbounds']; refs: Profile[]; onCreate?: (id: number) => void; onClose: () => void;
}) {
  const { tx } = useI18n();
  const [name, setName] = useState(group?.name ?? '');
  const [region, setRegion] = useState(group?.region ?? '');
  const [ids, setIds] = useState(() => [...new Set(group?.inboundIds)]);
  const [submitted, setSubmitted] = useState(false);
  const save = useSubscriptionMutation('groups', saved => {
    if (!group && saved) onCreate?.(saved.id);
    message.success(tx('分组已保存', 'Group saved'));
    onClose();
  });
  const inboundIds = new Set(inbounds.map(ib => ib.id));
  const error = !name.trim() ? tx('请输入分组名称', 'Enter a group name')
    : region && !regionCode.test(region) ? tx('地区须为两个大写英文字母', 'Use a two-letter uppercase region code')
    : !ids.length ? tx('请至少选择一个入站', 'Select at least one inbound')
    : ids.some(id => !inboundIds.has(id)) ? tx('请移除已失效的入站', 'Remove missing inbounds') : undefined;
  const choices = inbounds.map(ib => {
    const node = { id: ib.nodeId, name: ib.nodeName || `#${ib.nodeId}` };
    const detail = [node.name, ib.coreType, `${formatProtocolLabel(ib.protocol)} :${formatInboundPort(ib)}`,
      !ib.enable && tx('已停用', 'Disabled')].filter(Boolean).join(' · ');
    return { id: ib.id, name: ib.remark || ib.tag || `#${ib.id}`, node, detail };
  });
  return (
    <Editor title={group ? tx('编辑分组', 'Edit group') : tx('新建分组', 'New group')}
      dirty={name !== (group?.name ?? '') || region !== (group?.region ?? '') || ids.join() !== (group?.inboundIds ?? []).join()}
      onClose={onClose} pending={save.isPending} error={(submitted && error) || save.error?.message}
      onSave={() => {
        setSubmitted(true);
        if (!error) save.mutate({ id: group?.id, draft: { name: name.trim(), inboundIds: ids, region } });
      }}>
      <div className="mcui-form-grid-2-1">
        <Form.Item label={tx('分组名称', 'Group name')} htmlFor="sc-group-name" required>
          <Input id="sc-group-name" value={name} maxLength={64} onChange={e => setName(e.target.value)} />
        </Form.Item>
        <Form.Item label={tx('地区（可选）', 'Region (optional)')} htmlFor="sc-region">
          <Input id="sc-region" placeholder={tx('两位国家代码，如 JP', 'Country code, e.g. JP')} value={region}
            status={region && !regionCode.test(region) ? 'error' : undefined}
            onChange={e => setRegion(e.target.value.trim().toUpperCase())} />
        </Form.Item>
      </div>
      {!!refs.length && <Alert showIcon type="warning" title={tx('修改会影响以下订阅', 'Changes affect these profiles')}
        description={refs.map(p => p.name).join(' · ')} />}
      <h4>{tx('入站及顺序', 'Inbounds and order')}</h4>
      <OrderedPicker choices={choices} value={ids} onChange={setIds}
        placeholder={tx('搜索入站、节点、协议、端口或 ID', 'Search inbound, node, protocol, port or ID')} />
    </Editor>
  );
}

function RenameRules({ rules, onChange }: {
  rules: ProfileOptions['renameRules']; onChange: (rules: ProfileOptions['renameRules']) => void;
}) {
  const { tx } = useI18n();
  function move(index: number, offset: number) {
    const next = [...rules];
    next.splice(index + offset, 0, ...next.splice(index, 1));
    onChange(next);
  }
  return <Form.Item label={tx('重命名规则（Go 正则，按顺序应用）', 'Rename rules (Go regex, applied in order)')}>
    <div className="sub-rows">
      {rules.map((rule, i) => <div className="sc-rule" key={i}>
        <Input placeholder={tx('匹配，如 ^Tokyo-(.*)$', 'Pattern, e.g. ^Tokyo-(.*)$')} value={rule.pattern}
          aria-label={tx(`规则 ${i + 1}`, `Pattern ${i + 1}`)} onChange={e => onChange(rules.map((r, j) => j === i ? { ...r, pattern: e.target.value } : r))} />
        <Input placeholder={tx('替换为，如 JP-$1', 'Replacement, e.g. JP-$1')} value={rule.replacement}
          aria-label={tx(`替换 ${i + 1}`, `Replacement ${i + 1}`)} onChange={e => onChange(rules.map((r, j) => j === i ? { ...r, replacement: e.target.value } : r))} />
        <div>
          <Button type="text" size="small" aria-label={tx('上移', 'Move up')} disabled={!i} icon={<ArrowUpOutlined />} onClick={() => move(i, -1)} />
          <Button type="text" size="small" aria-label={tx('下移', 'Move down')} disabled={i === rules.length - 1} icon={<ArrowDownOutlined />} onClick={() => move(i, 1)} />
          <Button type="text" size="small" danger aria-label={tx('移除', 'Remove')} icon={<CloseOutlined />} onClick={() => onChange(rules.filter((_, j) => i !== j))} />
        </div>
      </div>)}
      <Button type="dashed" icon={<PlusOutlined />} disabled={rules.length >= 32} onClick={() => onChange([...rules, { pattern: '', replacement: '' }])}>
        {tx('添加规则', 'Add rule')} · {rules.length}/32
      </Button>
    </div>
  </Form.Item>;
}

function OptionsEditor({ options, onChange, catalog }: {
  options: ProfileOptions; onChange: (patch: Partial<ProfileOptions>) => void; catalog: Catalog;
}) {
  const { tx } = useI18n();
  const remoteProtocols = catalog.remotes.length ? ['vless', 'vmess', 'trojan', 'hysteria', 'hysteria2', 'tuic', 'shadowsocks', 'anytls', 'socks', 'http', 'mieru'] : [];
  const protocols = [...new Set([...catalog.inbounds.map(ib => ib.protocol), ...remoteProtocols, ...options.protocols])].sort();
  const regions = [...new Set(catalog.groups.map(g => g.region).filter(Boolean))].sort();
  const text = (key: 'include' | 'exclude' | 'prefix' | 'suffix', label: string, placeholder?: string) => (
    <Form.Item htmlFor={`sc-${key}`} label={label}>
      <Input id={`sc-${key}`} value={options[key]} allowClear placeholder={placeholder} onChange={e => onChange({ [key]: e.target.value })} />
    </Form.Item>
  );
  return <>
    <h4>{tx('筛选条件', 'Filters')}</h4>
    <p className="sub-meta">{tx('包含和排除按节点名或入站备注匹配，不区分大小写，不使用正则。留空不限。',
      'Include and exclude match literal text in the node name or inbound remark, ignoring case. Leave blank for no filter.')}</p>
    <div className="mcui-form-grid-2">
      {text('include', tx('包含', 'Include'))}
      {text('exclude', tx('排除', 'Exclude'))}
      <Form.Item label={tx('协议', 'Protocols')} htmlFor="sc-protocols">
        <Select id="sc-protocols" mode="multiple" allowClear placeholder={tx('全部协议', 'All protocols')}
          value={options.protocols} onChange={protocols => onChange({ protocols })}
          options={protocols.map(value => ({ value, label: formatProtocolLabel(value) }))} />
      </Form.Item>
      <Form.Item label={tx('地区', 'Regions')} htmlFor="sc-regions">
        <Select id="sc-regions" mode="tags" allowClear tokenSeparators={[',', ' ']} placeholder={tx('全部地区', 'All regions')}
          value={options.regions} options={regions.map(value => ({ value }))}
          onChange={values => onChange({ regions: [...new Set(values.map(v => v.trim().toUpperCase()).filter(Boolean))] })} />
      </Form.Item>
    </div>
    <h4>{tx('名称和排序', 'Names and order')}</h4>
    <RenameRules rules={options.renameRules} onChange={renameRules => onChange({ renameRules })} />
    <div className="mcui-form-grid-2">
      {text('prefix', tx('前缀', 'Prefix'))}
      {text('suffix', tx('后缀', 'Suffix'))}
      <Form.Item label={tx('排序方式', 'Sort by')} htmlFor="sc-sort">
        <Select id="sc-sort" value={options.sort} onChange={sort => onChange({ sort })} options={[
          { value: 'group', label: tx('来源顺序', 'Source order') },
          { value: 'name', label: tx('名称', 'Name') }, { value: 'region', label: tx('地区', 'Region') },
          { value: 'protocol', label: tx('协议', 'Protocol') },
        ]} />
      </Form.Item>
      <Form.Item label={tx('添加地区旗帜', 'Add region flag')} htmlFor="sc-flag">
        <Switch id="sc-flag" checked={options.addFlag} onChange={addFlag => onChange({ addFlag })} />
      </Form.Item>
    </div>
  </>;
}

export function ProfileEditor({ profile, catalog, initialClientId, onClose, onShare, openRouting }: {
  initialClientId: number; onShare: (profile: Profile) => void; openRouting: boolean; profile?: Profile; catalog: Catalog; onClose: () => void;
}) {
  const { tx } = useI18n();
  const [initial] = useState(() => profile ? profileDraft(profile) : { ...profileDraft(), clientId: initialClientId });
  const [draft, setDraft] = useState(initial);
  const [tab, setTab] = useState(openRouting ? 'routing' : 'sources');
  const [creating, setCreating] = useState<'group' | 'remote'>();
  const shareAfterSave = useRef(false);
  const [submitted, setSubmitted] = useState(false);
  const [preview, setPreview] = useState(false);
  const { clients, groups, templates, remotes, inbounds } = catalog;
  const currentDefault = catalog.profiles.find(p => p.clientId === draft.clientId && p.isDefault);
  const client = clients.find(c => c.id === draft.clientId);
  const template = templates.find(t => t.id === draft.templateId);
  const authorized = new Set(client?.inboundIds);
  const selected = new Set(draft.groupIds);
  const selectedGroups = groups.filter(g => selected.has(g.id));
  const candidates = new Set([...selectedGroups.flatMap(g => g.inboundIds ?? []), ...draft.inboundIds]);
  if (draft.followClient) authorized.forEach(id => candidates.add(id));
  const count = [...candidates].filter(id => authorized.has(id)).length;
  const save = useSubscriptionMutation('profiles', saved => {
    if (shareAfterSave.current && saved?.shareId) onShare(saved);
    message.success(tx('订阅已保存', 'Profile saved'));
    onClose();
  });
  const sourceError = !draft.name.trim() ? tx('请输入订阅名称', 'Enter a profile name')
    : !client ? tx('请选择有效客户端', 'Select an existing client')
    : !draft.followClient && !draft.groupIds.length && !draft.inboundIds.length && !draft.remoteIds.length
      ? tx('请至少选择一个来源，或跟随客户端授权', 'Select a source or follow client access')
    : draft.remoteIds.length > 8 ? tx('最多选择 8 个远程订阅', 'Select up to 8 remote subscriptions')
    : draft.remoteIds.some(id => !remotes.some(r => r.id === id)) ? tx('请移除失效的远程订阅', 'Remove missing remote subscriptions')
    : draft.inboundIds.some(id => !inbounds.some(ib => ib.id === id)) ? tx('请移除失效的入站', 'Remove missing inbounds')
    : selectedGroups.length !== selected.size ? tx('请移除已失效的分组', 'Remove missing groups')
    : undefined;
  const routeError = draft.templateId && !template ? tx('请选择有效模板或内置默认值', 'Choose a valid template or built-in defaults') : routingError(draft.options, tx);
  const filterError = draft.options.regions.some(r => !regionCode.test(r)) ? tx('地区须为两个大写英文字母', 'Use two-letter uppercase region codes')
    : draft.options.renameRules.some(rule => !rule.pattern) ? tx('请输入重命名规则', 'Enter a rename pattern') : undefined;
  const error = sourceError || routeError || filterError;
  const payload = { ...draft, name: draft.name.trim() };
  function submit(previewOnly: boolean, share = false) {
    setSubmitted(true);
    if (error) {
      setTab(sourceError ? 'sources' : routeError ? 'routing' : 'filters');
      return;
    }
    shareAfterSave.current = share;
    if (previewOnly) setPreview(true);
    else save.mutate({ id: profile?.id, draft: payload });
  }
  return (
    <Editor title={profile ? tx('编辑订阅', 'Edit profile') : tx('新建订阅', 'New profile')}
      pending={save.isPending} onClose={onClose} error={(submitted && error) || save.error?.message}
      dirty={JSON.stringify(initial) !== JSON.stringify(draft)} onShare={draft.enabled ? () => submit(false, true) : undefined}
      onSave={() => submit(false)} onPreview={() => submit(true)}>
      <div className="mcui-form-grid-2-switch">
        <Form.Item label={tx('订阅名称', 'Profile name')} htmlFor="sc-profile-name" required>
          <Input id="sc-profile-name" value={draft.name} maxLength={64} onChange={e => setDraft({ ...draft, name: e.target.value })} />
        </Form.Item>
        <Form.Item label={tx('客户端', 'Client')} htmlFor="sc-client" required>
          <Select id="sc-client" showSearch={{ optionFilterProp: 'label' }} disabled={!!profile}
            placeholder={tx('选择客户端，保存后不可更改', 'Choose a client (cannot be changed later)')}
            value={draft.clientId || undefined} onChange={clientId => setDraft({ ...draft, clientId, isDefault: false, inboundIds: [], remoteIds: client ? [] : draft.remoteIds })}
            options={clients.map(c => ({ value: c.id, label: `${c.email} · #${c.id}${c.enable ? '' : tx('（停用）', ' (disabled)')}` }))} />
        </Form.Item>
        <Form.Item label={tx('启用', 'Enabled')} htmlFor="sc-enabled">
          <Switch id="sc-enabled" checked={draft.enabled} onChange={enabled => setDraft({ ...draft, enabled })} />
        </Form.Item>
      </div>
      <div className="sc-draft-info">
        <span>{tx(`本地已授权 ${count}/${candidates.size} · 远程 ${draft.remoteIds.length}`, `Authorized ${count}/${candidates.size} · Remote ${draft.remoteIds.length}`)}</span>
        <span>{draft.isDefault ? tx('同步客户端原地址', 'Also on original URL') : tx('独立分享地址', 'Separate URL')}</span>
      </div>
      <Tabs className="sc-profile-tabs" activeKey={tab} onChange={setTab} items={[
        { key: 'sources', label: tx('来源与授权', 'Sources'), children: <>
          <Form.Item label={tx('设为客户端默认方案', 'Use for the original client subscription')} htmlFor="sc-default"
            extra={tx('启用后原地址使用本方案；停用默认方案时原地址不输出节点。取消默认将恢复全部授权入站。',
              'The original URL uses this profile. Disabling a default returns no nodes. Unsetting it restores all authorized inbounds.')}>
            <Switch id="sc-default" checked={draft.isDefault} onChange={isDefault => setDraft({ ...draft, isDefault })} />
          </Form.Item>
          {draft.isDefault && currentDefault && currentDefault.id !== profile?.id && <Alert showIcon type="warning"
            title={tx(`将替换当前默认方案：${currentDefault.name}`, `Replaces current default: ${currentDefault.name}`)} />}
          {client && !client.enable && <Alert type="warning" showIcon title={tx('客户端已停用，当前不会输出节点。', 'The client is disabled. No nodes will be returned.')} />}
          <h4>{tx('订阅来源', 'Subscription sources')}</h4>
          <div className="mcui-accent-banner">
            <div className="mcui-inline-row">
              <Switch id="sc-follow" checked={draft.followClient} onChange={followClient => setDraft({ ...draft, followClient })} />
              <label htmlFor="sc-follow">{tx('跟随客户端全部授权入站', 'Follow all authorized inbounds')}</label>
            </div>
            {tx('本地只输出已授权入站。先按分组、单节点顺序去重，跟随时再补齐其他授权入站，最后追加远程订阅。',
              'Only authorized local inbounds are included. Groups come first, then individual inbounds, remaining authorizations if enabled, and remote subscriptions.')}
            {client && !count && !draft.remoteIds.length && <div><strong>{tx('还没有可输出的来源。请检查客户端授权，或添加远程订阅。', 'No available sources. Check client access or add a remote feed.')}</strong></div>}
          </div>
          <Tabs defaultActiveKey={draft.groupIds.length ? 'groups' : draft.remoteIds.length && !draft.inboundIds.length ? 'remotes' : 'individual'} items={[
            { key: 'individual', label: tx('单节点', 'Individual') + ` · ${draft.inboundIds.length}`, children:
              <OrderedPicker choices={inbounds.filter(ib => authorized.has(ib.id) || draft.inboundIds.includes(ib.id)).map(ib => {
                const node = { id: ib.nodeId, name: ib.nodeName || `#${ib.nodeId}` };
                const detail = [node.name, formatProtocolLabel(ib.protocol), formatInboundPort(ib),
                  !authorized.has(ib.id) && tx('未授权', 'Not authorized'), !ib.enable && tx('停用', 'Disabled')].filter(Boolean).join(' · ');
                return { id: ib.id, name: ib.remark || ib.tag || `#${ib.id}`, node, detail };
              })} value={draft.inboundIds} onChange={inboundIds => setDraft({ ...draft, inboundIds })}
                placeholder={tx('按节点、协议或名称查找已授权入站', 'Search authorized inbounds by node, protocol or name')} /> },
            { key: 'groups', label: tx('分组', 'Groups') + ` · ${draft.groupIds.length}`, children: <>
              <Button type="link" icon={<PlusOutlined />} onClick={() => setCreating('group')} disabled={!inbounds.length}>
                {tx('新建并选中分组（独立保存）', 'Create and select group (saved separately)')}
              </Button>
              <OrderedPicker choices={groups.map(g => {
                const ids = g.inboundIds ?? [];
                const allowed = ids.filter(id => authorized.has(id)).length;
                const details = [g.region, client && tx(`${allowed} 已授权`, `${allowed} authorized`), tx(`${ids.length} 个入站`, `${ids.length} inbounds`)];
                return { id: g.id, name: g.name, detail: details.filter(Boolean).join(' · ') };
              })} value={draft.groupIds} onChange={groupIds => setDraft({ ...draft, groupIds })}
                placeholder={tx('搜索分组、地区或 ID', 'Search groups, region or ID')} /> </> },
            { key: 'remotes', label: tx('远程订阅', 'Remote') + ` · ${draft.remoteIds.length}`, children: <>
              <p className="sub-meta">{tx('最多 8 个。会向客户端分发上游凭据，不受本地入站授权限制；上游流量不计入面板。',
                'Up to 8. Shares upstream credentials independently of local bindings. Upstream usage is not metered here.')}</p>
              <Button type="link" icon={<PlusOutlined />} onClick={() => setCreating('remote')} disabled={draft.remoteIds.length >= 8}>
                {tx('新建并选中远程订阅（独立保存）', 'Create and select feed (saved separately)')}
              </Button>
              <OrderedPicker limit={8} choices={remotes.map(r => ({ id: r.id, name: r.name, detail: tx(`${r.count} 个节点`, `${r.count} nodes`) }))}
                value={draft.remoteIds} onChange={remoteIds => setDraft({ ...draft, remoteIds })}
                placeholder={tx('搜索已添加的远程订阅', 'Search saved remote subscriptions')} />
            </> },
          ]} />
        </> },
        { key: 'routing', label: tx('分流与模板', 'Routing & templates'), children: <>
          <Form.Item label={tx('输出模板（可选）', 'Output template (optional)')} htmlFor="sc-template"
            extra={tx('模板仅应用于对应格式，其他格式仍使用内置默认值。', 'Only the matching format uses the template. Other formats keep their defaults.')}>
            <Select id="sc-template" value={draft.templateId} onChange={templateId => setDraft({ ...draft, templateId })}
              options={[
                { value: 0, label: tx('内置默认值', 'Built-in defaults') },
                ...templates.map(t => ({ value: t.id, label: `${t.name} · ${t.format === 'clash' ? 'Clash' : 'sing-box'}` })),
                ...(draft.templateId && !template ? [{ value: draft.templateId, disabled: true, label: tx(`模板已失效 #${draft.templateId}`, `Missing template #${draft.templateId}`) }] : []),
              ]} />
          </Form.Item>
          <ClashRoutingEditor options={draft.options}
            onChange={patch => setDraft({ ...draft, options: { ...draft.options, ...patch } })} />
        </> },
        { key: 'filters', label: tx('筛选与改名', 'Filters & names'), children:
          <OptionsEditor catalog={catalog} options={draft.options}
            onChange={patch => setDraft({ ...draft, options: { ...draft.options, ...patch } })} /> },
      ]} />
      {creating === 'group' && <GroupEditor inbounds={inbounds} refs={[]} onClose={() => setCreating(undefined)}
        onCreate={id => setDraft(d => ({ ...d, groupIds: [...d.groupIds, id] }))} />}
      {creating === 'remote' && <RemoteModal action={{ kind: 'save' }} refs={[]} onClose={() => setCreating(undefined)}
        onCreate={id => setDraft(d => ({ ...d, remoteIds: [...d.remoteIds, id] }))} />}
      {preview && <PreviewModal draft={payload} initialFormat={hasClashOptions(draft.options) ? 'clash' : template?.format} onClose={() => setPreview(false)} />}
    </Editor>
  );
}
