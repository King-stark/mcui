import { Suspense, lazy, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Empty, Modal, Select, Skeleton, Space, Spin, Tag, Typography } from 'antd';
import { ClusterOutlined } from '@ant-design/icons';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { apiRequest, type CoreType, type NodeItem } from './api';
import { getCoreDescriptor, getInstalledCores } from './cores';
import { useI18n } from './i18n';

const XrayRoutingPage = lazy(() => import('./XrayRoutingPage'));
const SingboxRoutingPage = lazy(() => import('./SingboxRoutingPage'));

export type RoutingCoreType = 'xray' | 'sing-box';

export interface RoutingEditorProps {
  nodeId: number;
  nodes: NodeItem[];
  nodesLoading: boolean;
  selectors: ReactNode;
  onDirtyChange: (dirty: boolean) => void;
}

interface NodeSelectOption {
  value: number;
  label: string;
  searchText: string;
  online: boolean;
  host?: string;
  installedCores: CoreType[];
}

const SUPPORTED_CORES: RoutingCoreType[] = ['xray', 'sing-box'];
const ROUTING_SELECTION_STORAGE_KEY = 'mcui.routing.lastSelection';

interface StoredRoutingSelection {
  nodeId: number;
  core: RoutingCoreType;
}

function readStoredRoutingSelection(): Partial<StoredRoutingSelection> {
  try {
    const raw = window.localStorage.getItem(ROUTING_SELECTION_STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    const nodeId =
      typeof parsed.nodeId === 'number' && Number.isInteger(parsed.nodeId) && parsed.nodeId > 0
        ? parsed.nodeId
        : undefined;
    const core = parsed.core === 'xray' || parsed.core === 'sing-box' ? parsed.core : undefined;
    return { nodeId, core };
  } catch {
    return {};
  }
}

function writeStoredRoutingSelection(nodeId: number, core: RoutingCoreType) {
  if (nodeId <= 0) return;
  try {
    window.localStorage.setItem(ROUTING_SELECTION_STORAGE_KEY, JSON.stringify({ nodeId, core }));
  } catch {
    // ignore storage errors
  }
}

export default function RoutingPage({ onDirtyChange }: { onDirtyChange?: (dirty: boolean) => void } = {}) {
  const { tx } = useI18n();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [dirty, setDirty] = useState(false);
  const [storedSelection, setStoredSelection] = useState<Partial<StoredRoutingSelection>>(() =>
    readStoredRoutingSelection(),
  );

  useEffect(() => {
    onDirtyChange?.(dirty);
  }, [dirty, onDirtyChange]);

  useEffect(() => () => onDirtyChange?.(false), [onDirtyChange]);

  useEffect(() => {
    if (!dirty) return;
    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [dirty]);

  const { data: nodes = [], isLoading: nodesLoading } = useQuery({
    queryKey: ['nodes'],
    queryFn: () => apiRequest<NodeItem[]>('/api/nodes'),
  });

  const requestedNodeId = useMemo(() => {
    const raw = Number(params.get('node') || '0');
    return Number.isInteger(raw) && raw > 0 ? raw : 0;
  }, [params]);

  const selectedNodeId = useMemo(() => {
    if (requestedNodeId > 0 && nodes.some((n) => n.id === requestedNodeId)) {
      return requestedNodeId;
    }
    if (
      requestedNodeId === 0 &&
      storedSelection.nodeId &&
      nodes.some((n) => n.id === storedSelection.nodeId)
    ) {
      return storedSelection.nodeId;
    }
    const preferredNode = nodes.find((n) =>
      n.cores?.some((c) => (c.coreType === 'xray' || c.coreType === 'sing-box') && c.installed),
    );
    return preferredNode?.id ?? nodes[0]?.id ?? 0;
  }, [nodes, requestedNodeId, storedSelection.nodeId]);

  const selectedNode = useMemo(
    () => nodes.find((n) => n.id === selectedNodeId) ?? null,
    [nodes, selectedNodeId],
  );

  const coreParam = params.get('core');
  const selectedCore: RoutingCoreType = useMemo(() => {
    if (coreParam === 'sing-box' || coreParam === 'xray') {
      return coreParam;
    }
    if (
      storedSelection.core &&
      requestedNodeId === 0 &&
      selectedNodeId > 0 &&
      (selectedNodeId === storedSelection.nodeId ||
        selectedNode?.cores?.some((c) => c.coreType === storedSelection.core && c.installed))
    ) {
      return storedSelection.core;
    }
    const installed = selectedNode?.cores?.find(
      (c) => (c.coreType === 'xray' || c.coreType === 'sing-box') && c.installed,
    );
    return installed?.coreType === 'sing-box' ? 'sing-box' : 'xray';
  }, [coreParam, requestedNodeId, selectedNode, selectedNodeId, storedSelection.core, storedSelection.nodeId]);

  useEffect(() => {
    if (selectedNodeId > 0) {
      writeStoredRoutingSelection(selectedNodeId, selectedCore);
    }
  }, [selectedNodeId, selectedCore]);

  const handleSelectNode = (nextNodeId: number) => {
    if (!nextNodeId || nextNodeId === selectedNodeId) return;
    const applySwitch = () => {
      const targetNode = nodes.find((n) => n.id === nextNodeId);
      const hasCurrentCore = targetNode?.cores?.some(
        (c) => c.coreType === selectedCore && c.installed,
      );
      let nextCore: RoutingCoreType = selectedCore;
      if (!hasCurrentCore && targetNode) {
        const fallback = targetNode.cores?.find(
          (c) => (c.coreType === 'xray' || c.coreType === 'sing-box') && c.installed,
        );
        if (fallback && (fallback.coreType === 'xray' || fallback.coreType === 'sing-box')) {
          nextCore = fallback.coreType === 'sing-box' ? 'sing-box' : 'xray';
        }
      }

      setDirty(false);
      setStoredSelection({ nodeId: nextNodeId, core: nextCore });
      writeStoredRoutingSelection(nextNodeId, nextCore);
      const next = new URLSearchParams(params);
      next.set('node', String(nextNodeId));
      next.set('core', nextCore);
      setParams(next);
    };

    if (dirty) {
      Modal.confirm({
        title: tx('存在未保存的路由修改', 'Unsaved routing changes'),
        content: tx('切换节点将丢弃当前未保存的修改，是否继续？', 'Switching nodes will discard unsaved changes. Continue?'),
        okText: tx('放弃修改并切换', 'Discard & Switch'),
        cancelText: tx('继续编辑', 'Keep Editing'),
        okButtonProps: { danger: true },
        onOk: applySwitch,
      });
      return;
    }
    applySwitch();
  };

  const handleSelectCore = (nextCore: RoutingCoreType) => {
    if (nextCore === selectedCore) return;
    const applySwitch = () => {
      setDirty(false);
      if (selectedNodeId > 0) {
        setStoredSelection({ nodeId: selectedNodeId, core: nextCore });
        writeStoredRoutingSelection(selectedNodeId, nextCore);
      }
      const next = new URLSearchParams(params);
      if (selectedNodeId > 0) next.set('node', String(selectedNodeId));
      next.set('core', nextCore);
      setParams(next);
    };

    if (dirty) {
      Modal.confirm({
        title: tx('存在未保存的路由修改', 'Unsaved routing changes'),
        content: tx('切换内核将丢弃当前未保存的修改，是否继续？', 'Switching cores will discard unsaved changes. Continue?'),
        okText: tx('放弃修改并切换', 'Discard & Switch'),
        cancelText: tx('继续编辑', 'Keep Editing'),
        okButtonProps: { danger: true },
        onOk: applySwitch,
      });
      return;
    }
    applySwitch();
  };

  const nodeOptions: NodeSelectOption[] = useMemo(
    () =>
      nodes.map((n) => ({
        value: n.id,
        label: n.name,
        searchText: `${n.name} ${n.publicHost || ''} ${n.publicIpv4 || ''}`.toLowerCase(),
        online: n.online,
        host: n.publicHost || n.publicIpv4,
        installedCores: getInstalledCores(n).map((c) => c.coreType),
      })),
    [nodes],
  );

  const coreOptions = useMemo(
    () =>
      SUPPORTED_CORES.map((ct) => {
        const desc = getCoreDescriptor(ct, tx);
        const slot = selectedNode?.cores?.find((c) => c.coreType === ct);
        return {
          value: ct,
          label: slot?.installed
            ? `${desc.name} (${slot.installedVersion || tx('已安装', 'Installed')})`
            : `${desc.name} (${tx('未安装', 'Uninstalled')})`,
          installed: Boolean(slot?.installed),
          version: slot?.installedVersion || '',
          desc,
        };
      }),
    [selectedNode, tx],
  );

  const selectors = (
    <>
      <Select<number, NodeSelectOption>
        showSearch
        loading={nodesLoading}
        value={selectedNodeId || undefined}
        onChange={(v) => handleSelectNode(Number(v))}
        suffixIcon={<ClusterOutlined />}
        placeholder={tx('选择目标节点', 'Select target node')}
        style={{ minWidth: 220 }}
        filterOption={(input, option) =>
          (option?.searchText ?? '').includes(input.trim().toLowerCase())
        }
        options={nodeOptions}
        optionRender={(opt) => {
          const d = opt.data;
          return (
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
              <Space size={8} style={{ minWidth: 0 }}>
                <span className={`mcui-dot ${d.online ? 'mcui-dot-online' : 'mcui-dot-offline'}`} />
                <span style={{ fontWeight: 500 }}>{d.label}</span>
              </Space>
              <Space size={4}>
                {d.installedCores.length > 0 ? (
                  d.installedCores.map((ct) => {
                    const desc = getCoreDescriptor(ct, tx);
                    return (
                      <Tag key={ct} color={desc.tagColor} style={{ marginInlineEnd: 0 }}>
                        {desc.name}
                      </Tag>
                    );
                  })
                ) : (
                  <Tag style={{ marginInlineEnd: 0 }}>{tx('未装内核', 'No Core')}</Tag>
                )}
              </Space>
            </div>
          );
        }}
      />
      <Select
        value={selectedCore}
        onChange={(v) => handleSelectCore(v as RoutingCoreType)}
        style={{ minWidth: 170 }}
        options={coreOptions}
        optionRender={(opt) => {
          const d = opt.data;
          return (
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
              <Typography.Text strong={d.installed}>{d.desc.name}</Typography.Text>
              <Tag color={d.installed ? d.desc.tagColor : 'default'} style={{ marginInlineEnd: 0 }}>
                {d.installed ? d.version || tx('已安装', 'Installed') : tx('未安装', 'Uninstalled')}
              </Tag>
            </div>
          );
        }}
      />
    </>
  );

  if (nodesLoading && nodes.length === 0) {
    return (
      <Card className="mcui-card">
        <div style={{ textAlign: 'center', padding: 48 }}>
          <Spin />
        </div>
      </Card>
    );
  }

  if (!nodesLoading && nodes.length === 0) {
    return (
      <Card className="mcui-card">
        <Empty description={tx('暂无纳管节点，请先前往节点管理添加服务器', 'No managed nodes yet — add a node first')}>
          <Button type="primary" onClick={() => navigate('/nodes')}>
            {tx('前往节点管理', 'Go to Nodes')}
          </Button>
        </Empty>
      </Card>
    );
  }

  return (
    <Suspense
      fallback={
        <Card className="mcui-card" size="small">
          <Skeleton active paragraph={{ rows: 8 }} />
        </Card>
      }
    >
      {selectedCore === 'sing-box' ? (
        <SingboxRoutingPage
          key={`sing-box-${selectedNodeId}`}
          nodeId={selectedNodeId}
          nodes={nodes}
          nodesLoading={nodesLoading}
          selectors={selectors}
          onDirtyChange={setDirty}
        />
      ) : (
        <XrayRoutingPage
          key={`xray-${selectedNodeId}`}
          nodeId={selectedNodeId}
          nodes={nodes}
          nodesLoading={nodesLoading}
          selectors={selectors}
          onDirtyChange={setDirty}
        />
      )}
    </Suspense>
  );
}
