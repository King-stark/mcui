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
  Collapse,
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
  type NodeSingboxConfigView,
  type OutboundProbeResult,
  type ShareLinkItem,
  type SubscriptionBundle,
} from './api';
import type { RoutingEditorProps } from './RoutingPage';
import { tr, useI18n, type TxFn } from './i18n';
import { SINGBOX_PROTOCOL_COLOR } from './singbox/constants';
import SingboxDnsSection from './singbox/DnsSection';
import SingboxGroupsSection from './singbox/GroupsSection';
import {
  parseBatchSingboxLinks,
  parseShareLinkToSingboxOutbound,
} from './singbox/outboundLinkParser';
import SingboxOutboundModal from './singbox/OutboundModal';
import SingboxRoutingSection from './singbox/RoutingSection';
import {
  findTagReferences,
  getAllTargetTags,
  isGroupOutbound,
  makeUniqueTag,
  propagateTagRename,
  setDefaultOutboundTag,
  summarizeOutbound,
} from './singbox/templateHelpers';
import type {
  SingboxEndpoint,
  SingboxOutbound,
  SingboxRuleSet,
  SingboxTemplateState,
} from './singbox/types';

const { Text } = Typography;

type JsonSectionKey = 'all' | 'outbounds' | 'endpoints' | 'route' | 'ruleSet' | 'dns';

function getJsonSectionOptions(tx: TxFn): { value: JsonSectionKey; label: string }[] {
  return [
    { value: 'all', label: tx('完整配置模板 (All)', 'Full Config Template (All)') },
    { value: 'outbounds', label: tx('出站列表 (outbounds)', 'Outbounds (outbounds)') },
    { value: 'endpoints', label: tx('端点列表 (endpoints)', 'Endpoints (endpoints)') },
    { value: 'route', label: tx('路由规则 (route)', 'Route Rules (route)') },
    { value: 'ruleSet', label: tx('SRS 规则集 (ruleSet)', 'SRS Rule Sets (ruleSet)') },
    { value: 'dns', label: tx('DNS 配置 (dns)', 'DNS Config (dns)') },
  ];
}

function showSingboxSyncResult(result: ConfigSyncResult, okMsg: string, pendingPrefix: string) {
  if (result.syncStatus === 'pending') {
    const details = result.syncErrors?.join('; ');
    message.warning(`${pendingPrefix}${details ? `: ${details}` : ''}`, 8);
    return;
  }
  message.success(okMsg);
}

function templateFromConfig(cfg: NodeSingboxConfigView): SingboxTemplateState {
  const route = cfg.route && typeof cfg.route === 'object' && !Array.isArray(cfg.route)
    ? (cfg.route as SingboxTemplateState['route'])
    : { rules: [], final: 'direct' };
  const dns = cfg.dns && typeof cfg.dns === 'object' && !Array.isArray(cfg.dns)
    ? (cfg.dns as SingboxTemplateState['dns'])
    : { servers: [{ type: 'local', tag: 'local' }], final: 'local' };
  return {
    endpoints: Array.isArray(cfg.endpoints) ? (cfg.endpoints as SingboxEndpoint[]) : [],
    outbounds: Array.isArray(cfg.outbounds) ? (cfg.outbounds as SingboxOutbound[]) : [],
    route: {
      ...route,
      rules: Array.isArray(route.rules) ? route.rules : [],
    },
    dns: {
      ...dns,
      servers: Array.isArray(dns.servers) ? dns.servers : [],
    },
    ruleSet: Array.isArray(cfg.ruleSet) ? (cfg.ruleSet as SingboxRuleSet[]) : [],
  };
}

function serializeSection(t: SingboxTemplateState, key: JsonSectionKey): string {
  if (key === 'all') return JSON.stringify(t, null, 2);
  return JSON.stringify(t[key], null, 2);
}

function applySectionJson(
  t: SingboxTemplateState,
  key: JsonSectionKey,
  rawText: string,
): SingboxTemplateState {
  const isArrayKey = key === 'outbounds' || key === 'endpoints' || key === 'ruleSet';
  const parsed = JSON.parse(rawText || (isArrayKey ? '[]' : '{}'));

  if (key === 'all') {
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      throw new Error(tr('完整模板必须是 JSON 对象', 'Full template must be a JSON object'));
    }
    if (!Array.isArray(parsed.outbounds)) throw new Error(tr('模板必须包含 outbounds 数组', 'Template must contain an outbounds array'));
    if (!parsed.route || typeof parsed.route !== 'object' || Array.isArray(parsed.route)) {
      throw new Error(tr('模板必须包含 route 对象', 'Template must contain a route object'));
    }
    return {
      endpoints: Array.isArray(parsed.endpoints) ? parsed.endpoints : [],
      outbounds: parsed.outbounds,
      route: {
        ...parsed.route,
        rules: Array.isArray(parsed.route.rules) ? parsed.route.rules : [],
      },
      dns:
        parsed.dns && typeof parsed.dns === 'object' && !Array.isArray(parsed.dns)
          ? parsed.dns
          : { servers: [], final: '' },
      ruleSet: Array.isArray(parsed.ruleSet) ? parsed.ruleSet : [],
    };
  }

  const next = JSON.parse(JSON.stringify(t)) as SingboxTemplateState;
  if (isArrayKey) {
    if (!Array.isArray(parsed)) throw new Error(tr(`${key} 必须是 JSON 数组`, `${key} must be a JSON array`));
    next[key] = parsed;
    return next;
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error(tr(`${key} 必须是 JSON 对象`, `${key} must be a JSON object`));
  }
  next[key] = parsed;
  return next;
}

export default function SingboxRoutingPage({
  nodeId: selectedNodeId,
  nodes,
  selectors,
  onDirtyChange,
}: RoutingEditorProps) {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const jsonSectionOptions = useMemo(() => getJsonSectionOptions(tx), [tx]);

  const [viewMode, setViewMode] = useState<'visual' | 'json'>('visual');
  const [activeTab, setActiveTab] = useState<'outbounds' | 'routing' | 'groups' | 'dns'>('outbounds');
  const [template, setTemplate] = useState<SingboxTemplateState>({
    endpoints: [],
    outbounds: [],
    route: { rules: [], final: 'direct' },
    dns: { servers: [], final: 'local' },
    ruleSet: [],
  });
  const [dirty, setDirty] = useState(false);

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);

  // Advanced JSON
  const [jsonSection, setJsonSection] = useState<JsonSectionKey>('all');
  const [advancedJsonText, setAdvancedJsonText] = useState('');

  // Outbound modal
  const [outboundModalOpen, setOutboundModalOpen] = useState(false);
  const [outboundModalMode, setOutboundModalMode] = useState<'add' | 'edit'>('add');
  const [editingObIdx, setEditingObIdx] = useState<number | null>(null);

  // Batch share link import modal
  const [batchLinkOpen, setBatchLinkOpen] = useState(false);
  const [batchLinkText, setBatchLinkText] = useState('');
  const [batchDefaultDetour, setBatchDefaultDetour] = useState<string | undefined>(undefined);

  // Outbound JSON import modal
  const [jsonImportOpen, setJsonImportOpen] = useState(false);
  const [jsonImportMode, setJsonImportMode] = useState<'append' | 'replace'>('append');
  const [jsonImportText, setJsonImportText] = useState('');

  // Panel node inbound import modal
  const [nodeImportOpen, setNodeImportOpen] = useState(false);
  const [selectedImportClientId, setSelectedImportClientId] = useState<number | undefined>(undefined);
  const [selectedLinkKeys, setSelectedLinkKeys] = useState<string[]>([]);

  // Endpoints JSON modal
  const [endpointJsonOpen, setEndpointJsonOpen] = useState(false);
  const [endpointJsonText, setEndpointJsonText] = useState('[]');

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
          'Unsaved outbound changes exist; probing runs against the saved config. Save first to test your latest changes.',
        ),
      );
    }
    const targetTags = tags && tags.length > 0 ? tags : outbounds.map((o) => o.tag);
    setProbingTags((prev) => Array.from(new Set([...prev, ...targetTags])));
    try {
      const list = await apiRequest<OutboundProbeResult[]>(`/api/nodes/${selectedNodeId}/probe-outbounds`, {
        method: 'POST',
        body: JSON.stringify({ coreType: 'sing-box', tags: tags || [], mode: probeMode }),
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

  const selectedNodeSlot = useMemo(
    () => selectedNode?.cores?.find((c) => c.coreType === 'sing-box'),
    [selectedNode],
  );

  const nodeSingboxInbounds = useMemo(
    () => inbounds.filter((ib) => ib.nodeId === selectedNodeId && ib.coreType === 'sing-box'),
    [inbounds, selectedNodeId],
  );

  const inboundTagOptions = useMemo(
    () =>
      nodeSingboxInbounds.map((ib) => ({
        value: ib.tag,
        label: `${ib.tag} (${ib.protocol}:${ib.port}${ib.remark ? ` · ${ib.remark}` : ''})`,
      })),
    [nodeSingboxInbounds],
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
    queryKey: ['singbox-config', selectedNodeId],
    queryFn: () => apiRequest<NodeSingboxConfigView>(`/api/nodes/${selectedNodeId}/singbox-config`),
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

  const mutateTemplate = useCallback((mutator: (draft: SingboxTemplateState) => void) => {
    setTemplate((prev) => {
      const draft = JSON.parse(JSON.stringify(prev)) as SingboxTemplateState;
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
      const updated = applySectionJson(template, jsonSection, advancedJsonText);
      setTemplate(updated);
      setViewMode('visual');
    } catch (err) {
      message.error(err instanceof Error ? err.message : tx('JSON 语法无效，无法切换视图', 'Invalid JSON syntax, cannot switch view'));
    }
  };

  const handleJsonSectionChange = (nextSection: JsonSectionKey) => {
    try {
      const updated = applySectionJson(template, jsonSection, advancedJsonText);
      setTemplate(updated);
      setJsonSection(nextSection);
      setAdvancedJsonText(serializeSection(updated, nextSection));
    } catch (err) {
      message.error(
        err instanceof Error
          ? err.message
          : tx('当前编辑区的 JSON 语法无效，请先修正', 'Invalid JSON syntax in current editor, please fix it first'),
      );
    }
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      let payload = template;
      if (viewMode === 'json') {
        payload = applySectionJson(template, jsonSection, advancedJsonText);
        setTemplate(payload);
      }
      return apiRequest<NodeSingboxConfigView>(`/api/nodes/${selectedNodeId}/singbox-config`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
    },
    onSuccess: (res) => {
      qc.setQueryData(['singbox-config', selectedNodeId], res);
      qc.invalidateQueries({ queryKey: ['nodes'] });
      setDirty(false);
      showSingboxSyncResult(
        res,
        tx('sing-box 出站、路由与高级配置已保存并下发至节点', 'sing-box outbounds, routing and advanced config saved and synced to node'),
        tx('配置已保存到主控，但节点暂未生效', 'Config saved on panel, but node sync is pending'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const resetMutation = useMutation({
    mutationFn: () =>
      apiRequest<NodeSingboxConfigView>(`/api/nodes/${selectedNodeId}/singbox-config`, {
        method: 'DELETE',
      }),
    onSuccess: (res) => {
      qc.setQueryData(['singbox-config', selectedNodeId], res);
      qc.invalidateQueries({ queryKey: ['nodes'] });
      setDirty(false);
      showSingboxSyncResult(
        res,
        tx('已恢复 sing-box 默认出站与路由配置并同步', 'Restored default sing-box outbounds & routing config and synced'),
        tx('已恢复默认配置，但节点暂未生效', 'Default config restored, but node sync is pending'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const outbounds = template.outbounds || [];
  const rules = template.route?.rules || [];
  const groupCount = outbounds.filter(isGroupOutbound).length;
  const allTargetTags = useMemo(() => getAllTargetTags(template), [template]);
  const defaultOutboundTag = template.route?.final || outbounds[0]?.tag;

  const handleSaveOutbound = (nextOb: SingboxOutbound) => {
    const previousTag = editingObIdx === null ? undefined : template.outbounds[editingObIdx]?.tag;
    if (previousTag && previousTag !== nextOb.tag) {
      const refs = findTagReferences(template, previousTag, tx);
      if (
        refs.length &&
        !window.confirm(
          tx(
            `修改标签会影响以下引用，确认继续？\n${refs.join('\n')}`,
            `Renaming this tag will affect the following references. Continue?\n${refs.join('\n')}`,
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
        propagateTagRename(draft, prevTag, nextOb.tag);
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
    const { outbounds: parsed, errors } = parseBatchSingboxLinks(batchLinkText);
    if (parsed.length === 0) {
      message.error(errors[0] || tx('未能解析出有效出站配置', 'No valid outbounds could be parsed'));
      return;
    }
    mutateTemplate((draft) => {
      const usedTags = new Set(getAllTargetTags(draft));
      for (const item of parsed) {
        const cloned = JSON.parse(JSON.stringify(item)) as SingboxOutbound;
        cloned.tag = makeUniqueTag(cloned.tag, usedTags);
        usedTags.add(cloned.tag);
        if (batchDefaultDetour?.trim() && batchDefaultDetour.trim() !== cloned.tag) {
          cloned.detour = batchDefaultDetour.trim();
        }
        draft.outbounds.push(cloned);
      }
    });
    setBatchLinkOpen(false);
    setBatchLinkText('');
    setBatchDefaultDetour(undefined);
    if (errors.length > 0) {
      message.warning(
        tx(
          `已导入 ${parsed.length} 个出站；另有 ${errors.length} 行解析失败：${errors[0]}`,
          `Imported ${parsed.length} outbound(s); ${errors.length} line(s) failed: ${errors[0]}`,
        ),
        6,
      );
    } else {
      message.success(tx(`成功导入 ${parsed.length} 个出站节点`, `Imported ${parsed.length} outbound(s)`));
    }
  };

  const handleOutboundJsonImport = () => {
    try {
      const parsed = JSON.parse(jsonImportText);
      const list: SingboxOutbound[] = Array.isArray(parsed)
        ? parsed
        : parsed && typeof parsed === 'object'
          ? [parsed as SingboxOutbound]
          : [];
      if (list.length === 0) throw new Error(tx('请输入出站 JSON 对象或数组', 'Please enter an outbound JSON object or array'));
      for (const ob of list) {
        if (!ob?.tag || !ob?.type) throw new Error(tx('每个出站对象必须包含 tag 和 type', 'Each outbound object must include tag and type'));
      }
      mutateTemplate((draft) => {
        if (jsonImportMode === 'replace') {
          draft.outbounds = list;
          return;
        }
        const usedTags = new Set(getAllTargetTags(draft));
        for (const item of list) {
          const cloned = JSON.parse(JSON.stringify(item)) as SingboxOutbound;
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
      message.warning(tx('请至少勾选一条面板节点入站链接', 'Please select at least one panel node inbound link'));
      return;
    }
    const failures: string[] = [];
    const built: SingboxOutbound[] = [];
    for (const item of chosen) {
      try {
        const preferredTag = `${item.inboundRemark || item.protocol}-${item.nodeName}`;
        built.push(parseShareLinkToSingboxOutbound(item.link, preferredTag));
      } catch (err) {
        failures.push(
          `${item.inboundRemark || item.protocol}/${item.nodeName}: ${err instanceof Error ? err.message : tx('失败', 'Failed')}`,
        );
      }
    }
    if (built.length > 0) {
      mutateTemplate((draft) => {
        const used = new Set(getAllTargetTags(draft));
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
      message.success(tx(`已将 ${built.length} 个面板入站导入为当前节点出站`, `Imported ${built.length} panel inbound(s) as node outbounds`));
    }
  };

  const outboundColumns: ColumnsType<SingboxOutbound & { __idx: number }> = [
    {
      title: tx('顺序', 'Order'),
      width: 168,
      render: (_, row) => {
        const isDefault = row.tag === defaultOutboundTag;
        return (
          <div className="mcui-outbound-order">
            <Text type="secondary" className="mcui-outbound-order-idx">
              #{row.__idx + 1}
            </Text>
            <span className="mcui-outbound-order-default">
              {isDefault ? (
                <Tag color="gold" style={{ marginInlineEnd: 0 }}>
                  {tx('默认', 'Default')}
                </Tag>
              ) : (
                <Tooltip title={tx('设为默认出站 (route.final)', 'Set as default outbound (route.final)')}>
                  <Button
                    type="text"
                    size="small"
                    icon={<StarOutlined />}
                    onClick={() =>
                      mutateTemplate((draft) => {
                        setDefaultOutboundTag(draft, row.tag);
                      })
                    }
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
        );
      },
    },
    {
      title: tx('Tag 标识', 'Tag'),
      width: 190,
      render: (_, row) => (
        <Space orientation="vertical" size={2}>
          <Space size={4} wrap>
            <Text strong className="mono">
              {row.tag}
            </Text>
            {isGroupOutbound(row) && <Tag color="purple">{tx('出站组', 'Group')}</Tag>}
          </Space>
          {row.detour && (
            <Tag color="geekblue" style={{ width: 'fit-content' }}>
              via {row.detour}
            </Tag>
          )}
        </Space>
      ),
    },
    {
      title: tx('协议类型', 'Protocol'),
      width: 120,
      render: (_, row) => {
        const type = (row.type || '').toLowerCase();
        return <Tag color={SINGBOX_PROTOCOL_COLOR[type] || 'default'}>{type || '-'}</Tag>;
      },
    },
    {
      title: tx('参数与链路摘要', 'Params & Summary'),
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
      render: (_, row) => {
        const refs = findTagReferences(template, row.tag, tx);
        return (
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
                  const clone = JSON.parse(JSON.stringify(row)) as SingboxOutbound & { __idx?: number };
                  delete clone.__idx;
                  clone.tag = makeUniqueTag(`${clone.tag}-copy`, getAllTargetTags(draft));
                  draft.outbounds.splice(row.__idx + 1, 0, clone);
                })
              }
            >
              {tx('复制', 'Duplicate')}
            </Button>
            <Popconfirm
              title={tx(`确认删除出站 "${row.tag}"？`, `Delete outbound "${row.tag}"?`)}
              description={refs.length ? tx(`请先处理引用：${refs.join('、')}`, `Please resolve references first: ${refs.join(', ')}`) : undefined}
              okButtonProps={{ disabled: refs.length > 0 }}
              onConfirm={() => {
                mutateTemplate((draft) => {
                  draft.outbounds.splice(row.__idx, 1);
                });
              }}
            >
              <Button type="link" size="small" danger icon={<DeleteOutlined />} />
            </Popconfirm>
          </div>
        );
      },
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
            {tx('sing-box 路由与出站编排', 'sing-box Routing & Outbounds')}
          </Typography.Title>
          <Text type="secondary" style={{ fontSize: 13 }}>
            {tx(
              '支持分享链接秒转出站、链式代理 (detour)、SRS 规则集分流、出站组测速与内置 DNS',
              'Supports share link conversion, chained proxies (detour), SRS rule-set routing, outbound group probing, and built-in DNS',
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
                  content: tx('当前存在未保存的修改，重新加载将丢弃这些修改。', 'You have unsaved changes. Reloading will discard them.'),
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
              '确认恢复为 sing-box 默认出站与路由配置（将清空自定义出站/规则/SRS/DNS）？',
              'Restore default sing-box outbounds & routing config (clears custom outbounds/rules/SRS/DNS)?',
            )}
            onConfirm={() => resetMutation.mutate()}
            disabled={!selectedNodeId || configData?.isDefault}
          >
            <Button disabled={!selectedNodeId || configData?.isDefault} loading={resetMutation.isPending}>
              {tx('恢复默认', 'Reset to Default')}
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
                  '当前有未保存的 sing-box 路由 / 出站修改，请记得保存并下发至节点',
                  'You have unsaved sing-box routing/outbound changes. Remember to save and sync to the node.',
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
          {selectedNode && (!selectedNode.online || !selectedNodeSlot?.installed) && (
            <Alert
              type="warning"
              showIcon
              title={
                !selectedNodeSlot?.installed
                  ? tx(
                      `节点 "${selectedNode.name}" 尚未安装 sing-box 内核，配置将保存在主控，待安装启动 sing-box 后自动下发。`,
                      `Node "${selectedNode.name}" does not have sing-box installed yet. Config will be saved on the panel and synced once sing-box is installed and started.`,
                    )
                  : tx(
                      `节点 "${selectedNode.name}" 当前离线，保存的配置将在节点恢复在线后自动同步。`,
                      `Node "${selectedNode.name}" is currently offline. Saved config will sync automatically once it comes online.`,
                    )
              }
            />
          )}

          {configData?.syncStatus === 'pending' && (
            <Alert
              type="warning"
              showIcon
              title={tx('最近一次下发存在待同步异常', 'Pending sync errors from the last push')}
              description={configData.syncErrors?.join('; ')}
            />
          )}

          {configData?.isDefault && (
            <Alert
              type="info"
              showIcon
              title={tx(
                '当前节点使用系统默认出站路由模板（默认拦截 BT 与私有 IP，其余直连）。任意修改并保存后将持久化至该节点。',
                'This node uses the default system routing template (blocks BT and private IPs; direct for everything else). Any saved changes will persist for this node.',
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
                            {tx('添加出站 (支持分享链接转 JSON)', 'Add Outbound (Share Link to JSON)')}
                          </Button>
                          <Button
                            icon={<LinkOutlined />}
                            onClick={() => {
                              setBatchLinkText('');
                              setBatchDefaultDetour(undefined);
                              setBatchLinkOpen(true);
                            }}
                          >
                            {tx('批量链接 / 订阅导入', 'Batch Links / Sub Import')}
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
                            {tx('导入出站 JSON', 'Import Outbound JSON')}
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
                          locale={{ emptyText: <Empty description={tx('暂无出站节点，请添加或导入', 'No outbounds configured; add or import one')} /> }}
                        />

                        <Collapse
                          size="small"
                          items={[
                            {
                              key: 'endpoints',
                              label: tx(`WireGuard 端点 (endpoints · ${template.endpoints.length})`, `WireGuard Endpoints (endpoints · ${template.endpoints.length})`),
                              extra: (
                                <Button
                                  size="small"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    setEndpointJsonText(JSON.stringify(template.endpoints, null, 2));
                                    setEndpointJsonOpen(true);
                                  }}
                                >
                                  {tx('编辑 Endpoints JSON', 'Edit Endpoints JSON')}
                                </Button>
                              ),
                              children:
                                template.endpoints.length === 0 ? (
                                  <Text type="secondary" style={{ fontSize: 12 }}>
                                    {tx(
                                      '暂无端点。可用于配置 WireGuard (如 WARP) 端点，其 tag 可直接作为路由目标或 detour 上游。',
                                      'No endpoints configured. Can be used for WireGuard (e.g. WARP) endpoints whose tags act as routing targets or detour upstreams.',
                                    )}
                                  </Text>
                                ) : (
                                  <Space wrap>
                                    {template.endpoints.map((ep, i) => (
                                      <Tag key={`${ep.tag}-${i}`} color="orange" className="mono">
                                        {ep.tag} ({ep.type})
                                      </Tag>
                                    ))}
                                  </Space>
                                ),
                            },
                          ]}
                        />
                      </Space>
                    ),
                  },
                  {
                    key: 'routing',
                    label: tx(`路由与 SRS 规则集 (${rules.length})`, `Routing & SRS (${rules.length})`),
                    children: (
                      <SingboxRoutingSection
                        template={template}
                        mutateTemplate={mutateTemplate}
                        inboundTagOptions={inboundTagOptions}
                        clientEmailOptions={clientEmailOptions}
                      />
                    ),
                  },
                  {
                    key: 'groups',
                    label: tx(`出站组与测速 (${groupCount})`, `Groups & Probing (${groupCount})`),
                    children: (
                      <SingboxGroupsSection template={template} mutateTemplate={mutateTemplate} />
                    ),
                  },
                  {
                    key: 'dns',
                    label: tx(`DNS 配置 (${template.dns.servers?.length || 0})`, `DNS (${template.dns.servers?.length || 0})`),
                    children: (
                      <SingboxDnsSection template={template} mutateTemplate={mutateTemplate} />
                    ),
                  },
                ]}
              />
            </Card>
          ) : (
            <Card className="mcui-card">
              <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                <Space style={{ justifyContent: 'space-between', width: '100%' }} wrap>
                  <Space wrap>
                    <Text strong>{tx('编辑区块：', 'Edit Section:')}</Text>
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
                    '提示：保存时将由节点 sing-box 内核进行配置预检；rule_set 请在 ruleSet 字段维护，下发时会自动注入 route.rule_set。',
                    'Tip: On save, the node sing-box core validates the config. Maintain rule_set in the ruleSet field; it will be auto-injected into route.rule_set on sync.',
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
                  spellCheck={false}
                  style={{ fontSize: 12 }}
                />
              </Space>
            </Card>
          )}
        </Space>
      </Spin>

      {/* Outbound Modal */}
      <SingboxOutboundModal
        open={outboundModalOpen}
        mode={outboundModalMode}
        initialOutbound={editingObIdx !== null ? outbounds[editingObIdx] : null}
        existingTags={allTargetTags}
        targetOptions={allTargetTags}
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
        okText={tx('批量解析并导入', 'Parse & Import All')}
        cancelText={tx('取消', 'Cancel')}
      >
        <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            title={tx(
              '支持一行一个节点链接（vless:// / vmess:// / trojan:// / ss:// / hy2:// / tuic:// / socks5:// / socks:// / http://），或直接粘贴整段 Base64 订阅内容。',
              'Supports one node link per line (vless:// / vmess:// / trojan:// / ss:// / hy2:// / tuic:// / socks5:// / socks:// / http://), or paste a Base64 subscription payload.',
            )}
          />
          <div>
            <Text>{tx('可选：统一绑定前置代理链 (detour)', 'Optional: Bind unified upstream detour (detour)')}</Text>
            <Select
              allowClear
              style={{ width: '100%', marginTop: 4 }}
              value={batchDefaultDetour}
              onChange={(v) => setBatchDefaultDetour(v)}
              placeholder={tx('留空则直连目标节点', 'Leave blank to connect directly')}
              options={allTargetTags.map((t) => ({ value: t, label: t }))}
            />
          </div>
          <Input.TextArea
            className="mono"
            rows={10}
            value={batchLinkText}
            onChange={(e) => setBatchLinkText(e.target.value)}
            placeholder={tx('粘贴多行分享链接或 Base64 订阅文本...', 'Paste multi-line share links or Base64 subscription text...')}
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
            <Radio.Button value="append">{tx('追加到现有出站', 'Append to Existing')}</Radio.Button>
            <Radio.Button value="replace">{tx('替换全部出站列表', 'Replace All Outbounds')}</Radio.Button>
          </Radio.Group>
          <Input.TextArea
            className="mono"
            rows={12}
            value={jsonImportText}
            onChange={(e) => setJsonImportText(e.target.value)}
            placeholder={tx(
              '粘贴单个出站 JSON 对象 { "tag": "...", "type": "..." } 或对象数组',
              'Paste a single outbound JSON object { "tag": "...", "type": "..." } or an array of objects',
            )}
            style={{ fontSize: 12 }}
          />
        </Space>
      </Modal>

      {/* Panel Node Inbound Import Modal */}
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
              '选择任意客户端以读取其在面板纳管节点上的连接凭据，并一键转换为当前节点的 sing-box 上游出站。',
              'Select a client to read its connection credentials on managed panel nodes and convert them into sing-box upstream outbounds for this node.',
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
                      <div key={`${item.nodeId}-${item.inboundId}-${idx}`} className="mcui-sub-card">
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

      {/* Endpoints JSON Modal */}
      <Modal
        open={endpointJsonOpen}
        title={tx('编辑 Endpoints JSON', 'Edit Endpoints JSON')}
        width={640}
        onCancel={() => setEndpointJsonOpen(false)}
        onOk={() => {
          try {
            const parsed = JSON.parse(endpointJsonText);
            if (!Array.isArray(parsed)) throw new Error(tx('endpoints 必须是 JSON 数组', 'endpoints must be a JSON array'));
            for (const ep of parsed) {
              if (!ep?.tag || !ep?.type) throw new Error(tx('每个 endpoint 必须包含 tag 和 type', 'Each endpoint must include tag and type'));
            }
            mutateTemplate((draft) => {
              draft.endpoints = parsed;
            });
            setEndpointJsonOpen(false);
            message.success(tx('已更新 endpoints', 'Updated endpoints'));
          } catch (err) {
            message.error(err instanceof Error ? err.message : tx('JSON 格式有误', 'Invalid JSON format'));
          }
        }}
        okText={tx('保存', 'Save')}
        cancelText={tx('取消', 'Cancel')}
      >
        <Input.TextArea
          className="mono"
          rows={14}
          value={endpointJsonText}
          onChange={(e) => setEndpointJsonText(e.target.value)}
          spellCheck={false}
          style={{ fontSize: 12 }}
        />
      </Modal>
    </Space>
  );
}
