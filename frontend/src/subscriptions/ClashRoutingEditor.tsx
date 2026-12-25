import { Alert, Button, Checkbox, Collapse, Form, Input, InputNumber, Select, Switch } from 'antd';
import { ArrowDownOutlined, ArrowUpOutlined, CloseOutlined, PlusOutlined } from '@ant-design/icons';
import { useI18n, type TxFn } from '../i18n';
import { routingDraft, type ClashRouting, type ProfileOptions } from './model';

const services = ['OpenAi', 'YouTube', 'Netflix', 'Telegram', 'Microsoft', 'Apple'];
export function presetLabels(tx: TxFn) {
  return {
    '': tx('不使用预设', 'No preset'),
    bypass: tx('绕过局域网和中国大陆', 'Bypass LAN and mainland China'),
    'acl-lite': tx('ACL4SSR 精简版', 'ACL4SSR Lite'),
    'acl-standard': tx('ACL4SSR 标准版', 'ACL4SSR Standard'),
  };
}

function policies(r: ClashRouting) {
  return ['Proxy', 'Auto', 'DIRECT', 'REJECT',
    ...(r.preset === 'acl-standard' ? services.filter(s => !r.disabled.includes(s)) : []),
    ...r.groups.map(g => g.name).filter(Boolean)];
}

export function routingError(options: ProfileOptions, tx: TxFn) {
  const r = routingDraft(options.clashRouting);
  const targets = policies(r);
  for (const [i, g] of r.groups.entries()) {
    if (!/^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,63}$/u.test(g.name) || g.name !== g.name.trim() ||
      targets.indexOf(g.name) !== targets.lastIndexOf(g.name) || (g.region && !/^[A-Z]{2}$/.test(g.region))) {
      return tx(`策略组 ${i + 1}：检查名称、重名或两位地区代码`, `Group ${i + 1}: check name, duplicates or region code`);
    }
  }
  for (const [i, p] of r.providers.entries()) {
    if (!/^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$/.test(p.name) || p.name.startsWith('ACL-') || r.providers.findIndex(v => v.name === p.name) !== i)
      return tx(`规则集 ${i + 1}：请输入唯一英文标识，不能以 ACL- 开头`, `Rule set ${i + 1}: enter a unique ID without the ACL- prefix`);
    if (!/^https:\/\/[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}(\/[a-zA-Z0-9._~/-]*)?$/.test(p.url))
      return tx(`规则集 ${i + 1}：请输入 HTTPS 域名和简单路径，不含参数`, `Rule set ${i + 1}: use an HTTPS domain and simple path without parameters`);
    if (!targets.includes(p.target)) return tx(`规则集 ${i + 1}：请重新选择目标策略`, `Rule set ${i + 1}: select an available policy`);
  }
}

export default function ClashRoutingEditor({ options, onChange }: {
  options: ProfileOptions; onChange: (patch: Partial<ProfileOptions>) => void;
}) {
  const { tx } = useI18n();
  const r = routingDraft(options.clashRouting);
  const patch = (change: Partial<ClashRouting>) => onChange({ clashRouting: { ...r, ...change } });
  const targets = policies(r);
  function move(i: number, step: number) {
    const providers = [...r.providers];
    providers.splice(i + step, 0, ...providers.splice(i, 1));
    patch({ providers });
  }
  const descriptions = {
    '': tx('保留原有兜底规则，可单独添加规则集或覆写。', 'Keep the original catch-all. Custom rule sets and overrides still work.'),
    bypass: tx('局域网、GEOSITE cn 和 GEOIP CN 直连，其他走主策略组。需要客户端地理数据。', 'Direct LAN, GEOSITE cn and GEOIP CN. Requires client geodata.'),
    'acl-lite': tx('局域网直连 → ProxyLite 代理 → ChinaDomain 和国内 IP 直连 → 主策略组。', 'LAN → ProxyLite via main group → direct ChinaDomain and CN IPs → main group.'),
    'acl-standard': tx('局域网直连 → 广告过滤 → 服务策略组 → ProxyGFWlist 代理 → 国内直连 → 主策略组。', 'LAN → ad filtering → service groups → ProxyGFWlist → direct China → main group.'),
  };
  return <div className="sub-rows">
    <Form.Item label={tx('分流预设 · 仅 Clash / Mihomo', 'Routing preset · Clash / Mihomo only')} htmlFor="sc-preset" extra={descriptions[r.preset]}>
      <Select id="sc-preset" value={r.preset} onChange={preset => patch({ preset })}
        options={Object.entries(presetLabels(tx)).map(([value, label]) => ({ value, label }))} />
    </Form.Item>
    {r.preset === 'acl-standard' && <div className="mcui-inline-row">
      {['BanAD', ...services].map(s => <Checkbox key={s} checked={!r.disabled.includes(s)}
        onChange={e => patch({ disabled: e.target.checked ? r.disabled.filter(v => v !== s) : [...r.disabled, s] })}>
        {s === 'BanAD' ? tx('拦截广告', 'Block ads') : s === 'OpenAi' ? 'OpenAI' : s}
      </Checkbox>)}
    </div>}
    <div className="mcui-form-grid-2">
      <Form.Item label={tx('自动创建地区测速组', 'Auto-create regional test groups')} htmlFor="sc-regional"
        extra={tx('优先用分组地区，其次识别节点名中的港、台、日、新、美、韩。', 'Group region first, then HK, TW, JP, SG, US and KR by name.')}>
        <Switch id="sc-regional" checked={r.regionGroups} onChange={regionGroups => patch({ regionGroups })} />
      </Form.Item>
      {(r.preset.startsWith('acl-') || !!r.providers.length) && <Form.Item label={tx('规则集更新周期（秒）', 'Rule update interval (s)')} htmlFor="sc-interval"
        extra={tx('客户端自行下载，默认每天更新。仅使用可信的公开地址。', 'Downloaded by the client, daily by default. Use trusted public URLs only.')}>
        <InputNumber id="sc-interval" min={3600} max={604800} precision={0} step={3600} value={r.interval} onChange={v => patch({ interval: v || 86400 })} />
      </Form.Item>}
    </div>
    <h4>{tx('自定义策略组', 'Custom policy groups')} · {r.groups.length}/16</h4>
    {r.groups.length > 0 && <span className="sub-meta">{tx('按地区和最终节点名筛选，留空不限。没有匹配节点时仅包含 REJECT。', 'Filter by region and final name. Blank matches all. Empty groups contain REJECT only.')}</span>}
    {r.groups.map((g, i) => {
      const update = (fields: Partial<typeof g>) => patch({ groups: r.groups.map((v, j) => i === j ? { ...v, ...fields } : v) });
      return <div className="sc-routing-row" key={i}>
        <div className="sc-picker-head"><strong>#{i + 1} {g.name}</strong>
          <Button type="text" danger icon={<CloseOutlined />} aria-label={tx('移除策略组', 'Remove group')} onClick={() => patch({ groups: r.groups.filter((_, j) => i !== j) })} />
        </div>
        <div className="mcui-form-grid-2">
          <Form.Item label={tx('策略组名', 'Group name')}><Input value={g.name} maxLength={64} placeholder="Japan" onChange={e => {
            const name = e.target.value;
            patch({ groups: r.groups.map((v, j) => i === j ? { ...v, name } : v),
              providers: r.providers.map(p => g.name && g.name === p.target && targets.indexOf(g.name) === targets.lastIndexOf(g.name) ? { ...p, target: name } : p) });
          }} /></Form.Item>
          <Form.Item label={tx('选择方式', 'Selection')}><Select value={g.type} onChange={type => update({ type })}
            options={[{ value: 'select', label: tx('手动选择', 'Manual') }, { value: 'url-test', label: tx('自动测速', 'URL test') }]} /></Form.Item>
          <Form.Item label={tx('地区（可选）', 'Region (optional)')}><Input value={g.region} placeholder="JP" maxLength={2} onChange={e => update({ region: e.target.value.toUpperCase() })} /></Form.Item>
          <Form.Item label={tx('名称匹配（Go 正则）', 'Name filter (Go regex)')}><Input value={g.filter} placeholder="(?i)Tokyo|东京" onChange={e => update({ filter: e.target.value })} /></Form.Item>
        </div>
      </div>;
    })}
    <Button type="dashed" icon={<PlusOutlined />} disabled={r.groups.length >= 16} onClick={() => patch({ groups: [...r.groups, { name: '', type: 'select', region: '', filter: '' }] })}>{tx('添加策略组', 'Add group')}</Button>
    <h4>{tx('远程规则集 · 按顺序优先于预设', 'Remote rule sets · ordered before preset')} · {r.providers.length}/16</h4>
    {r.providers.map((p, i) => {
      const update = (fields: Partial<typeof p>) => patch({ providers: r.providers.map((v, j) => i === j ? { ...v, ...fields } : v) });
      return <div key={i} className="sc-routing-row">
        <div className="sc-picker-head"><strong>#{i + 1} {p.name}</strong><div>
          <Button type="text" icon={<ArrowUpOutlined />} aria-label={tx('上移', 'Move up')} disabled={!i} onClick={() => move(i, -1)} />
          <Button type="text" icon={<ArrowDownOutlined />} aria-label={tx('下移', 'Move down')} disabled={i === r.providers.length - 1} onClick={() => move(i, 1)} />
          <Button type="text" danger icon={<CloseOutlined />} aria-label={tx('移除规则集', 'Remove rule set')} onClick={() => patch({ providers: r.providers.filter((_, j) => i !== j) })} />
        </div></div>
        <Form.Item label={tx('规则集 HTTPS 地址（将下发给客户端）', 'HTTPS URL (visible to clients)')}><Input value={p.url} maxLength={512} placeholder="https://example.org/rules.yaml" onChange={e => update({ url: e.target.value.trim() })} /></Form.Item>
        <div className="mcui-form-grid-2">
          <Form.Item label={tx('规则集标识', 'Rule set ID')}><Input value={p.name} maxLength={64} placeholder="MyRules" onChange={e => update({ name: e.target.value })} /></Form.Item>
          <Form.Item label={tx('目标策略', 'Policy')}><Select value={p.target} status={targets.includes(p.target) ? undefined : 'error'} onChange={target => update({ target })} options={[...new Set(targets)].map(value => ({ value }))} /></Form.Item>
          <Form.Item label={tx('匹配类型', 'Behavior')}><Select value={p.behavior} onChange={behavior => update({ behavior, format: behavior === 'classical' && p.format === 'mrs' ? 'yaml' : p.format })} options={['classical', 'domain', 'ipcidr'].map(value => ({ value }))} /></Form.Item>
          <Form.Item label={tx('文件格式', 'Format')}><Select value={p.format} onChange={format => update({ format })} options={['yaml', 'text', 'mrs'].map(value => ({ value, disabled: value === 'mrs' && p.behavior === 'classical' }))} /></Form.Item>
        </div>
        <Form.Item label={tx('更新周期（秒，留空继承）', 'Interval (s, blank to inherit)')}><InputNumber min={3600} max={604800} precision={0} step={3600} placeholder={String(r.interval)} value={p.interval || null} onChange={v => update({ interval: v || 0 })} /></Form.Item>
      </div>;
    })}
    <Button type="dashed" icon={<PlusOutlined />} disabled={r.providers.length >= 16} onClick={() => patch({ providers: [...r.providers, { name: '', url: '', behavior: 'classical', format: 'yaml', target: 'Proxy', interval: 0 }] })}>{tx('添加远程规则集', 'Add remote rule set')}</Button>
    {/(?:^|[\n{,])\s*rules\s*:/.test(options.clashOverride) && <Alert type="warning" showIcon title={tx('YAML 中的 rules 会替换所有分流规则和兜底。只想追加请改用 prepend-rules。', 'YAML rules replaces all routing rules and the catch-all. Use prepend-rules to add instead.')} />}
    <Collapse defaultActiveKey={options.clashOverride ? ['yaml'] : []} items={[{ key: 'yaml', label: tx('高级覆写 · YAML', 'Advanced override · YAML'), children:
      <Form.Item label={tx('Clash / Mihomo 自定义覆写（YAML）', 'Clash / Mihomo override (YAML)')} htmlFor="sc-override"
        extra={tx('最多 16 KiB。支持 sniffer（TLS/HTTP/QUIC）与 dns.fake-ip-filter（最多 256 个域名）。prepend-rules 最先匹配；rules 完全替换。可引用上方规则集与策略组，Proxy 表示模板主组。', 'Max 16 KiB. Supports sniffer (TLS/HTTP/QUIC) and dns.fake-ip-filter (up to 256 domains). prepend-rules runs first; rules replaces all. Reference the above sets and groups; Proxy means the main group.')}>
        <Input.TextArea id="sc-override" className="mono" autoSize={{ minRows: 4, maxRows: 14 }} spellCheck={false}
          placeholder={'prepend-rules:\n  - DOMAIN-SUFFIX,example.org,DIRECT'} value={options.clashOverride} onChange={e => onChange({ clashOverride: e.target.value })} />
      </Form.Item> }]} />
  </div>;
}
