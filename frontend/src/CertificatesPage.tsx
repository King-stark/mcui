import { useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Collapse,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import { DeleteOutlined, PlusOutlined, ReloadOutlined, SafetyCertificateOutlined, SendOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest, type ManagedCertificate, type NodeItem } from './api';
import { useI18n, type TxFn } from './i18n';

interface Credential { id: string; name: string }
interface CredentialValues { name: string; token: string }

interface CreateValues {
  cloudflareCredentialId?: string;
  dnsNodeId?: number;
  dnsAddresses?: string[];
  domains: string;
  challenge: 'dns-01' | 'http-01';
  cloudflareToken?: string;
  directory: 'production' | 'staging';
  email?: string;
  nodeIds: number[];
}

function formatDate(epochMs: number, tx: TxFn): string {
  return epochMs ? new Date(epochMs).toLocaleString() : tx('尚未签发', 'Not issued');
}

function renderCertStatus(status: string, tx: TxFn): { label: string; color: string } {
  switch (status) {
    case 'active':
      return { label: tx('有效', 'Active'), color: 'success' };
    case 'error':
      return { label: tx('异常', 'Error'), color: 'error' };
    case 'issuing':
    case 'pending':
      return { label: tx('签发中', 'Issuing'), color: 'processing' };
    default:
      return { label: status || tx('未知', 'Unknown'), color: 'default' };
  }
}

export default function CertificatesPage() {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const focusedId = searchParams.get('certificateId');
  const [createOpen, setCreateOpen] = useState(false);
  const [deploying, setDeploying] = useState<ManagedCertificate | null>(null);
  const [deployNodeIds, setDeployNodeIds] = useState<number[]>([]);
  const [form] = Form.useForm<CreateValues>();
  const [credentialForm] = Form.useForm<CredentialValues>();
  const [credentialOpen, setCredentialOpen] = useState(false);
  const [editing, setEditing] = useState<Credential | null>(null);
  const [saving, setSaving] = useState(false);
  const credentialId = Form.useWatch('cloudflareCredentialId', form);
  const deployIds = Form.useWatch('nodeIds', form) ?? [];
  const dnsNodeId = Form.useWatch('dnsNodeId', form);
  const challenge = Form.useWatch('challenge', form) ?? 'dns-01';

  const { data: certificates = [], isLoading } = useQuery({
    queryKey: ['certificates'],
    queryFn: () => apiRequest<ManagedCertificate[]>('/api/certificates'),
    refetchInterval: 30_000,
  });
  const { data: nodes = [] } = useQuery({
    queryKey: ['nodes'],
    queryFn: () => apiRequest<NodeItem[]>('/api/nodes'),
  });
  const credentialPath = '/api/cloudflare-credentials';
  const { data: credentials = [], isError: credentialsFailed } = useQuery({
    queryKey: ['cloudflare-credentials'],
    queryFn: () => apiRequest<Credential[]>(credentialPath),
  });
  const refreshCredentials = () => qc.invalidateQueries({ queryKey: ['cloudflare-credentials'] });
  const saveCredential = async ({ name, token }: CredentialValues) => {
    setSaving(true);
    try {
      const item = await apiRequest<Credential>(editing ? `${credentialPath}/${editing.id}` : credentialPath, {
        method: editing ? 'PUT' : 'POST', body: JSON.stringify({ name, token }),
      });
      await refreshCredentials();
      if (createOpen) form.setFieldsValue({ cloudflareCredentialId: item.id, cloudflareToken: undefined });
      credentialForm.resetFields();
      setEditing(null);
      setCredentialOpen(false);
      message.success(tx('凭据已保存', 'Credential saved'));
    } catch (error) {
      message.error((error as Error).message);
    } finally { setSaving(false); }
  };
  const deleteCredential = useMutation({
    mutationFn: (id: string) => apiRequest<boolean>(`${credentialPath}/${id}`, { method: 'DELETE' }),
    onSuccess: (_, id) => {
      if (id === credentialId) form.setFieldValue('cloudflareCredentialId', undefined);
      refreshCredentials();
      message.success(tx('凭据已删除', 'Credential deleted'));
    },
    onError: (error: Error) => message.error(error.message),
  });
  const dnsNode = nodes.find((node) => node.id === dnsNodeId);
  const addressOptions = [dnsNode?.publicIpv4, dnsNode?.publicIpv6].flatMap((ip, index) =>
    ip ? [{ value: ip, label: `${index ? 'AAAA' : 'A'} → ${ip}` }] : [],
  );
  const nodeOptions = useMemo(
    () =>
      nodes.map((node) => ({
        value: node.id,
        label: `${node.name}${node.online ? tx(' · 在线', ' · Online') : tx(' · 离线', ' · Offline')}`,
      })),
    [nodes, tx],
  );

  const refresh = () => qc.invalidateQueries({ queryKey: ['certificates'] });
  const createMutation = useMutation({
    mutationFn: (values: CreateValues) =>
      apiRequest<ManagedCertificate>('/api/certificates', {
        method: 'POST',
        body: JSON.stringify({
          challenge: values.challenge, directory: values.directory, email: values.email, nodeIds: values.nodeIds,
          ...(values.challenge === 'dns-01' && {
            cloudflareCredentialId: values.cloudflareCredentialId,
            cloudflareToken: values.cloudflareCredentialId ? undefined : values.cloudflareToken,
            dnsNodeId: values.dnsNodeId,
            dnsAddresses: values.dnsNodeId ? values.dnsAddresses : undefined,
          }),
          domains: values.domains.split(/[\s,;]+/).map((domain) => domain.trim()).filter(Boolean),
        }),
      }),
    onSuccess: (item) => {
      setCreateOpen(false);
      form.resetFields();
      refresh();
      if (item.lastError) message.warning(`${tx('已签发，下发有异常', 'Issued with deployment warnings')}: ${item.lastError}`);
      else message.success(tx('证书已签发', 'Certificate issued'));
    },
    onError: (error: Error) => {
      refresh();
      message.error(error.message);
    },
  });
  const renewMutation = useMutation({
    mutationFn: (id: string) => apiRequest<ManagedCertificate>(`/api/certificates/${id}/renew`, { method: 'POST', body: '{}' }),
    onSuccess: () => {
      refresh();
      message.success(tx('证书续期并下发完成', 'Certificate renewed and deployed'));
    },
    onError: (error: Error) => {
      refresh();
      message.error(error.message);
    },
  });
  const deployMutation = useMutation({
    mutationFn: () =>
      apiRequest<ManagedCertificate>(`/api/certificates/${deploying?.id}/deploy`, {
        method: 'POST',
        body: JSON.stringify({ nodeIds: deployNodeIds }),
      }),
    onSuccess: () => {
      setDeploying(null);
      refresh();
      message.success(tx('证书已下发', 'Certificate deployed'));
    },
    onError: (error: Error) => {
      refresh();
      message.error(error.message);
    },
  });
  const deleteMutation = useMutation({
    mutationFn: (id: string) => apiRequest<boolean>(`/api/certificates/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      refresh();
      message.success(tx('证书记录已删除', 'Certificate deleted'));
    },
    onError: (error: Error) => message.error(error.message),
  });

  const columns = [
    {
      title: tx('域名 / IP', 'Domains / IPs'),
      dataIndex: 'domains',
      key: 'domains',
      width: 220,
      render: (domains: string[]) => (
        <Space orientation="vertical" size={2} style={{ maxWidth: 220 }}>
          {domains.map((domain) => (
            <Tooltip key={domain} title={domain}>
              <Typography.Text className="mono mcui-ellipsis" strong>
                {domain}
              </Typography.Text>
            </Tooltip>
          ))}
        </Space>
      ),
    },
    {
      title: tx('状态 / 到期时间', 'Status / Expiry'),
      key: 'status',
      width: 230,
      render: (_: unknown, item: ManagedCertificate) => {
        const st = renderCertStatus(item.status, tx);
        return (
          <Space orientation="vertical" size={2} style={{ maxWidth: 230 }}>
            <Space size={6} wrap={false}>
              <Tag color={st.color} style={{ marginInlineEnd: 0 }}>
                {st.label}
              </Tag>
              <Typography.Text type="secondary" className="mono mcui-nowrap" style={{ fontSize: 12 }}>
                {formatDate(item.notAfter, tx)}
              </Typography.Text>
            </Space>
            {item.lastError && (
              <Tooltip title={item.lastError}>
                <Typography.Text type="danger" className="mcui-ellipsis" style={{ fontSize: 12 }}>
                  {item.lastError}
                </Typography.Text>
              </Tooltip>
            )}
          </Space>
        );
      },
    },
    {
      title: tx('验证方式', 'Challenge'),
      dataIndex: 'challenge',
      key: 'challenge',
      width: 100,
      render: (value: string, item: ManagedCertificate) => (
        <Space orientation="vertical" size={2}>
          <Tag style={{ marginInlineEnd: 0 }}>{value.toUpperCase()}</Tag>
          {credentials.find((entry) => entry.id === item.cloudflareCredentialId)?.name}
        </Space>
      ),
    },
    {
      title: tx('已下发节点', 'Deployed Nodes'),
      key: 'nodes',
      width: 200,
      render: (_: unknown, item: ManagedCertificate) => {
        const paths = Object.keys(item.nodePaths ?? {});
        if (paths.length === 0) {
          return <Typography.Text type="secondary">{tx('尚未下发', 'Not deployed')}</Typography.Text>;
        }
        return (
          <Space size={[4, 4]} wrap>
            {paths.map((nodeId) => (
              <Tag key={nodeId} style={{ marginInlineEnd: 0 }}>
                {nodes.find((node) => String(node.id) === nodeId)?.name ?? `${tx('节点', 'Node')} ${nodeId}`}
              </Tag>
            ))}
          </Space>
        );
      },
    },
    {
      title: tx('操作', 'Actions'),
      key: 'actions',
      width: 215,
      fixed: 'right' as const,
      align: 'right' as const,
      render: (_: unknown, item: ManagedCertificate) => (
        <div className="mcui-table-actions" style={{ gap: 6 }}>
          <Button
            size="small"
            icon={<SendOutlined />}
            onClick={() => {
              setDeploying(item);
              setDeployNodeIds(item.nodeIds);
            }}
          >
            {tx('下发', 'Deploy')}
          </Button>
          <Button
            size="small"
            icon={<ReloadOutlined />}
            loading={renewMutation.isPending && renewMutation.variables === item.id}
            onClick={() => renewMutation.mutate(item.id)}
          >
            {tx('续期', 'Renew')}
          </Button>
          <Popconfirm
            title={tx('删除这张证书及 Master 上保存的密钥材料？', 'Delete this certificate and key material stored on Master?')}
            description={tx('节点已部署的文件不会自动删除。', 'Files already deployed on nodes will not be removed.')}
            onConfirm={() => deleteMutation.mutate(item.id)}
          >
            <Button
              size="small"
              danger
              icon={<DeleteOutlined />}
              loading={deleteMutation.isPending && deleteMutation.variables === item.id}
            >
              {tx('删除', 'Delete')}
            </Button>
          </Popconfirm>
        </div>
      ),
    },
  ];

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('ACME 证书管理', 'ACME Certificates')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx('集中签发、自动续期并通过加密隧道下发 TLS 证书至各代理节点', 'Issue, auto-renew, and deploy TLS certificates to nodes over encrypted tunnels')}
          </Typography.Text>
        </div>
        <div className="mcui-filter-bar">
          <Button onClick={() => setCredentialOpen(true)}>{tx('Cloudflare 凭据', 'Cloudflare credentials')}</Button>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => {
              setCreateOpen(true);
            }}
          >
            {tx('申请证书', 'Issue Certificate')}
          </Button>
        </div>
      </div>

      <Alert
        showIcon
        type="info"
        title={tx(
          '支持 Cloudflare DNS-01（含泛域名）与 HTTP-01（含公网 IPv4/IPv6 双栈短期 IP 证书）；域名到期前 30 天、IP 证书到期前 48 小时自动续期。',
          'Supports Cloudflare DNS-01 (wildcards) and HTTP-01 (domains & public dual-stack IPv4/IPv6 short-lived certs); auto-renews 30d / 48h before expiry.',
        )}
        description={
          <Collapse
            ghost
            size="small"
            style={{ marginInlineStart: -12 }}
            items={[
              {
                key: 'acme-help',
                label: (
                  <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                    {tx('查看 DNS-01 / HTTP-01 配置要求与反代说明', 'Show DNS-01 / HTTP-01 requirements & reverse-proxy notes')}
                  </Typography.Text>
                ),
                children: (
                  <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                    {tx(
                      'DNS-01 需 Cloudflare API Token（至少 Zone Read 与 DNS Edit）；HTTP-01 会自动向所选在线节点下发临时 80 端口挑战响应，若 80 端口已被反代占用请将 ',
                      'DNS-01 requires a Cloudflare API Token (Zone Read + DNS Edit); HTTP-01 serves temporary port-80 challenge responses on selected online nodes, or reverse-proxy ',
                    )}
                    <code>/.well-known/acme-challenge/</code>{' '}
                    {tx(
                      '转发至 Master。Let’s Encrypt shortlived IP 证书约 6 天有效。',
                      'to Master. Let’s Encrypt short-lived IP certs are valid for ~6 days.',
                    )}
                  </Typography.Text>
                ),
              },
            ]}
          />
        }
      />

      <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8}>
            <SafetyCertificateOutlined />
            <span>{tx('托管证书列表', 'Managed Certificates')}</span>
            <Tag>{tx(`${certificates.length} 张`, `${certificates.length}`)}</Tag>
          </Space>
        }
      >
        {focusedId && <Button size="small" type="link" onClick={() => setSearchParams({}, { replace: true })}>
          {tx('查看全部证书', 'Show all certificates')}
        </Button>}
        <Table
          rowKey="id"
          size="small"
          loading={isLoading}
          dataSource={focusedId ? certificates.filter((cert) => cert.id === focusedId) : certificates}
          columns={columns}
          pagination={{ pageSize: 12, hideOnSinglePage: true }}
          scroll={{ x: 960 }}
          locale={{ emptyText: focusedId ? tx('未找到该证书', 'Certificate not found') : tx('暂无托管证书，点击右上角「申请证书」开始签发', 'No certificates yet — click "Issue Certificate" to begin') }}
        />
      </Card>

      <Modal
        title={tx('申请 ACME 证书', 'Issue ACME Certificate')}
        open={createOpen}
        confirmLoading={createMutation.isPending}
        onCancel={() => { if (!createMutation.isPending) { form.resetFields(); setCreateOpen(false); } }}
        onOk={() => form.submit()}
        okText={tx('申请并下发', 'Issue & Deploy')}
        width={720}
      >
        <Form<CreateValues>
          form={form}
          layout="vertical"
          initialValues={{ challenge: 'dns-01', directory: 'production', nodeIds: [] }}
          disabled={createMutation.isPending}
          onFinish={(values) => createMutation.mutate(values)}
        >
          <Form.Item
            name="domains"
            label={challenge === 'http-01' ? tx('域名或公网 IP（支持双栈 IPv4 + IPv6）', 'Domains or Public IPs (Dual-Stack IPv4 + IPv6)') : tx('域名', 'Domains')}
            rules={[{ required: true, message: tx('至少填写一个域名或公网 IP', 'At least one domain or public IP is required') }]}
            extra={
              challenge === 'http-01'
                ? tx(
                    '可用空格、逗号或换行分隔；可同时填写公网 IPv4 和 IPv6 签发双栈短期 IP 证书（不支持泛域名与私网 IP）。',
                    'Space, comma, or newline separated; supports public IPv4 + IPv6 dual-stack short-lived certs (no wildcards or private IPs).',
                  )
                : tx('可用空格、逗号或换行分隔；DNS-01 支持 *.example.com。', 'Space, comma, or newline separated; DNS-01 supports *.example.com.')
            }
          >
            <Input.TextArea
              rows={3}
              placeholder={
                challenge === 'http-01'
                  ? tx('node.example.com\n或双栈 IP:\n203.0.113.10\n2001:db8::10', 'node.example.com\nor dual-stack IPs:\n203.0.113.10\n2001:db8::10')
                  : 'node.example.com\n*.example.com'
              }
            />
          </Form.Item>
          <div className="mcui-form-grid-2">
            <Form.Item name="challenge" label={tx('验证方式', 'Challenge')} rules={[{ required: true }]}>
              <Select options={[{ value: 'dns-01', label: 'DNS-01 · Cloudflare' }, { value: 'http-01', label: 'HTTP-01' }]} />
            </Form.Item>
            <Form.Item name="directory" label={tx('ACME 环境', 'ACME Directory')} rules={[{ required: true }]}>
              <Select
                options={[
                  { value: 'production', label: tx('Let’s Encrypt 生产环境', 'Let’s Encrypt Production') },
                  { value: 'staging', label: tx('Let’s Encrypt 测试环境', 'Let’s Encrypt Staging') },
                ]}
              />
            </Form.Item>
          </div>
          {challenge === 'dns-01' && (
            <>
              <Form.Item name="cloudflareCredentialId" preserve={false}
                label={tx('Cloudflare 凭据', 'Cloudflare credential')}
                extra={<Button type="link" size="small" onClick={() => setCredentialOpen(true)}>{tx('新增或管理凭据', 'Add or manage credentials')}</Button>}>
                <Select allowClear placeholder={tx('手动输入（仅此证书）', 'Manual token for this certificate only')}
                  options={credentials.map(({ id, name }) => ({ value: id, label: name }))} />
              </Form.Item>
              {!credentialId && (
                <Form.Item name="cloudflareToken" preserve={false} label="Cloudflare API Token"
                  rules={[{ required: true, whitespace: true }]}
                  extra={tx('此 Token 仅随本证书保存，用于续期。', 'Stored only with this certificate for renewals.')}>
                  <Input.Password autoComplete="new-password" />
                </Form.Item>
              )}
            </>
          )}
          <Form.Item name="email" label={tx('ACME 账户联系邮箱（可选）', 'ACME Account Email (optional)')}>
            <Input type="email" placeholder="admin@example.com" />
          </Form.Item>
          <Form.Item
            name="nodeIds"
            label={tx('下发到节点', 'Deploy to Nodes')}
            extra={tx('节点可离线；上线并下发后才可以在该节点入站里选择此证书。', 'Nodes may be offline; once online and deployed, this certificate becomes selectable in inbounds.')}
          >
            <Select mode="multiple" options={nodeOptions} onChange={(ids: number[]) => {
              if (dnsNodeId && !ids.includes(dnsNodeId)) form.setFieldsValue({ dnsNodeId: undefined, dnsAddresses: [] });
            }} placeholder={tx('选择需要部署证书的节点', 'Select nodes for deployment')} />
          </Form.Item>
          {challenge === 'dns-01' && (
            <>
              <Form.Item name="dnsNodeId" preserve={false} label={tx('快速解析（可选）', 'Quick DNS (optional)')}
                extra={tx('从下发节点中选择一个，留空则只做 TXT 验证。', 'Choose one deployment node, or leave empty for TXT validation only.')}>
                <Select allowClear placeholder={tx('不创建地址记录', 'Do not create address records')}
                  onChange={() => form.setFieldValue('dnsAddresses', [])}
                  options={nodes.filter((n) => deployIds.includes(n.id)).map((n) => ({
                    label: `${n.name} · ${[n.publicIpv4, n.publicIpv6].filter(Boolean).join(' / ') || tx('无公网 IP', 'No public IP')}`,
                    value: n.id, disabled: !n.enabled || !(n.publicIpv4 || n.publicIpv6),
                  }))} />
              </Form.Item>
              {dnsNodeId && (
                <>
                  <Form.Item name="dnsAddresses" preserve={false} rules={[{ required: true, type: 'array', min: 1,
                    message: tx('请选择节点公网 IP', 'Select a public IP') }]}>
                    <Checkbox.Group options={addressOptions} style={{ overflowWrap: 'anywhere' }} />
                  </Form.Item>
                  <Alert type="warning" showIcon title={tx('仅支持一个非泛域名，请核对公网 IP。', 'Verify the IPs. Use a single non-wildcard domain.')}
                    description={tx('先创建 DNS-only 记录，不覆盖冲突记录。测试环境也会写入真实 DNS；即使签发失败，已建记录仍会保留。', 'Creates DNS-only records first without overwriting conflicts. Even staging writes live DNS. Records persist if issuance fails.')} />
                </>
              )}
            </>
          )}
        </Form>
      </Modal>

      <Modal title={tx('Cloudflare 凭据', 'Cloudflare credentials')} open={credentialOpen}
        confirmLoading={saving} onOk={() => credentialForm.submit()}
        okText={editing ? tx('替换 Token', 'Replace token') : tx('新增凭据', 'Save credential')}
        onCancel={() => {
          if (saving) return;
          credentialForm.resetFields(); setEditing(null); setCredentialOpen(false);
        }}>
        <Space orientation="vertical" style={{ width: '100%', marginBottom: 16 }}>
          {credentialsFailed && <Alert type="error" title={tx('凭据列表加载失败', 'Failed to load credentials')} />}
          {credentials.map((entry) => {
            const count = certificates.filter((item) => item.cloudflareCredentialId === entry.id).length;
            return <Space key={entry.id} wrap style={{ overflowWrap: 'anywhere' }}>
              <strong>{entry.name}</strong><Tag>{tx(`${count} 张证书`, `${count} certificates`)}</Tag>
              <Button size="small" disabled={saving} onClick={() => {
                setEditing(entry); credentialForm.resetFields(); credentialForm.setFieldValue('name', entry.name);
              }}>{tx('更新', 'Rotate')}</Button>
              <Popconfirm title={tx('删除此凭据？', 'Delete this credential?')} onConfirm={() => deleteCredential.mutate(entry.id)}>
                <Button size="small" danger disabled={!!count || saving || !!editing}>{tx('删除', 'Delete')}</Button>
              </Popconfirm>
            </Space>;
          })}
          {editing && <Alert type="warning" title={tx(`将替换 ${editing.name} 的 Token，影响所有关联证书的续期。`, `Replacing ${editing.name} affects all associated renewals.`)} />}
        </Space>
        <Form form={credentialForm} layout="vertical" onFinish={saveCredential} disabled={saving}>
          <Form.Item name="name" label={tx('凭据名称', 'Credential name')} rules={[{ required: true, whitespace: true }]}>
            <Input maxLength={64} placeholder="example.com" />
          </Form.Item>
          <Form.Item name="token" label="Cloudflare API Token" rules={[{ required: true, whitespace: true }]}
            extra={tx('仅保存在主控受限文件中，不回显。请仅授权所需区域的 Zone Read 和 DNS Edit。', 'Stored in a restricted file on Master, never displayed. Grant Zone Read and DNS Edit only for the required zones.')}>
            <Input.Password autoComplete="new-password" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={`${tx('下发证书', 'Deploy Certificate')}: ${deploying?.domains.join(', ') ?? ''}`}
        open={Boolean(deploying)}
        confirmLoading={deployMutation.isPending}
        onCancel={() => setDeploying(null)}
        onOk={() => deployMutation.mutate()}
        okText={tx('下发到所选节点', 'Deploy to Selected Nodes')}
      >
        <Typography.Paragraph type="secondary" style={{ marginBottom: 8 }}>
          {tx('选择接收此证书的节点，下发后会自动重启该节点上正在运行的 Xray / sing-box 以加载最新证书。', 'Select nodes to receive this certificate; running Xray/sing-box cores on those nodes will restart to load it.')}
        </Typography.Paragraph>
        <Select
          mode="multiple"
          style={{ width: '100%' }}
          value={deployNodeIds}
          onChange={setDeployNodeIds}
          options={nodeOptions}
          placeholder={tx('选择目标节点', 'Select target nodes')}
        />
      </Modal>
    </Space>
  );
}
