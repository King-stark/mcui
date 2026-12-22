import { useState, type ReactNode } from 'react';
import { Alert, Button, Drawer, Form, Input, Select, Switch, message } from 'antd';
import { EyeOutlined } from '@ant-design/icons';
import { formatInboundPort, formatProtocolLabel } from '../cores';
import { useI18n } from '../i18n';
import { profileDraft, useSubscriptionMutation, type Catalog, type Group, type Profile, type ProfileOptions } from './model';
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
}

function Editor({ title, children, error, pending, onSave, onClose, onPreview }: EditorProps) {
  const { tx } = useI18n();
  return (
    <Drawer open title={title} size={820} mask={{ closable: false }} onClose={pending ? undefined : onClose}
      footer={<div className="sub-rows">
        {error && <Alert type="error" showIcon title={error} />}
        <div className="sc-editor-actions">
          <Button disabled={pending} onClick={onClose}>{tx('取消', 'Cancel')}</Button>
          {onPreview && <Button disabled={pending} icon={<EyeOutlined />} onClick={onPreview}>{tx('预览草稿', 'Preview draft')}</Button>}
          <Button type="primary" loading={pending} onClick={onSave}>{tx('保存', 'Save')}</Button>
        </div>
      </div>}>
      <Form layout="vertical" component="div" className="sc-editor">{children}</Form>
    </Drawer>
  );
}

export function GroupEditor({ group, inbounds, refs, onClose }: {
  group?: Group; inbounds: Catalog['inbounds']; refs: Profile[]; onClose: () => void;
}) {
  const { tx } = useI18n();
  const [name, setName] = useState(group?.name ?? '');
  const [region, setRegion] = useState(group?.region ?? '');
  const [ids, setIds] = useState(() => [...new Set(group?.inboundIds)]);
  const [submitted, setSubmitted] = useState(false);
  const save = useSubscriptionMutation('groups', () => {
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

function OptionsEditor({ options, onChange, catalog }: {
  options: ProfileOptions; onChange: (patch: Partial<ProfileOptions>) => void; catalog: Catalog;
}) {
  const { tx } = useI18n();
  const protocols = [...new Set([...catalog.inbounds.map(ib => ib.protocol), ...options.protocols])].sort();
  const regions = [...new Set(catalog.groups.map(g => g.region).filter(Boolean))].sort();
  const text = (key: 'include' | 'exclude' | 'renamePattern' | 'renameReplacement' | 'prefix' | 'suffix', label: string, placeholder?: string) => (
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
    <div className="mcui-form-grid-2">
      {text('renamePattern', tx('重命名规则（Go 正则）', 'Rename pattern (Go regex)'), '^Tokyo-(.*)$')}
      {text('renameReplacement', tx('替换为', 'Replacement'), 'JP-$1')}
      {text('prefix', tx('前缀', 'Prefix'))}
      {text('suffix', tx('后缀', 'Suffix'))}
      <Form.Item label={tx('排序方式', 'Sort by')} htmlFor="sc-sort">
        <Select id="sc-sort" value={options.sort} onChange={sort => onChange({ sort })} options={[
          { value: 'group', label: tx('分组及入站顺序', 'Group and inbound order') },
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

export function ProfileEditor({ profile, catalog, onClose }: {
  profile?: Profile; catalog: Catalog; onClose: () => void;
}) {
  const { tx } = useI18n();
  const [draft, setDraft] = useState(() => profileDraft(profile));
  const [submitted, setSubmitted] = useState(false);
  const [preview, setPreview] = useState(false);
  const { clients, groups, templates } = catalog;
  const client = clients.find(c => c.id === draft.clientId);
  const template = templates.find(t => t.id === draft.templateId);
  const authorized = new Set(client?.inboundIds);
  const selected = new Set(draft.groupIds);
  const selectedGroups = groups.filter(g => selected.has(g.id));
  const candidates = new Set(selectedGroups.flatMap(g => g.inboundIds ?? []));
  const count = [...candidates].filter(id => authorized.has(id)).length;
  const save = useSubscriptionMutation('profiles', () => {
    message.success(tx('订阅已保存', 'Profile saved'));
    onClose();
  });
  const error = !draft.name.trim() ? tx('请输入订阅名称', 'Enter a profile name')
    : !client ? tx('请选择有效客户端', 'Select an existing client')
    : !draft.groupIds.length ? tx('请至少选择一个分组', 'Select at least one group')
    : selectedGroups.length !== selected.size ? tx('请移除已失效的分组', 'Remove missing groups')
    : draft.templateId && !template ? tx('请选择有效模板或内置默认值', 'Choose a valid template or built-in defaults')
    : draft.options.regions.some(r => !regionCode.test(r)) ? tx('地区须为两个大写英文字母', 'Use two-letter uppercase region codes')
    : draft.options.renameReplacement && !draft.options.renamePattern ? tx('请输入重命名规则', 'Enter a rename pattern') : undefined;
  const payload = { ...draft, name: draft.name.trim() };
  function submit(previewOnly: boolean) {
    setSubmitted(true);
    if (error) return;
    if (previewOnly) setPreview(true);
    else save.mutate({ id: profile?.id, draft: payload });
  }
  return (
    <Editor title={profile ? tx('编辑订阅', 'Edit profile') : tx('新建订阅', 'New profile')}
      pending={save.isPending} onClose={onClose} error={(submitted && error) || save.error?.message}
      onSave={() => submit(false)} onPreview={() => submit(true)}>
      <div className="mcui-form-grid-2-switch">
        <Form.Item label={tx('订阅名称', 'Profile name')} htmlFor="sc-profile-name" required>
          <Input id="sc-profile-name" value={draft.name} maxLength={64} onChange={e => setDraft({ ...draft, name: e.target.value })} />
        </Form.Item>
        <Form.Item label={tx('客户端', 'Client')} htmlFor="sc-client" required>
          <Select id="sc-client" showSearch={{ optionFilterProp: 'label' }} disabled={!!profile}
            placeholder={tx('选择客户端，保存后不可更改', 'Choose a client (cannot be changed later)')}
            value={draft.clientId || undefined} onChange={clientId => setDraft({ ...draft, clientId })}
            options={clients.map(c => ({ value: c.id, label: `${c.email} · #${c.id}${c.enable ? '' : tx('（停用）', ' (disabled)')}` }))} />
        </Form.Item>
        <Form.Item label={tx('启用', 'Enabled')} htmlFor="sc-enabled">
          <Switch id="sc-enabled" checked={draft.enabled} onChange={enabled => setDraft({ ...draft, enabled })} />
        </Form.Item>
      </div>
      <div className="mcui-accent-banner">
        {tx('分组不会授予权限。仅输出客户端已授权的入站，重复入站以首次出现的分组顺序和地区为准。',
          'Groups never grant access. Only inbounds already assigned to the client are eligible. The first occurrence sets the order and region.')}
        {client && !!selected.size && <div><strong>{tx(`筛选前：${count} / ${candidates.size} 个入站已授权`,
          `Before filters: ${count} of ${candidates.size} inbounds authorized`)}</strong></div>}
      </div>
      <h4>{tx('分组顺序（至少一个）', 'Group order (at least one)')}</h4>
      {!groups.length && <p>{tx('请先在分组页新建分组。', 'Create a group on the Groups tab first.')}</p>}
      <OrderedPicker choices={groups.map(g => ({
        id: g.id, name: g.name, detail: [g.region, tx(`${g.inboundIds?.length ?? 0} 个入站`, `${g.inboundIds?.length ?? 0} inbounds`)].filter(Boolean).join(' · '),
      }))} value={draft.groupIds} onChange={groupIds => setDraft({ ...draft, groupIds })}
        placeholder={tx('搜索分组、地区或 ID', 'Search groups, region or ID')} />
      <OptionsEditor catalog={catalog} options={draft.options}
        onChange={patch => setDraft({ ...draft, options: { ...draft.options, ...patch } })} />
      <Form.Item label={tx('输出模板（可选）', 'Output template (optional)')} htmlFor="sc-template"
        extra={tx('模板仅应用于对应格式，其他格式仍使用内置默认值。', 'Only the matching format uses the template. Other formats keep their defaults.')}>
        <Select id="sc-template" value={draft.templateId} onChange={templateId => setDraft({ ...draft, templateId })}
          options={[
            { value: 0, label: tx('内置默认值', 'Built-in defaults') },
            ...templates.map(t => ({ value: t.id, label: `${t.name} · ${t.format === 'clash' ? 'Clash' : 'sing-box'}` })),
            ...(draft.templateId && !template ? [{ value: draft.templateId, disabled: true, label: tx(`模板已失效 #${draft.templateId}`, `Missing template #${draft.templateId}`) }] : []),
          ]} />
      </Form.Item>
      {preview && <PreviewModal draft={payload} initialFormat={template?.format} onClose={() => setPreview(false)} />}
    </Editor>
  );
}
