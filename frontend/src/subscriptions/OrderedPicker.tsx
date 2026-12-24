import { useState } from 'react';
import { Button, Input, Select } from 'antd';
import { ArrowDownOutlined, ArrowUpOutlined, CloseOutlined, PlusOutlined, SearchOutlined } from '@ant-design/icons';
import { useI18n } from '../i18n';

interface Choice {
  id: number;
  name: string;
  detail: string;
  node?: { id: number; name: string };
}

interface Props {
  choices: Choice[];
  limit?: number;
  value: number[];
  onChange: (ids: number[]) => void;
  placeholder: string;
}

export default function OrderedPicker({ choices, value, onChange, placeholder, limit }: Props) {
  const { tx } = useI18n();
  const [search, setSearch] = useState('');
  const [nodeId, setNodeId] = useState<number>();
  const nodes = new Map<number, string>();
  const byId = new Map(choices.map(item => {
    if (item.node) nodes.set(item.node.id, item.node.name);
    return [item.id, item];
  }));
  const selected = new Set(value);
  const keyword = search.trim().toLowerCase();
  const available = choices.filter(item => !selected.has(item.id) && (!nodeId || item.node?.id === nodeId) &&
    `#${item.id} ${item.name} ${item.detail}`.toLowerCase().includes(keyword));
  function move(index: number, offset: number) {
    const next = [...value];
    next.splice(index + offset, 0, ...next.splice(index, 1));
    onChange(next);
  }
  const slots = limit === undefined ? available.length : Math.max(0, limit - value.length);
  const allNodes = tx('全部节点', 'All nodes');
  return (
    <div className="sub-rows">
      <div className="sub-actions">
        <Input allowClear prefix={<SearchOutlined />} aria-label={placeholder} placeholder={placeholder}
          value={search} onChange={e => setSearch(e.target.value)} />
        {nodes.size > 0 && <Select allowClear showSearch={{ optionFilterProp: 'label' }} value={nodeId}
          placeholder={allNodes} aria-label={allNodes} onChange={setNodeId}
          options={Array.from(nodes, ([value, label]) => ({ value, label }))} />}
      </div>
      <div className="mcui-form-grid-2 sc-picker">
        <div>
          <div className="sc-picker-head">
            <strong>{tx('可选', 'Available')} · {available.length}</strong>
            <Button size="small" type="link" disabled={!available.length || !slots}
              onClick={() => onChange([...value, ...available.slice(0, slots).map(item => item.id)])}>
              {!slots && limit ? tx('已达上限', 'Limit reached') : slots < available.length ? tx(`添加前 ${slots} 项`, `Add first ${slots}`) : tx('添加全部匹配项', 'Add all matches')}
            </Button>
          </div>
          <div className="sc-choices">
            {!available.length && <div className="sub-meta">{tx('没有更多匹配项', 'No more matches')}</div>}
            {available.map(item => (
              <button key={item.id} type="button" className="sc-choice" disabled={!slots} onClick={() => onChange([...value, item.id])}>
                <span>{item.name}<span className="sub-meta">#{item.id} · {item.detail}</span></span>
                <PlusOutlined />
              </button>
            ))}
          </div>
        </div>
        <div>
          <div className="sc-picker-head">
            <strong>{tx('已选顺序', 'Selected order')} · {value.length}</strong>
            <Button size="small" type="link" disabled={!value.length} onClick={() => onChange([])}>{tx('清空', 'Clear')}</Button>
          </div>
          <div className="sc-choices">
            {!value.length && <div className="sub-meta">{tx('点击可选项，按顺序添加', 'Choose items to add them in order')}</div>}
            {value.map((id, index) => {
              const item = byId.get(id);
              const name = item?.name ?? tx(`已失效 #${id}`, `Missing #${id}`);
              const up = tx(`上移 ${name}`, `Move up ${name}`);
              const down = tx(`下移 ${name}`, `Move down ${name}`);
              const remove = tx(`移除 ${name}`, `Remove ${name}`);
              return (
                <div key={id} className="sc-choice">
                  <span className={item ? undefined : 'sc-missing'}>
                    {index + 1}. {name}{item && <span className="sub-meta">#{id} · {item.detail}</span>}
                  </span>
                  <div>
                    <Button size="small" type="text" aria-label={up} title={up} icon={<ArrowUpOutlined />}
                      disabled={!index} onClick={() => move(index, -1)} />
                    <Button size="small" type="text" aria-label={down} title={down} icon={<ArrowDownOutlined />}
                      disabled={index === value.length - 1} onClick={() => move(index, 1)} />
                    <Button size="small" type="text" danger aria-label={remove} title={remove} icon={<CloseOutlined />}
                      onClick={() => onChange(value.filter(i => i !== id))} />
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}
