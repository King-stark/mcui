import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  BranchesOutlined,
  CloudDownloadOutlined,
  CodeOutlined,
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  ImportOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
  SaveOutlined,
  StarOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Empty,
  Input,
  Modal,
  Popconfirm,
  Radio,
  Segmented,
  Select,
  Space,
  Spin,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  apiRequest,
  copyToClipboard,
  type ClientItem,
  type ConfigSyncResult,
  type InboundItem,
  type NodeXrayConfigView,
  type OutboundProbeResult,
  type ShareLinkItem,
  type SubscriptionBundle,
  type XrayOutbound,
} from './api';
import { tr, useI18n, type TxFn } from './i18n';
import type { RoutingEditorProps } from './RoutingPage';
import BalancersSection from './xray/BalancersSection';
import DnsSection from './xray/DnsSection';
import { makeUniqueTag, summarizeOutbound } from './xray/outboundAdapter';
import { parseBatchShareLinks, parseShareLinkToOutbound } from './xray/outboundLinkParser';
import OutboundModal from './xray/OutboundModal';
import RoutingSection from './xray/RoutingSection';
import {
  isBalancerLoopbackTag,
  propagateOutboundTagRename,
  setDefaultOutboundTag,
} from './xray/templateHelpers';
import type { XrayTemplateState } from './xray/types';

const { Text } = Typography;

type JsonSectionKey =
  | 'all'
  | 'outbounds'
  | 'routing'
  | 'dns'
  | 'fakedns'
  | 'observatory'
  | 'burstObservatory'
  | 'reverse';

function showXraySyncResult(result: ConfigSyncResult, okMsg: string, pendingPrefix: string) {
  if (result.syncStatus === 'pending') {
    const details = result.syncErrors?.join(tr('；', '; '));
    message.warning(`${pendingPrefix}${details ? `${tr('：', ': ')}${details}` : ''}`, 8);
    return;
  }
  message.success(okMsg);
}

function templateFromConfig(cfg: NodeXrayConfigView): XrayTemplateState {
  const rt = cfg.routing && typeof cfg.routing === 'object' ? cfg.routing : { domainStrategy: 'AsIs', rules: [] };
  const state: XrayTemplateState = {
    outbounds: Array.isArray(cfg.outbounds) ? cfg.outbounds : [],
    routing: {
      ...rt,
      domainStrategy: rt.domainStrategy || 'AsIs',
      rules: Array.isArray(rt.rules) ? rt.rules : [],
    },
  };
  if (cfg.dns && typeof cfg.dns === 'object') state.dns = cfg.dns;
  if (Array.isArray(cfg.fakedns) && cfg.fakedns.length > 0) state.fakedns = cfg.fakedns;
  if (cfg.observatory && typeof cfg.observatory === 'object') state.observatory = cfg.observatory;
  if (cfg.burstObservatory && typeof cfg.burstObservatory === 'object') {
    state.burstObservatory = cfg.burstObservatory;
  }
  if (cfg.reverse && typeof cfg.reverse === 'object') state.reverse = cfg.reverse;
  return state;
}

function serializeSection(t: XrayTemplateState, key: JsonSectionKey): string {
  if (key === 'all') return JSON.stringify(t, null, 2);
  if (key === 'outbounds') return JSON.stringify(t.outbounds, null, 2);
  if (key === 'routing') return JSON.stringify(t.routing, null, 2);
  const val = t[key];
  return val !== undefined ? JSON.stringify(val, null, 2) : key === 'fakedns' ? '[]' : '{}';
}

function applySectionJson(
  t: XrayTemplateState,
  key: JsonSectionKey,
  rawText: string,
  tx: TxFn = tr,
): XrayTemplateState {
  const parsed = JSON.parse(rawText || (key === 'outbounds' || key === 'fakedns' ? '[]' : '{}'));
  if (key === 'all') {
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      throw new Error(tx('完整模板必须是 JSON 对象', 'Full template must be a JSON object'));
    }
    if (!Array.isArray(parsed.outbounds)) {
      throw new Error(tx('模板必须包含 outbounds 数组', 'Template must contain an outbounds array'));
    }
    if (!parsed.routing || typeof parsed.routing !== 'object' || Array.isArray(parsed.routing)) {
      throw new Error(tx('模板必须包含 routing 对象', 'Template must contain a routing object'));
    }
    return {
      outbounds: parsed.outbounds,
      routing: {
        ...parsed.routing,
        domainStrategy: parsed.routing.domainStrategy || 'AsIs',
        rules: Array.isArray(parsed.routing.rules) ? parsed.routing.rules : [],
      },
      ...(parsed.dns && typeof parsed.dns === 'object' ? { dns: parsed.dns } : {}),
      ...(Array.isArray(parsed.fakedns) && parsed.fakedns.length > 0
        ? { fakedns: parsed.fakedns }
        : {}),
      ...(parsed.observatory && typeof parsed.observatory === 'object'
        ? { observatory: parsed.observatory }
        : {}),
      ...(parsed.burstObservatory && typeof parsed.burstObservatory === 'object'
        ? { burstObservatory: parsed.burstObservatory }
        : {}),
      ...(parsed.reverse && typeof parsed.reverse === 'object' ? { reverse: parsed.reverse } : {}),
    };
  }

  const next = JSON.parse(JSON.stringify(t)) as XrayTemplateState;
  if (key === 'outbounds') {
    if (!Array.isArray(parsed)) throw new Error(tx('outbounds 必须是 JSON 数组', 'outbounds must be a JSON array'));
    next.outbounds = parsed;
    return next;
  }
  if (key === 'routing') {
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      throw new Error(tx('routing 必须是 JSON 对象', 'routing must be a JSON object'));
    }
    next.routing = {
      ...parsed,
      domainStrategy: parsed.domainStrategy || 'AsIs',
      rules: Array.isArray(parsed.rules) ? parsed.rules : [],
    };
    return next;
  }
  if (key === 'fakedns') {
    if (!Array.isArray(parsed)) throw new Error(tx('fakedns 必须是 JSON 数组', 'fakedns must be a JSON array'));
    if (parsed.length === 0) delete next.fakedns;
    else next.fakedns = parsed;
    return next;
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error(tx(`${key} 必须是 JSON 对象`, `${key} must be a JSON object`));
  }
  if (Object.keys(parsed).length === 0) delete next[key];
  else next[key] = parsed;
  return next;
}

const PROTOCOL_COLOR: Record<string, string> = {
  vless: 'blue',
  vmess: 'cyan',
  trojan: 'purple',
  shadowsocks: 'geekblue',
  hysteria: 'magenta',
  wireguard: 'orange',
  freedom: 'green',
  blackhole: 'red',
  socks: 'gold',
  http: 'gold',
  dns: 'lime',
  loopback: 'default',
};

export default function XrayRoutingPage({
  nodeId: selectedNodeId,
  nodes,
  selectors,
  onDirtyChange,
}: RoutingEditorProps) {
  const { tx } = useI18n();
  const qc = useQueryClient();

  const jsonSectionOptions = useMemo<{ value: JsonSectionKey; label: string }[]>(
    () => [
      { value: 'all', label: tx('完整配置模板 (Template)', 'Full Config Template') },
      { value: 'outbounds', label: tx('出站列表 (outbounds)', 'Outbounds (outbounds)') },
      { value: 'routing', label: tx('路由规则 (routing)', 'Routing (routing)') },
      { value: 'dns', label: tx('DNS 配置 (dns)', 'DNS Config (dns)') },
      { value: 'fakedns', label: tx('FakeDNS 池 (fakedns)', 'FakeDNS Pool (fakedns)') },
      { value: 'observatory', label: 'Observatory' },
      { value: 'burstObservatory', label: 'BurstObservatory' },
      { value: 'reverse', label: tx('Reverse 反向代理', 'Reverse Proxy') },
    ],
    [tx],
  );

  const [viewMode, setViewMode] = useState<'visual' | 'json'>('visual');
  const [activeTab, setActiveTab] = useState<'outbounds' | 'routing' | 'balancers' | 'dns'>(
    'outbounds',
  );
  const [template, setTemplate] = useState<XrayTemplateState>({
    outbounds: [],
    routing: { domainStrategy: 'AsIs', rules: [] },
  });
  const [dirty, setDirty] = useState(false);

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);

  // Advanced JSON view state
  const [jsonSection, setJsonSection] = useState<JsonSectionKey>('all');
  const [advancedJsonText, setAdvancedJsonText] = useState('');

  // Outbound modal
  const [outboundModalOpen, setOutboundModalOpen] = useState(false);
  const [outboundModalMode, setOutboundModalMode] = useState<'add' | 'edit'>('add');
  const [editingObIdx, setEditingObIdx] = useState<number | null>(null);

  // Batch share link import modal
  const [batchLinkOpen, setBatchLinkOpen] = useState(false);
  const [batchLinkText, setBatchLinkText] = useState('');
  const [batchDefaultDialer, setBatchDefaultDialer] = useState<string | undefined>(undefined);

  // Outbound JSON import modal
  const [jsonImportOpen, setJsonImportOpen] = useState(false);
  const [jsonImportMode, setJsonImportMode] = useState<'append' | 'replace'>('append');
  const [jsonImportText, setJsonImportText] = useState('');

  // Panel node inbound import modal
  const [nodeImportOpen, setNodeImportOpen] = useState(false);
  const [selectedImportClientId, setSelectedImportClientId] = useState<number | undefined>(
    undefined,
  );
  const [selectedLinkKeys, setSelectedLinkKeys] = useState<string[]>([]);

  // Outbound connectivity / latency probing
  const [probeMode, setProbeMode] = useState<'tcp' | 'http'>('tcp');
  const [probeResults, setProbeResults] = useState<Record<string, OutboundProbeResult>>({});
  const [probingTags, setProbingTags] = useState<string[]>([]);

  useEffect(() => {
    setProbeResults({});
    setProbingTags([]);
  }, [selectedNodeId]);

  const probeOutbounds = async (tags?: string[]) => {
    if (!selectedNodeId) return;
    if (dirty) {
      message.warning(
        tx(
          '当前存在未保存的出站改动，测速基于已保存配置执行，请先保存以测试最新修改',
          'Unsaved outbound changes exist; probing uses the saved config. Save first to test latest changes.',
        ),
      );
    }
    const targetTags = tags && tags.length > 0 ? tags : outbounds.map((o) => o.tag);
    setProbingTags((prev) => Array.from(new Set([...prev, ...targetTags])));
    try {
      const list = await apiRequest<OutboundProbeResult[]>(`/api/nodes/${selectedNodeId}/probe-outbounds`, {
        method: 'POST',
        body: JSON.stringify({ coreType: 'xray', tags: tags || [], mode: probeMode }),
      });
      setProbeResults((prev) => {
        const next = { ...prev };
        for (const item of list) next[item.tag] = item;
        return next;
      });
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('出站测速失败', 'Outbound probe failed'));
    } finally {
      setProbingTags((prev) => prev.filter((t) => !targetTags.includes(t)));
    }
  };

  const { data: inbounds = [] } = useQuery({
    queryKey: ['inbounds'],
    queryFn: () => apiRequest<InboundItem[]>('/api/inbounds'),
  });

  const { data: clients = [] } = useQuery({
    queryKey: ['clients'],
    queryFn: () => apiRequest<ClientItem[]>('/api/clients'),
  });

  const selectedNode = useMemo(
    () => nodes.find((n) => n.id === selectedNodeId) ?? null,
    [nodes, selectedNodeId],
  );

  const selectedNodeXraySlot = useMemo(
    () => selectedNode?.cores?.find((c) => c.coreType === 'xray'),
    [selectedNode],
  );

  const nodeXrayInbounds = useMemo(
    () => inbounds.filter((ib) => ib.nodeId === selectedNodeId && ib.coreType === 'xray'),
    [inbounds, selectedNodeId],
  );

  const inboundTagOptions = useMemo(
    () =>
      nodeXrayInbounds.map((ib) => ({
        value: ib.tag,
        label: `${ib.tag} (${ib.protocol}:${ib.port}${ib.remark ? ` · ${ib.remark}` : ''})`,
      })),
    [nodeXrayInbounds],
  );

  const clientEmailOptions = useMemo(
    () => clients.map((c) => ({ label: c.email, value: c.email })),
    [clients],
  );

  const {
    data: configData,
    isLoading: configLoading,
    refetch: refetchConfig,
  } = useQuery({
    queryKey: ['node-xray-config', selectedNodeId],
    queryFn: () => apiRequest<NodeXrayConfigView>(`/api/nodes/${selectedNodeId}/xray-config`),
    enabled: selectedNodeId > 0,
  });

  const { data: importClientLinks, isFetching: importLinksLoading } = useQuery({
    queryKey: ['client-links', selectedImportClientId],
    queryFn: () => apiRequest<SubscriptionBundle>(`/api/clients/${selectedImportClientId}/links`),
    enabled: nodeImportOpen && Boolean(selectedImportClientId),
  });

  useEffect(() => {
    if (!configData) return;
    const next = templateFromConfig(configData);
    setTemplate(next);
    setAdvancedJsonText(serializeSection(next, jsonSection));
    setDirty(false);
  }, [configData]);

  const mutateTemplate = useCallback((mutator: (draft: XrayTemplateState) => void) => {
    setTemplate((prev) => {
      const draft = JSON.parse(JSON.stringify(prev)) as XrayTemplateState;
      mutator(draft);
      return draft;
    });
    setDirty(true);
  }, []);

  const handleViewModeChange = (nextMode: 'visual' | 'json') => {
    if (nextMode === viewMode) return;
    if (nextMode === 'json') {
      setAdvancedJsonText(serializeSection(template, jsonSection));
      setViewMode('json');
      return;
    }
    try {
      const updated = applySectionJson(template, jsonSection, advancedJsonText, tx);
      setTemplate(updated);
      setViewMode('visual');
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : tx('JSON 语法无效，无法切换视图', 'Invalid JSON syntax, cannot switch view'),
      );
    }
  };

  const handleJsonSectionChange = (nextSection: JsonSectionKey) => {
    try {
      const updated = applySectionJson(template, jsonSection, advancedJsonText, tx);
      setTemplate(updated);
      setJsonSection(nextSection);
      setAdvancedJsonText(serializeSection(updated, nextSection));
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : tx('当前编辑区的 JSON 语法无效，请先修正', 'Invalid JSON in editor; please fix it first'),
      );
    }
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      let payload = template;
      if (viewMode === 'json') {
        payload = applySectionJson(template, jsonSection, advancedJsonText, tx);
        setTemplate(payload);
      }
      return apiRequest<NodeXrayConfigView>(`/api/nodes/${selectedNodeId}/xray-config`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
    },
    onSuccess: (res) => {
      qc.setQueryData(['node-xray-config', selectedNodeId], res);
      qc.invalidateQueries({ queryKey: ['nodes'] });
      setDirty(false);
      showXraySyncResult(
        res,
        tx('Xray 出站、路由与高级配置已保存并下发至节点', 'Xray outbounds, routing and advanced config saved & deployed'),
        tx('配置已保存到主控，但节点暂未生效', 'Saved on controller, but node sync is pending'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const resetMutation = useMutation({
    mutationFn: () =>
      apiRequest<NodeXrayConfigView>(`/api/nodes/${selectedNodeId}/xray-config`, {
        method: 'DELETE',
      }),
    onSuccess: (res) => {
      qc.setQueryData(['node-xray-config', selectedNodeId], res);
      qc.invalidateQueries({ queryKey: ['nodes'] });
      setDirty(false);
      showXraySyncResult(
        res,
        tx('已恢复内置默认出站与路由配置并同步', 'Restored default Xray outbounds & routing config and synced'),
        tx('已恢复默认配置，但节点暂未生效', 'Default config restored, but node sync is pending'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const outbounds = template.outbounds || [];
  const rules = template.routing?.rules || [];
  const balancers = template.routing?.balancers || [];
  const existingOutboundTags = useMemo(() => outbounds.map((o) => o.tag), [outbounds]);

  const outboundReferences = (tag: string) => {
    const refs: string[] = [];
    (template.routing?.rules || []).forEach((rule, i) => {
      if (rule.outboundTag === tag) refs.push(tx(`路由规则 ${i + 1}`, `Routing Rule ${i + 1}`));
    });
    (template.routing?.balancers || []).forEach((balancer) => {
      if (balancer.fallbackTag === tag) {
        refs.push(tx(`均衡器 ${balancer.tag} 的回退目标`, `Fallback target of balancer ${balancer.tag}`));
      }
      if (balancer.selector?.some((selector) => tag.startsWith(selector))) {
        refs.push(tx(`均衡器 ${balancer.tag} 的选择器`, `Selector of balancer ${balancer.tag}`));
      }
    });
    template.outbounds.forEach((outbound) => {
      const sockopt = outbound.streamSettings?.sockopt as { dialerProxy?: string } | undefined;
      if (sockopt?.dialerProxy === tag) {
        refs.push(tx(`出站 ${outbound.tag} 的链式代理`, `dialerProxy of outbound ${outbound.tag}`));
      }
    });
    return refs;
  };

  const handleSaveOutbound = (nextOb: XrayOutbound) => {
    const previousTag = editingObIdx === null ? undefined : template.outbounds[editingObIdx]?.tag;
    if (previousTag && previousTag !== nextOb.tag) {
      const refs = outboundReferences(previousTag);
      if (
        refs.length &&
        !window.confirm(
          tx(
            `修改标签会影响以下引用，确认继续？\n${refs.join('\n')}`,
            `Renaming this tag affects the following references. Continue?\n${refs.join('\n')}`,
          ),
        )
      ) {
        return;
      }
    }
    mutateTemplate((draft) => {
      if (outboundModalMode === 'add' || editingObIdx === null) {
        draft.outbounds.push(nextOb);
        return;
      }
      const prevTag = draft.outbounds[editingObIdx]?.tag;
      draft.outbounds[editingObIdx] = nextOb;
      if (prevTag && prevTag !== nextOb.tag) {
        propagateOutboundTagRename(draft, prevTag, nextOb.tag);
      }
    });
    setOutboundModalOpen(false);
    message.success(
      outboundModalMode === 'add'
        ? tx(`已添加出站 "${nextOb.tag}"`, `Added outbound "${nextOb.tag}"`)
        : tx(`已更新出站 "${nextOb.tag}"`, `Updated outbound "${nextOb.tag}"`),
    );
  };

  const handleBatchShareImport = () => {
    const { outbounds: parsed, errors } = parseBatchShareLinks(batchLinkText);
    if (parsed.length === 0) {
      message.error(errors[0] || tx('未能解析出有效出站配置', 'No valid outbounds parsed'));
      return;
    }
    mutateTemplate((draft) => {
      const usedTags = new Set(draft.outbounds.map((o) => o.tag));
      for (const item of parsed) {
        const cloned = JSON.parse(JSON.stringify(item)) as XrayOutbound;
        cloned.tag = makeUniqueTag(cloned.tag, usedTags);
        usedTags.add(cloned.tag);
        if (batchDefaultDialer?.trim() && batchDefaultDialer.trim() !== cloned.tag) {
          cloned.streamSettings = {
            ...(cloned.streamSettings || {}),
            sockopt: {
              ...((cloned.streamSettings as Record<string, any> | undefined)?.sockopt || {}),
              dialerProxy: batchDefaultDialer.trim(),
            },
          };
        }
        draft.outbounds.push(cloned);
      }
    });
    setBatchLinkOpen(false);
    setBatchLinkText('');
    setBatchDefaultDialer(undefined);
    if (errors.length > 0) {
      message.warning(
        tx(
          `已导入 ${parsed.length} 个出站；另有 ${errors.length} 行解析失败：${errors[0]}`,
          `Imported ${parsed.length} outbound(s); ${errors.length} line(s) failed: ${errors[0]}`,
        ),
        6,
      );
    } else {
      message.success(tx(`成功导入 ${parsed.length} 个出站节点`, `Imported ${parsed.length} outbounds`));
    }
  };

  const handleOutboundJsonImport = () => {
    try {
      const parsed = JSON.parse(jsonImportText);
      const list: XrayOutbound[] = Array.isArray(parsed)
        ? parsed
        : parsed && typeof parsed === 'object'
          ? [parsed as XrayOutbound]
          : [];
      if (list.length === 0) {
        throw new Error(tx('请输入出站 JSON 对象或数组', 'Please enter an outbound JSON object or array'));
      }
      for (const ob of list) {
        if (!ob?.tag || !ob?.protocol) {
          throw new Error(tx('每个出站对象必须包含 tag 和 protocol', 'Each outbound object must include tag and protocol'));
        }
        if (ob.tag === 'mcui-api') {
          throw new Error(tx('不能使用保留标签 mcui-api', 'Cannot use reserved tag mcui-api'));
        }
      }
      mutateTemplate((draft) => {
        if (jsonImportMode === 'replace') {
          draft.outbounds = list;
          return;
        }
        const usedTags = new Set(draft.outbounds.map((o) => o.tag));
        for (const item of list) {
          const cloned = JSON.parse(JSON.stringify(item)) as XrayOutbound;
          cloned.tag = makeUniqueTag(cloned.tag, usedTags);
          usedTags.add(cloned.tag);
          draft.outbounds.push(cloned);
        }
      });
      setJsonImportOpen(false);
      setJsonImportText('');
      message.success(
        jsonImportMode === 'replace'
          ? tx(`成功替换 ${list.length} 个出站`, `Replaced with ${list.length} outbound(s)`)
          : tx(`成功追加 ${list.length} 个出站`, `Appended ${list.length} outbound(s)`),
      );
    } catch (err) {
      message.error(err instanceof Error ? err.message : tx('JSON 解析失败', 'Failed to parse JSON'));
    }
  };

  const handleImportSelectedNodeLinks = () => {
    const items = importClientLinks?.linkItems || [];
    const chosen = items.filter((_, idx) => selectedLinkKeys.includes(String(idx)));
    if (chosen.length === 0) {
      message.warning(tx('请至少勾选一条面板节点入站链接', 'Please select at least one panel inbound link'));
      return;
    }
    const failures: string[] = [];
    const built: XrayOutbound[] = [];
    for (const item of chosen) {
      try {
        const preferredTag = `${item.inboundRemark || item.protocol}-${item.nodeName}`;
        built.push(parseShareLinkToOutbound(item.link, preferredTag));
      } catch (err) {
        failures.push(
          `${item.inboundRemark || item.protocol}/${item.nodeName}: ${
            err instanceof Error ? err.message : tx('失败', 'Failed')
          }`,
        );
      }
    }
    if (built.length > 0) {
      mutateTemplate((draft) => {
        const used = new Set(draft.outbounds.map((o) => o.tag));
        for (const ob of built) {
          ob.tag = makeUniqueTag(ob.tag, used);
          used.add(ob.tag);
          draft.outbounds.push(ob);
        }
      });
    }
    setNodeImportOpen(false);
    setSelectedLinkKeys([]);
    if (failures.length > 0) {
      message.warning(
        tx(
          `导入 ${built.length} 个，跳过 ${failures.length} 个（${failures[0]}）`,
          `Imported ${built.length}, skipped ${failures.length} (${failures[0]})`,
        ),
        6,
      );
    } else {
      message.success(
        tx(
          `已将 ${built.length} 个面板入站导入为当前节点出站`,
          `Imported ${built.length} panel inbound(s) as outbounds`,
        ),
      );
    }
  };

  const outboundColumns: ColumnsType<XrayOutbound & { __idx: number }> = [
    {
      title: tx('顺序', 'Order'),
      width: 168,
      render: (_, row) => (
        <div className="mcui-outbound-order">
          <Text type="secondary" className="mcui-outbound-order-idx">
            #{row.__idx + 1}
          </Text>
          <span className="mcui-outbound-order-default">
            {row.__idx === 0 ? (
              <Tag color="gold" style={{ marginInlineEnd: 0 }}>
                {tx('默认', 'Default')}
              </Tag>
            ) : (
              <Tooltip title={tx('设为默认出站（移至第一位）', 'Set as default outbound (move to top)')}>
                <Button
                  type="text"
                  size="small"
                  icon={<StarOutlined />}
                  onClick={() => {
                    mutateTemplate((draft) => {
                      setDefaultOutboundTag(draft, row.tag);
                    });
                  }}
                />
              </Tooltip>
            )}
          </span>
          <Button
            type="text"
            size="small"
            icon={<ArrowUpOutlined />}
            disabled={row.__idx === 0}
            onClick={() =>
              mutateTemplate((draft) => {
                const [moved] = draft.outbounds.splice(row.__idx, 1);
                draft.outbounds.splice(row.__idx - 1, 0, moved);
              })
            }
          />
          <Button
            type="text"
            size="small"
            icon={<ArrowDownOutlined />}
            disabled={row.__idx === outbounds.length - 1}
            onClick={() =>
              mutateTemplate((draft) => {
                const [moved] = draft.outbounds.splice(row.__idx, 1);
                draft.outbounds.splice(row.__idx + 1, 0, moved);
              })
            }
          />
        </div>
      ),
    },
    {
      title: tx('Tag 标识', 'Tag'),
      width: 190,
      render: (_, row) => {
        const dialer = (row.streamSettings as Record<string, any> | undefined)?.sockopt?.dialerProxy;
        return (
          <Space orientation="vertical" size={2}>
            <Space size={4} wrap>
              <Text strong className="mono">
                {row.tag}
              </Text>
              {isBalancerLoopbackTag(row.tag) && (
                <Tag color="purple">{tx('均衡回环', 'Balancer Loopback')}</Tag>
              )}
            </Space>
            {dialer && (
              <Tag color="geekblue" style={{ width: 'fit-content' }}>
                via {dialer}
              </Tag>
            )}
          </Space>
        );
      },
    },
    {
      title: tx('协议', 'Protocol'),
      width: 115,
      render: (_, row) => {
        const proto = (row.protocol || '').toLowerCase();
        return <Tag color={PROTOCOL_COLOR[proto] || 'default'}>{proto || '-'}</Tag>;
      },
    },
    {
      title: tx('参数与链路摘要', 'Summary'),
      ellipsis: { showTitle: false },
      render: (_, row) => {
        const summary = summarizeOutbound(row, tx);
        return (
          <Tooltip title={summary}>
            <Text className="mono mcui-ellipsis" style={{ fontSize: 12 }}>
              {summary}
            </Text>
          </Tooltip>
        );
      },
    },
    {
      title: tx('连通性 / 延迟', 'Connectivity / Latency'),
      width: 120,
      render: (_, row) => {
        const isProbing = probingTags.includes(row.tag);
        const res = probeResults[row.tag];
        if (isProbing) return <Tag color="processing">{tx('测速中...', 'Probing...')}</Tag>;
        if (!res) return <Text type="secondary">-</Text>;
        const color = !res.ok ? 'error' : res.latencyMs <= 150 ? 'success' : res.latencyMs <= 400 ? 'warning' : 'volcano';
        const tip = res.ok
          ? `${res.mode.toUpperCase()} · ${res.target || ''}${res.statusCode ? ` (HTTP ${res.statusCode})` : ''}`
          : res.error || tx('连接失败', 'Connection failed');
        return (
          <Tooltip title={tip}>
            <Tag color={color} style={{ marginInlineEnd: 0 }}>
              {res.ok ? `${res.latencyMs} ms` : tx('失败', 'Failed')}
            </Tag>
          </Tooltip>
        );
      },
    },
    {
      title: tx('操作', 'Actions'),
      width: 185,
      align: 'right',
      render: (_, row) => (
        <div className="mcui-table-actions">
          <Tooltip title={tx(`测试出站连通性 (${probeMode.toUpperCase()})`, `Test outbound connectivity (${probeMode.toUpperCase()})`)}>
            <Button
              type="link"
              size="small"
              icon={<ThunderboltOutlined />}
              loading={probingTags.includes(row.tag)}
              disabled={!selectedNode?.online}
              onClick={() => void probeOutbounds([row.tag])}
            />
          </Tooltip>
          <Button
            type="link"
            size="small"
            icon={<EditOutlined />}
            onClick={() => {
              setEditingObIdx(row.__idx);
              setOutboundModalMode('edit');
              setOutboundModalOpen(true);
            }}
          >
            {tx('编辑', 'Edit')}
          </Button>
          <Button
            type="link"
            size="small"
            onClick={() =>
              mutateTemplate((draft) => {
                const clone = JSON.parse(JSON.stringify(row)) as XrayOutbound & { __idx?: number };
                delete clone.__idx;
                clone.tag = makeUniqueTag(`${clone.tag}-copy`, draft.outbounds.map((o) => o.tag));
                draft.outbounds.splice(row.__idx + 1, 0, clone);
              })
            }
          >
            {tx('复制', 'Clone')}
          </Button>
          <Popconfirm
            title={tx(`确认删除出站 "${row.tag}"？`, `Delete outbound "${row.tag}"?`)}
            description={
              outboundReferences(row.tag).length
                ? tx(
                    `请先处理引用：${outboundReferences(row.tag).join('、')}`,
                    `Resolve references first: ${outboundReferences(row.tag).join(', ')}`,
                  )
                : row.__idx === 0
                  ? tx(
                      `默认出站将变为 ${outbounds[1]?.tag || '无'}`,
                      `Default outbound will become ${outbounds[1]?.tag || 'none'}`,
                    )
                  : undefined
            }
            okButtonProps={{ disabled: outboundReferences(row.tag).length > 0 }}
            onConfirm={() => {
              mutateTemplate((draft) => {
                draft.outbounds.splice(row.__idx, 1);
              });
            }}
          >
            <Button type="link" size="small" danger icon={<DeleteOutlined />} />
          </Popconfirm>
        </div>
      ),
    },
  ];

  const outboundRows = useMemo(
    () => outbounds.map((o, idx) => ({ ...o, __idx: idx })),
    [outbounds],
  );

  const linkItems: ShareLinkItem[] = importClientLinks?.linkItems || [];

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('Xray 路由与出站编排 (3x-ui 模板)', 'Xray Routing & Outbounds (3x-ui Template)')}
          </Typography.Title>
          <Text type="secondary" style={{ fontSize: 13 }}>
            {tx(
              '支持分享链接秒转配置、多跳链式代理 (dialerProxy)、RoutingBasic 分流、均衡器测速与内置 DNS',
              'Supports share-link parsing, multi-hop dialerProxy, RoutingBasic, balancer probing, and built-in DNS',
            )}
          </Text>
        </div>

        <div className="mcui-filter-bar">
          {selectors}

          <Segmented
            value={viewMode}
            onChange={(val) => handleViewModeChange(val as 'visual' | 'json')}
            options={[
              { label: tx('可视化编排', 'Visual Editor'), value: 'visual', icon: <BranchesOutlined /> },
              { label: tx('高级 JSON', 'Advanced JSON'), value: 'json', icon: <CodeOutlined /> },
            ]}
          />

          <Tooltip title={tx('从服务端重新加载', 'Reload from server')}>
            <Button
              icon={<ReloadOutlined />}
              onClick={() => {
                if (!dirty) {
                  void refetchConfig();
                  return;
                }
                Modal.confirm({
                  title: tx('确认重新加载配置？', 'Reload configuration?'),
                  content: tx(
                    '当前存在未保存的修改，重新加载将丢弃这些修改。',
                    'You have unsaved changes. Reloading will discard them.',
                  ),
                  okText: tx('放弃修改并重载', 'Discard & Reload'),
                  cancelText: tx('取消', 'Cancel'),
                  okButtonProps: { danger: true },
                  onOk: () => void refetchConfig(),
                });
              }}
              disabled={!selectedNodeId}
            />
          </Tooltip>

          <Popconfirm
            title={tx(
              '确认恢复为 MCUI 默认出站与路由配置（将清空自定义 DNS/均衡器/规则）？',
              'Restore MCUI default outbounds & routing config (clears custom DNS/balancers/rules)?',
            )}
            onConfirm={() => resetMutation.mutate()}
            disabled={!selectedNodeId || configData?.isDefault}
          >
            <Button disabled={!selectedNodeId || configData?.isDefault} loading={resetMutation.isPending}>
              {tx('恢复默认', 'Reset Default')}
            </Button>
          </Popconfirm>

          <Button
            type="primary"
            icon={<SaveOutlined />}
            disabled={!selectedNodeId}
            loading={saveMutation.isPending}
            onClick={() => saveMutation.mutate()}
          >
            {dirty ? tx('保存并下发 *', 'Save & Deploy *') : tx('保存并下发', 'Save & Deploy')}
          </Button>
        </div>
      </div>

        <Spin spinning={configLoading}>
          <Space orientation="vertical" size={12} style={{ width: '100%' }}>
            {dirty && (
              <div className="mcui-dirty-banner">
                <Text strong style={{ fontSize: 13 }}>
                  {tx(
                    '当前有未保存的 Xray 路由 / 出站修改，请记得保存并下发至节点',
                    'You have unsaved Xray routing/outbound changes. Remember to save and deploy to the node.',
                  )}
                </Text>
                <Space size={8}>
                  <Button
                    size="small"
                    onClick={() => {
                      if (!configData) return;
                      const next = templateFromConfig(configData);
                      setTemplate(next);
                      setAdvancedJsonText(serializeSection(next, jsonSection));
                      setDirty(false);
                    }}
                  >
                    {tx('放弃修改', 'Discard')}
                  </Button>
                  <Button
                    size="small"
                    type="primary"
                    icon={<SaveOutlined />}
                    loading={saveMutation.isPending}
                    onClick={() => saveMutation.mutate()}
                  >
                    {tx('立即保存并下发', 'Save & Deploy Now')}
                  </Button>
                </Space>
              </div>
            )}
            {selectedNode && (!selectedNode.online || !selectedNodeXraySlot?.installed) && (
              <Alert
                type="warning"
                showIcon
                title={
                  !selectedNodeXraySlot?.installed
                    ? tx(
                        `节点 "${selectedNode.name}" 尚未安装 Xray 内核，配置将保存在主控，待安装启动 Xray 后自动下发。`,
                        `Node "${selectedNode.name}" does not have Xray installed yet. Config is saved on controller and will deploy once Xray is installed and started.`,
                      )
                    : tx(
                        `节点 "${selectedNode.name}" 当前离线，保存的配置将在节点恢复在线后自动同步。`,
                        `Node "${selectedNode.name}" is currently offline. Saved config will sync automatically when it comes online.`,
                      )
                }
              />
            )}

            {configData?.syncStatus === 'pending' && (
              <Alert
                type="warning"
                showIcon
                title={tx('最近一次下发存在待同步异常', 'Last deployment has pending sync errors')}
                description={configData.syncErrors?.join(tx('；', '; '))}
              />
            )}

            {configData?.isDefault && (
              <Alert
                type="info"
                showIcon
                title={tx(
                  '当前节点使用系统默认出站路由模板（direct 直连 + blocked 拦截私有 IP）。任意修改并保存后将持久化至该节点。',
                  'This node uses the default outbound/routing template (direct + blocked private IPs). Any saved change will persist for this node.',
                )}
              />
            )}

            {viewMode === 'visual' ? (
              <Card className="mcui-card">
                <Tabs
                  activeKey={activeTab}
                  onChange={(k) => setActiveTab(k as typeof activeTab)}
                  items={[
                    {
                      key: 'outbounds',
                      label: tx(`出站管理 (${outbounds.length})`, `Outbounds (${outbounds.length})`),
                      children: (
                        <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                          <Space wrap>
                            <Button
                              type="primary"
                              icon={<PlusOutlined />}
                              onClick={() => {
                                setEditingObIdx(null);
                                setOutboundModalMode('add');
                                setOutboundModalOpen(true);
                              }}
                            >
                              {tx('添加出站 (支持分享链接转 JSON)', 'Add Outbound (Share Link Supported)')}
                            </Button>
                            <Button
                              icon={<LinkOutlined />}
                              onClick={() => {
                                setBatchLinkText('');
                                setBatchDefaultDialer(undefined);
                                setBatchLinkOpen(true);
                              }}
                            >
                              {tx('批量链接 / 订阅导入', 'Batch Links / Subscription Import')}
                            </Button>
                            <Space.Compact>
                              <Select
                                value={probeMode}
                                onChange={(v) => setProbeMode(v as 'tcp' | 'http')}
                                style={{ width: 88 }}
                                options={[
                                  { value: 'tcp', label: 'TCP' },
                                  { value: 'http', label: 'HTTP' },
                                ]}
                              />
                              <Button
                                icon={<ThunderboltOutlined />}
                                loading={probingTags.length > 0}
                                disabled={!selectedNode?.online || outbounds.length === 0}
                                onClick={() => void probeOutbounds()}
                              >
                                {tx('全部测速', 'Probe All')}
                              </Button>
                            </Space.Compact>
                            <Button
                              icon={<CloudDownloadOutlined />}
                              onClick={() => {
                                setSelectedLinkKeys([]);
                                setNodeImportOpen(true);
                              }}
                            >
                              {tx('从面板其他节点导入', 'Import from Panel Nodes')}
                            </Button>
                            <Button
                              icon={<ImportOutlined />}
                              onClick={() => {
                                setJsonImportText('');
                                setJsonImportOpen(true);
                              }}
                            >
                              {tx('导入出站 JSON', 'Import Outbounds JSON')}
                            </Button>
                            <Button
                              icon={<CopyOutlined />}
                              onClick={() =>
                                copyToClipboard(JSON.stringify(outbounds, null, 2))
                                  .then(() => message.success(tx('已复制全部 Outbounds JSON', 'Copied all Outbounds JSON')))
                                  .catch((e: unknown) => message.error(e instanceof Error ? e.message : tx('复制失败', 'Copy failed')))
                              }
                            >
                              {tx('复制出站 JSON', 'Copy Outbounds JSON')}
                            </Button>
                          </Space>

                          <Table
                            rowKey="__idx"
                            size="small"
                            scroll={{ x: 910 }}
                            columns={outboundColumns}
                            dataSource={outboundRows}
                            pagination={false}
                            locale={{
                              emptyText: (
                                <Empty
                                  description={tx('暂无出站节点，请添加或导入', 'No outbounds yet; add or import one')}
                                />
                              ),
                            }}
                          />
                        </Space>
                      ),
                    },
                    {
                      key: 'routing',
                      label: tx(`路由与基础分流 (${rules.length})`, `Routing & Basic Rules (${rules.length})`),
                      children: (
                        <RoutingSection
                          template={template}
                          mutateTemplate={mutateTemplate}
                          inboundTagOptions={inboundTagOptions}
                          clientEmailOptions={clientEmailOptions}
                        />
                      ),
                    },
                    {
                      key: 'balancers',
                      label: tx(`负载均衡与测速 (${balancers.length})`, `Balancers & Probing (${balancers.length})`),
                      children: (
                        <BalancersSection template={template} mutateTemplate={mutateTemplate} />
                      ),
                    },
                    {
                      key: 'dns',
                      label: tx(
                        `DNS 与 FakeDNS${template.dns ? ' (已启用)' : ''}`,
                        `DNS & FakeDNS${template.dns ? ' (Enabled)' : ''}`,
                      ),
                      children: <DnsSection template={template} mutateTemplate={mutateTemplate} />,
                    },
                  ]}
                />
              </Card>
            ) : (
              <Card className="mcui-card">
                <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                  <Space style={{ justifyContent: 'space-between', width: '100%' }} wrap>
                    <Space wrap>
                      <Text strong>{tx('编辑区块：', 'Section:')}</Text>
                      <Select<JsonSectionKey>
                        value={jsonSection}
                        style={{ width: 240 }}
                        options={jsonSectionOptions}
                        onChange={handleJsonSectionChange}
                      />
                    </Space>
                    <Space wrap>
                      <Button
                        size="small"
                        onClick={() => {
                          try {
                            const parsed = JSON.parse(advancedJsonText);
                            setAdvancedJsonText(JSON.stringify(parsed, null, 2));
                          } catch {
                            message.error(tx('JSON 语法无效，无法格式化', 'Invalid JSON syntax, cannot format'));
                          }
                        }}
                      >
                        {tx('格式化 JSON', 'Format JSON')}
                      </Button>
                      <Button
                        size="small"
                        icon={<CopyOutlined />}
                        onClick={() =>
                          copyToClipboard(advancedJsonText)
                            .then(() => message.success(tx('已复制当前 JSON', 'Copied current JSON')))
                            .catch((e: unknown) => message.error(e instanceof Error ? e.message : tx('复制失败', 'Copy failed')))
                        }
                      >
                        {tx('复制当前区块', 'Copy Section')}
                      </Button>
                    </Space>
                  </Space>

                  <Alert
                    type="info"
                    showIcon
                    title={tx(
                      '提示：下发到节点 Agent 时，mcui 会自动保留并前置 mcui-api 控制面出站及规则，并将已禁用的路由规则过滤。',
                      'Note: When deploying to node agents, mcui automatically preserves and prepends the mcui-api control outbound/rule and strips disabled routing rules.',
                    )}
                  />

                  <Input.TextArea
                    className="mono"
                    rows={22}
                    value={advancedJsonText}
                    onChange={(e) => {
                      setAdvancedJsonText(e.target.value);
                      setDirty(true);
                    }}
                    style={{ fontSize: 12 }}
                  />
                </Space>
              </Card>
            )}
          </Space>
        </Spin>

      {/* Outbound Add/Edit Modal (with Share Link -> JSON/Form Parser inside!) */}
      <OutboundModal
        open={outboundModalOpen}
        mode={outboundModalMode}
        initialOutbound={editingObIdx !== null ? outbounds[editingObIdx] : null}
        existingTags={existingOutboundTags}
        onCancel={() => setOutboundModalOpen(false)}
        onSave={handleSaveOutbound}
      />

      {/* Batch Share Link Import Modal */}
      <Modal
        open={batchLinkOpen}
        title={tx('批量分享链接 / Base64 订阅导入', 'Batch Share Links / Base64 Subscription Import')}
        width={680}
        onCancel={() => setBatchLinkOpen(false)}
        onOk={handleBatchShareImport}
        okText={tx('批量解析并导入', 'Parse & Import')}
        cancelText={tx('取消', 'Cancel')}
      >
        <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            title={tx(
              '支持一行一个节点链接（vless:// / vmess:// / trojan:// / ss:// / hy2:// / wireguard:// / socks5:// / socks:// / http://），或直接粘贴整段 Base64 订阅内容。',
              'Supports one share link per line (vless:// / vmess:// / trojan:// / ss:// / hy2:// / wireguard:// / socks5:// / socks:// / http://), or paste a full Base64 subscription.',
            )}
          />
          <div>
            <Text>{tx('可选：统一绑定前置代理链 (dialerProxy)', 'Optional: Bind dialerProxy for all imported outbounds')}</Text>
            <Select
              allowClear
              style={{ width: '100%', marginTop: 4 }}
              value={batchDefaultDialer}
              onChange={(v) => setBatchDefaultDialer(v)}
              placeholder={tx('留空则直接连接各节点', 'Leave empty to connect directly')}
              options={existingOutboundTags
                .filter((t) => t && t !== 'mcui-api' && !isBalancerLoopbackTag(t))
                .map((t) => ({ value: t, label: t }))}
            />
          </div>
          <Input.TextArea
            className="mono"
            rows={10}
            value={batchLinkText}
            onChange={(e) => setBatchLinkText(e.target.value)}
            placeholder={tx('粘贴多行分享链接或 Base64 订阅文本...', 'Paste multiple share links or Base64 subscription text...')}
            style={{ fontSize: 12 }}
          />
        </Space>
      </Modal>

      {/* Outbound JSON Import Modal */}
      <Modal
        open={jsonImportOpen}
        title={tx('导入 Outbounds JSON', 'Import Outbounds JSON')}
        width={640}
        onCancel={() => setJsonImportOpen(false)}
        onOk={handleOutboundJsonImport}
        okText={tx('执行导入', 'Import')}
        cancelText={tx('取消', 'Cancel')}
      >
        <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
          <Radio.Group
            value={jsonImportMode}
            onChange={(e) => setJsonImportMode(e.target.value)}
            optionType="button"
          >
            <Radio.Button value="append">{tx('追加到现有出站', 'Append to existing')}</Radio.Button>
            <Radio.Button value="replace">{tx('替换全部出站列表', 'Replace all outbounds')}</Radio.Button>
          </Radio.Group>
          <Input.TextArea
            className="mono"
            rows={12}
            value={jsonImportText}
            onChange={(e) => setJsonImportText(e.target.value)}
            placeholder={tx(
              '粘贴单个出站 JSON 对象 { "tag": "...", "protocol": "..." } 或对象数组',
              'Paste a single outbound JSON object { "tag": "...", "protocol": "..." } or an array',
            )}
            style={{ fontSize: 12 }}
          />
        </Space>
      </Modal>

      {/* Panel Node Inbound -> Chained Outbound Import Modal */}
      <Modal
        open={nodeImportOpen}
        title={tx('从面板现有节点导入链式出站', 'Import Chained Outbounds from Panel Nodes')}
        width={700}
        onCancel={() => setNodeImportOpen(false)}
        onOk={handleImportSelectedNodeLinks}
        okText={tx('导入选中入站为出站', 'Import Selected as Outbounds')}
        cancelText={tx('取消', 'Cancel')}
      >
        <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            title={tx(
              '选择任意客户端以读取其在面板纳管节点上的连接凭据，并一键转换为当前节点的上游代理出站（支持跨机中转 / 链式落地）。',
              'Select any client to read its connection credentials across managed nodes and convert them into upstream outbounds (supports cross-node relay / chaining).',
            )}
          />
          <Select
            style={{ width: '100%' }}
            placeholder={tx('选择一个客户端获取连接凭据', 'Select a client to fetch connection credentials')}
            value={selectedImportClientId}
            onChange={(v) => {
              setSelectedImportClientId(v);
              setSelectedLinkKeys([]);
            }}
            options={clients.map((c) => ({
              value: c.id,
              label: `${c.email}${c.subId ? ` (${c.subId})` : ''}`,
            }))}
          />

          <Spin spinning={importLinksLoading}>
            {selectedImportClientId ? (
              linkItems.length === 0 ? (
                <Empty description={tx('该客户端暂无可用入站链接', 'No available inbound links for this client')} />
              ) : (
                <Checkbox.Group
                  style={{ width: '100%' }}
                  value={selectedLinkKeys}
                  onChange={(vals) => setSelectedLinkKeys(vals.map(String))}
                >
                  <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                    {linkItems.map((item, idx) => (
                      <div
                        key={`${item.nodeId}-${item.inboundId}-${idx}`}
                        className="mcui-sub-card"
                      >
                        <Checkbox value={String(idx)}>
                          <Space size={8} wrap>
                            <Text strong>{item.inboundRemark || `${tx('入站', 'Inbound')}:${item.port}`}</Text>
                            <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                              {item.nodeName}
                            </Tag>
                            <Tag style={{ marginInlineEnd: 0 }}>{item.protocol}</Tag>
                            <Text type="secondary" className="mono" style={{ fontSize: 12 }}>
                              :{item.port}
                            </Text>
                          </Space>
                        </Checkbox>
                      </div>
                    ))}
                  </Space>
                </Checkbox.Group>
              )
            ) : (
              <Empty description={tx('请先选择客户端', 'Please select a client first')} />
            )}
          </Spin>
        </Space>
      </Modal>
    </Space>
  );
}
