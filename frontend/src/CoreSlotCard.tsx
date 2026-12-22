import { useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Input,
  Popconfirm,
  Progress,
  Select,
  Space,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import {
  ApartmentOutlined,
  BranchesOutlined,
  CaretRightOutlined,
  CloudDownloadOutlined,
  CodeOutlined,
  PoweroffOutlined,
  ReloadOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest, type CoreType, type NodeCore } from './api';
import { CoreSlotEmblem } from './CoreWidgets';
import { getCoreDescriptor, getCoreDisplayState } from './cores';
import { useI18n } from './i18n';

interface CoreSlotCardProps {
  nodeId: number;
  nodeOnline: boolean;
  slot: NodeCore;
  onOpenLogs: (coreType: CoreType) => void;
  onOpenInbounds: (coreType: CoreType) => void;
  onOpenRouting?: () => void;
  onOpenSingboxRouting?: () => void;
}

export default function CoreSlotCard({
  nodeId,
  nodeOnline,
  slot,
  onOpenLogs,
  onOpenInbounds,
  onOpenRouting,
  onOpenSingboxRouting,
}: CoreSlotCardProps) {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const meta = getCoreDescriptor(slot.coreType, tx);
  const stateMeta = getCoreDisplayState(slot, tx);
  const [selectedVer, setSelectedVer] = useState<string>('');
  const [customRepository, setCustomRepository] = useState('');
  const [customAsset, setCustomAsset] = useState('');
  const [customSHA256, setCustomSHA256] = useState('');
  const [singboxSource, setSingboxSource] = useState<'default' | 'official' | 'custom'>('default');
  const versionsURL = `/api/cores/${encodeURIComponent(slot.coreType)}/versions${slot.coreType === 'sing-box' && singboxSource === 'official' ? '?source=official' : ''}`;

  const {
    data: versions = [],
    isFetching: loadingVers,
    isError: versionsError,
  } = useQuery({
    queryKey: ['core-versions', slot.coreType, singboxSource],
    queryFn: () => apiRequest<string[]>(versionsURL),
    staleTime: 300_000,
    retry: 1,
  });

  const refreshVersions = async () => {
    try {
      const fresh = await apiRequest<string[]>(`${versionsURL}${versionsURL.includes('?') ? '&' : '?'}refresh=1`);
      qc.setQueryData(['core-versions', slot.coreType, singboxSource], fresh);
      message.success(tx(`${meta.name} 版本列表已刷新`, `${meta.name} version list refreshed`));
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx(`刷新 ${meta.name} 版本失败`, `Failed to refresh ${meta.name} versions`));
    }
  };

  const installMutation = useMutation({
    mutationFn: (values: { version: string }) =>
      apiRequest(`/api/nodes/${nodeId}/cores/install`, {
        method: 'POST',
        body: JSON.stringify({
          coreType: slot.coreType,
          version: values.version,
          ...(slot.coreType === 'sing-box' && (singboxSource === 'official' || (singboxSource === 'custom' && customRepository.trim()))
            ? {
                customRepository: singboxSource === 'official' ? 'SagerNet/sing-box' : customRepository.trim(),
                ...(singboxSource === 'custom' && customAsset.trim() ? { customAsset: customAsset.trim() } : {}),
                ...(singboxSource === 'custom' && customSHA256.trim() ? { customSha256: customSHA256.trim() } : {}),
              }
            : {}),
        }),
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['nodes'] });
      message.success(tx(`已向 Agent 下发 ${meta.name} 安装指令`, `Dispatched ${meta.name} install command to Agent`));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const actionMutation = useMutation({
    mutationFn: (action: 'start' | 'stop' | 'restart') =>
      apiRequest(`/api/nodes/${nodeId}/cores/action`, {
        method: 'POST',
        body: JSON.stringify({ coreType: slot.coreType, action }),
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['nodes'] });
      message.success(tx(`${meta.name} 操作成功`, `${meta.name} action succeeded`));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const uninstallMutation = useMutation({
    mutationFn: () =>
      apiRequest(`/api/nodes/${nodeId}/cores/uninstall`, {
        method: 'POST',
        body: JSON.stringify({ coreType: slot.coreType }),
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['nodes'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      message.success(tx(`${meta.name} 内核已卸载`, `${meta.name} core uninstalled`));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const targetVersion = selectedVer || versions[0] || '';

  return (
    <Card
      className={`mcui-core-slot-card${slot.installed ? '' : ' mcui-core-slot-card--idle'}`}
      size="small"
      title={
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
          <CoreSlotEmblem coreType={slot.coreType} size={30} />
          <div style={{ lineHeight: 1.25, minWidth: 0, flex: 1 }}>
            <Space size={6} wrap>
              <Typography.Text strong className="mcui-nowrap">
                {meta.fullName}
              </Typography.Text>
              {slot.installed && slot.installedVersion && (
                <Tag className="mono" style={{ marginInlineEnd: 0 }}>
                  {slot.installedVersion}
                </Tag>
              )}
              {slot.coreType === 'sing-box' && slot.v2rayApi && (
                <Tag color="green" style={{ marginInlineEnd: 0 }}>
                  {tx('按用户统计', 'Per-user Stats')}
                </Tag>
              )}
              <Tag color={stateMeta.tagColor} className="mcui-core-pill" style={{ marginInlineEnd: 0 }}>
                <span className={`mcui-dot mcui-dot-sm ${stateMeta.dotClass}`} />
                <span>{slot.state === 'installing' ? `${tx('安装中', 'Installing')} ${slot.progressPct}%` : stateMeta.label}</span>
              </Tag>
            </Space>
            <Tooltip title={meta.description}>
              <Typography.Text type="secondary" className="mcui-ellipsis" style={{ fontSize: 11.5, display: 'block', marginTop: 2 }}>
                {meta.description}
              </Typography.Text>
            </Tooltip>
          </div>
        </div>
      }
      extra={
        slot.installed && (
          <Space size={4} wrap>
            <Button size="small" icon={<ApartmentOutlined />} onClick={() => onOpenInbounds(slot.coreType)}>
              {tx('入站', 'Inbounds')}
            </Button>
            {slot.coreType === 'xray' && onOpenRouting && (
              <Button size="small" icon={<BranchesOutlined />} onClick={onOpenRouting}>
                {tx('路由', 'Routing')}
              </Button>
            )}
            {slot.coreType === 'sing-box' && onOpenSingboxRouting && (
              <Button size="small" icon={<BranchesOutlined />} onClick={onOpenSingboxRouting}>
                {tx('路由', 'Routing')}
              </Button>
            )}
            <Button size="small" icon={<CodeOutlined />} onClick={() => onOpenLogs(slot.coreType)}>
              {tx('日志', 'Logs')}
            </Button>
          </Space>
        )
      }
    >
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        {slot.errorMsg && <Alert type="error" showIcon title={slot.errorMsg} />}

        {stateMeta.awaitingConfig && stateMeta.hint && (
          <Alert
            type="info"
            showIcon
            title={tx(`${meta.fullName} 已安装，当前未启动`, `${meta.fullName} installed, awaiting start`)}
            description={stateMeta.hint}
            action={
              <Button size="small" type="primary" ghost onClick={() => onOpenInbounds(slot.coreType)}>
                {tx('去添加入站', 'Add Inbound')}
              </Button>
            }
          />
        )}

        {slot.state === 'installing' && (
          <div>
            <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
              {tx(`正在下载并校验 ${meta.fullName} 二进制...`, `Downloading & verifying ${meta.fullName} binary...`)}
            </Typography.Text>
            <Progress percent={slot.progressPct || 15} status="active" size="small" style={{ marginTop: 4 }} />
          </div>
        )}

        {slot.coreType === 'tsubasa' && (
          <Alert
            type="info"
            showIcon
            title={tx('Tsubasa 需要节点支持 TUN', 'Tsubasa requires TUN support on the node')}
            description={tx(
              '请确保 Agent 可访问 /dev/net/tun 并有网络管理权限。每个节点只能配置一个 Tsubasa 入站。310 系列与旧版协议不兼容，升级时请同步更新客户端。',
              'The Agent needs access to /dev/net/tun and network administration privileges. Only one Tsubasa inbound is allowed per node. The 310 series is incompatible with earlier versions. Upgrade clients and server together.',
            )}
          />
        )}

        {slot.coreType === 'sing-box' && (
          <Space orientation="vertical" size={4} style={{ width: '100%' }}>
            <Select
              value={singboxSource}
              onChange={(value) => {
                setSingboxSource(value);
                setSelectedVer('');
              }}
              options={[
                { value: 'default', label: tx('默认源（支持用户流量统计）', 'Default Source (Per-user stats)') },
                { value: 'official', label: tx('官方源', 'Official Release') },
                { value: 'custom', label: tx('自定义 GitHub 仓库', 'Custom GitHub Repo') },
              ]}
            />
            {singboxSource === 'official' && (
              <Alert
                type="warning"
                showIcon
                title={tx(
                  '官方版仅能粗略统计入站流量，无法按用户准确计量或执行流量配额',
                  'Official build only tracks inbound-level traffic and cannot enforce per-user quotas.',
                )}
              />
            )}
            {singboxSource !== 'custom' && versionsError && (
              <Alert
                type="warning"
                showIcon
                title={tx('无法获取所选安装源的版本列表', 'Failed to fetch version list for selected source')}
                description={tx('请检查该仓库是否已发布二进制包，或选择其他安装源。', 'Check whether releases exist or try another source.')}
              />
            )}
            {singboxSource === 'custom' && (
              <Space wrap style={{ width: '100%' }}>
                <Input
                  style={{ minWidth: 220, flex: 1 }}
                  placeholder={tx('仓库 owner/repo', 'Repository owner/repo')}
                  value={customRepository}
                  onChange={(event) => setCustomRepository(event.target.value)}
                />
                <Input
                  style={{ minWidth: 220, flex: 1 }}
                  placeholder={tx('自定义包名，可留空使用标准包名', 'Custom asset name (optional)')}
                  value={customAsset}
                  onChange={(event) => setCustomAsset(event.target.value)}
                />
                <Input
                  style={{ minWidth: 260, flex: 1 }}
                  placeholder={tx('SHA-256，可留空使用 GitHub 发布摘要', 'SHA-256 (required for allowlisted custom repos)')}
                  value={customSHA256}
                  onChange={(event) => setCustomSHA256(event.target.value)}
                />
              </Space>
            )}
          </Space>
        )}

        <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
          {slot.coreType === 'sing-box' && singboxSource === 'custom' ? (
            <Input
              style={{ minWidth: 190, flex: '1 1 200px' }}
              placeholder={tx('输入仓库的版本标签', 'Enter release version tag')}
              value={selectedVer}
              onChange={(event) => setSelectedVer(event.target.value)}
            />
          ) : (
            <Select
              style={{ minWidth: 190, flex: '1 1 200px' }}
              loading={loadingVers}
              placeholder={tx(`选择 ${meta.name} 版本 (默认最新)`, `Select ${meta.name} version (latest by default)`)}
              value={targetVersion || undefined}
              onChange={setSelectedVer}
              options={versions.map((v) => ({ label: v, value: v }))}
            />
          )}
          <Tooltip title={tx(`刷新 ${meta.name} 版本目录`, `Refresh ${meta.name} versions`)}>
            <Button icon={<SyncOutlined spin={loadingVers} />} onClick={refreshVersions} />
          </Tooltip>
          <Button
            type="primary"
            icon={<CloudDownloadOutlined />}
            disabled={!nodeOnline || slot.state === 'installing' || (slot.coreType === 'sing-box' && singboxSource === 'custom' && (!customRepository.trim() || !selectedVer.trim()))}
            loading={installMutation.isPending}
            onClick={() => installMutation.mutate({ version: targetVersion || 'latest' })}
          >
            {slot.installed ? tx('切换 / 升级', 'Switch / Upgrade') : tx(`安装 ${meta.name}`, `Install ${meta.name}`)}
          </Button>
        </div>

        {slot.installed && (
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              flexWrap: 'wrap',
              gap: 8,
              paddingTop: 10,
              borderTop: '1px solid var(--mcui-border)',
            }}
          >
            <Space size={6} wrap>
              {slot.state !== 'running' && (
                <Tooltip title={stateMeta.awaitingConfig ? stateMeta.hint : undefined}>
                  <Button
                    size="small"
                    type="primary"
                    ghost
                    icon={<CaretRightOutlined />}
                    disabled={!nodeOnline || slot.state === 'installing' || stateMeta.awaitingConfig}
                    loading={actionMutation.isPending}
                    onClick={() => actionMutation.mutate('start')}
                  >
                    {tx('启动', 'Start')}
                  </Button>
                </Tooltip>
              )}
              <Tooltip title={stateMeta.awaitingConfig ? stateMeta.hint : undefined}>
                <Button
                  size="small"
                  icon={<ReloadOutlined />}
                  disabled={!nodeOnline || slot.state === 'installing' || stateMeta.awaitingConfig}
                  loading={actionMutation.isPending}
                  onClick={() => actionMutation.mutate('restart')}
                >
                  {tx('重启', 'Restart')}
                </Button>
              </Tooltip>
              {slot.state === 'running' && (
                <Button
                  size="small"
                  icon={<PoweroffOutlined />}
                  disabled={!nodeOnline}
                  loading={actionMutation.isPending}
                  onClick={() => actionMutation.mutate('stop')}
                >
                  {tx('停止', 'Stop')}
                </Button>
              )}
            </Space>
            <Popconfirm
              title={tx(`确认卸载该节点上的 ${meta.fullName} 内核？(需先清空该内核下的入站)`, `Uninstall ${meta.fullName} on this node? (Remove its inbounds first)`)}
              onConfirm={() => uninstallMutation.mutate()}
            >
              <Button
                size="small"
                danger
                disabled={!nodeOnline || slot.state === 'installing'}
                loading={uninstallMutation.isPending}
              >
                {tx('卸载内核', 'Uninstall')}
              </Button>
            </Popconfirm>
          </div>
        )}
      </Space>
    </Card>
  );
}
