import { LinkOutlined } from '@ant-design/icons';
import {
  Alert,
  Button,
  Divider,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tabs,
  message,
} from 'antd';
import { useEffect, useState } from 'react';
import { useI18n } from '../i18n';
import {
  SINGBOX_FINGERPRINTS,
  SINGBOX_SS_METHODS,
  getSingboxOutboundProtocols,
  getSingboxTransports,
} from './constants';
import { parseShareLinkToSingboxOutbound } from './outboundLinkParser';
import type { SingboxOutbound } from './types';

export interface SingboxOutboundModalProps {
  open: boolean;
  mode: 'add' | 'edit';
  initialOutbound: SingboxOutbound | null;
  existingTags: string[];
  targetOptions: string[];
  onCancel: () => void;
  onSave: (outbound: SingboxOutbound) => void;
}

interface FormValues {
  tag: string;
  type: string;
  server?: string;
  server_port?: number;
  uuid?: string;
  flow?: string;
  password?: string;
  username?: string;
  method?: string;
  vmessSecurity?: string;
  alter_id?: number;
  congestion_control?: string;
  detour?: string;
  // Transport
  transportType?: string;
  transportPath?: string;
  transportHost?: string;
  grpcServiceName?: string;
  // TLS / REALITY
  tlsEnabled?: boolean;
  tlsServerName?: string;
  tlsInsecure?: boolean;
  tlsAlpn?: string[];
  utlsFingerprint?: string;
  realityEnabled?: boolean;
  realityPublicKey?: string;
  realityShortId?: string;
}

function extractForm(ob?: SingboxOutbound | null): FormValues {
  if (!ob) {
    return {
      tag: 'proxy-1',
      type: 'vless',
      server_port: 443,
      tlsEnabled: false,
      realityEnabled: false,
      transportType: '',
      utlsFingerprint: 'chrome',
    };
  }
  const tls = ob.tls || {};
  const reality = tls.reality || {};
  const transport = ob.transport || {};
  const wsHost = transport.headers?.Host || (Array.isArray(transport.host) ? transport.host.join(',') : transport.host);
  return {
    tag: ob.tag || '',
    type: ob.type || 'vless',
    server: ob.server,
    server_port: ob.server_port,
    uuid: ob.uuid,
    flow: ob.flow,
    password: ob.password,
    username: ob.username,
    method: ob.method,
    vmessSecurity: ob.security,
    alter_id: ob.alter_id,
    congestion_control: ob.congestion_control,
    detour: ob.detour,
    transportType: transport.type || '',
    transportPath: transport.path || '',
    transportHost: wsHost || '',
    grpcServiceName: transport.service_name || '',
    tlsEnabled: Boolean(tls.enabled),
    tlsServerName: tls.server_name || '',
    tlsInsecure: Boolean(tls.insecure),
    tlsAlpn: Array.isArray(tls.alpn) ? tls.alpn : [],
    utlsFingerprint: tls.utls?.fingerprint || '',
    realityEnabled: Boolean(reality.enabled),
    realityPublicKey: reality.public_key || '',
    realityShortId: reality.short_id || '',
  };
}

function buildOutboundFromForm(vals: FormValues, base?: SingboxOutbound | null): SingboxOutbound {
  const type = vals.type;
  const tag = vals.tag.trim();
  if (type === 'direct' || type === 'block') {
    const out: SingboxOutbound = { type, tag };
    if (vals.detour) out.detour = vals.detour;
    return out;
  }

  const out: SingboxOutbound = {
    ...(base && base.type === type ? JSON.parse(JSON.stringify(base)) : {}),
    type,
    tag,
  };

  if (vals.server?.trim()) out.server = vals.server.trim();
  else delete out.server;
  if (vals.server_port) out.server_port = vals.server_port;
  else delete out.server_port;
  if (vals.detour) out.detour = vals.detour;
  else delete out.detour;

  if (type === 'vless') {
    out.uuid = vals.uuid?.trim() || '';
    if (vals.flow?.trim()) out.flow = vals.flow.trim();
    else delete out.flow;
  } else if (type === 'vmess') {
    out.uuid = vals.uuid?.trim() || '';
    out.security = vals.vmessSecurity || 'auto';
    if (vals.alter_id !== undefined) out.alter_id = vals.alter_id;
  } else if (type === 'trojan' || type === 'hysteria2' || type === 'anytls') {
    out.password = vals.password || '';
  } else if (type === 'shadowsocks') {
    out.method = vals.method || '2022-blake3-aes-128-gcm';
    out.password = vals.password || '';
  } else if (type === 'tuic') {
    out.uuid = vals.uuid?.trim() || '';
    if (vals.password) out.password = vals.password;
    else delete out.password;
    out.congestion_control = vals.congestion_control || 'bbr';
  } else if (type === 'socks' || type === 'http') {
    if (type === 'socks') out.version ??= '5';
    if (vals.username?.trim()) out.username = vals.username.trim();
    else delete out.username;
    if (vals.password) out.password = vals.password;
    else delete out.password;
  }

  // Transport
  if (['vless', 'vmess', 'trojan'].includes(type) && vals.transportType) {
    if (vals.transportType === 'ws') {
      out.transport = {
        type: 'ws',
        path: vals.transportPath || '/',
        ...(vals.transportHost?.trim() ? { headers: { Host: vals.transportHost.trim() } } : {}),
      };
    } else if (vals.transportType === 'grpc') {
      out.transport = {
        type: 'grpc',
        service_name: vals.grpcServiceName?.trim() || '',
      };
    } else if (vals.transportType === 'httpupgrade') {
      out.transport = {
        type: 'httpupgrade',
        path: vals.transportPath || '/',
        ...(vals.transportHost?.trim() ? { host: vals.transportHost.trim() } : {}),
      };
    } else if (vals.transportType === 'http') {
      out.transport = {
        type: 'http',
        path: vals.transportPath || '/',
        ...(vals.transportHost?.trim()
          ? { host: vals.transportHost.split(',').map((s) => s.trim()).filter(Boolean) }
          : {}),
      };
    }
  } else {
    delete out.transport;
  }

  // TLS / REALITY
  if (type !== 'socks' && (vals.tlsEnabled || ['hysteria2', 'tuic', 'anytls'].includes(type))) {
    const tls: Record<string, any> = {
      enabled: true,
      ...(vals.tlsServerName?.trim() ? { server_name: vals.tlsServerName.trim() } : {}),
      ...(vals.tlsInsecure ? { insecure: true } : {}),
      ...(vals.tlsAlpn && vals.tlsAlpn.length > 0 ? { alpn: vals.tlsAlpn } : {}),
    };
    if (vals.utlsFingerprint) {
      tls.utls = { enabled: true, fingerprint: vals.utlsFingerprint };
    }
    if (vals.realityEnabled) {
      tls.reality = {
        enabled: true,
        public_key: vals.realityPublicKey?.trim() || '',
        ...(vals.realityShortId?.trim() ? { short_id: vals.realityShortId.trim() } : {}),
      };
      if (!tls.utls) tls.utls = { enabled: true, fingerprint: 'chrome' };
    }
    out.tls = tls;
  } else {
    delete out.tls;
  }

  return out;
}

export default function SingboxOutboundModal({
  open,
  mode,
  initialOutbound,
  existingTags,
  targetOptions,
  onCancel,
  onSave,
}: SingboxOutboundModalProps) {
  const { tx } = useI18n();
  const [form] = Form.useForm<FormValues>();
  const [activeTab, setActiveTab] = useState<'form' | 'json'>('form');
  const [jsonText, setJsonText] = useState('');
  const [linkInput, setLinkInput] = useState('');

  const outboundProtocols = getSingboxOutboundProtocols(tx);
  const transports = getSingboxTransports(tx);

  const type = Form.useWatch('type', form) || 'vless';
  const transportType = Form.useWatch('transportType', form) || '';
  const tlsEnabled = Form.useWatch('tlsEnabled', form);
  const realityEnabled = Form.useWatch('realityEnabled', form);

  useEffect(() => {
    if (!open) return;
    setActiveTab('form');
    setLinkInput('');
    const extracted = extractForm(initialOutbound);
    form.resetFields();
    form.setFieldsValue(extracted);
    setJsonText(
      JSON.stringify(initialOutbound ?? buildOutboundFromForm(extracted), null, 2),
    );
  }, [open, initialOutbound, form]);

  const handleParseLink = () => {
    try {
      const parsed = parseShareLinkToSingboxOutbound(linkInput);
      const extracted = extractForm(parsed);
      form.setFieldsValue(extracted);
      setJsonText(JSON.stringify(parsed, null, 2));
      message.success(tx(`已解析 ${parsed.type} 链接并填充表单`, `Parsed ${parsed.type} link and filled form`));
    } catch (err) {
      message.error(err instanceof Error ? err.message : tx('链接解析失败', 'Failed to parse link'));
    }
  };

  const handleTabChange = (next: string) => {
    if (next === 'json') {
      const current = buildOutboundFromForm(form.getFieldsValue(true), initialOutbound);
      setJsonText(JSON.stringify(current, null, 2));
      setActiveTab('json');
      return;
    }
    try {
      const parsed = JSON.parse(jsonText) as SingboxOutbound;
      form.setFieldsValue(extractForm(parsed));
      setActiveTab('form');
    } catch {
      message.error(tx('JSON 语法有误，无法切回表单', 'Invalid JSON syntax, cannot switch back to form'));
    }
  };

  const handleOk = async () => {
    if (activeTab === 'json') {
      try {
        const parsed = JSON.parse(jsonText) as SingboxOutbound;
        if (!parsed?.tag?.trim() || !parsed?.type?.trim()) {
          message.error(tx('出站 JSON 必须包含 tag 和 type', 'Outbound JSON must include tag and type'));
          return;
        }
        const originalTag = mode === 'edit' ? initialOutbound?.tag : undefined;
        if (parsed.tag !== originalTag && existingTags.includes(parsed.tag)) {
          message.error(tx(`标签 "${parsed.tag}" 已存在`, `Tag "${parsed.tag}" already exists`));
          return;
        }
        onSave(parsed);
      } catch {
        message.error(tx('JSON 语法有误', 'Invalid JSON syntax'));
      }
      return;
    }
    const vals = await form.validateFields();
    const originalTag = mode === 'edit' ? initialOutbound?.tag : undefined;
    const tag = vals.tag.trim();
    if (tag !== originalTag && existingTags.includes(tag)) {
      message.error(tx(`标签 "${tag}" 已存在`, `Tag "${tag}" already exists`));
      return;
    }
    onSave(buildOutboundFromForm(vals, initialOutbound));
  };

  const isServerBased = !['direct', 'block'].includes(type);
  const needsTls = tlsEnabled || ['hysteria2', 'tuic', 'anytls'].includes(type);

  return (
    <Modal
      open={open}
      title={
        mode === 'add'
          ? tx('添加 sing-box 出站', 'Add sing-box Outbound')
          : tx(`编辑出站: ${initialOutbound?.tag || ''}`, `Edit Outbound: ${initialOutbound?.tag || ''}`)
      }
      width={720}
      onCancel={onCancel}
      onOk={() => void handleOk()}
      okText={tx('保存出站', 'Save Outbound')}
      cancelText={tx('取消', 'Cancel')}
      destroyOnHidden
    >
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <Space.Compact style={{ width: '100%' }}>
          <Input
            prefix={<LinkOutlined />}
            placeholder={tx(
              '粘贴分享链接一键解析填充 (vless:// / vmess:// / trojan:// / ss:// / hy2:// / tuic:// / socks5:// / socks://)',
              'Paste share link to parse & fill (vless:// / vmess:// / trojan:// / ss:// / hy2:// / tuic:// / socks5:// / socks://)',
            )}
            value={linkInput}
            onChange={(e) => setLinkInput(e.target.value)}
          />
          <Button type="primary" ghost onClick={handleParseLink} disabled={!linkInput.trim()}>
            {tx('解析填充', 'Parse & Fill')}
          </Button>
        </Space.Compact>

        <Tabs
          activeKey={activeTab}
          onChange={handleTabChange}
          items={[
            {
              key: 'form',
              label: tx('可视化表单', 'Visual Form'),
              children: (
                <Form form={form} layout="vertical" size="small">
                  <div className="mcui-form-grid-2">
                    <Form.Item
                      name="tag"
                      label={tx('标签 (tag)', 'Tag (tag)')}
                      rules={[{ required: true, whitespace: true, message: tx('请输入唯一标签', 'Please enter a unique tag') }]}
                    >
                      <Input placeholder={tx('例如 proxy-hk', 'e.g. proxy-hk')} />
                    </Form.Item>
                    <Form.Item name="type" label={tx('协议类型 (type)', 'Protocol Type (type)')} rules={[{ required: true }]}>
                      <Select options={outboundProtocols} />
                    </Form.Item>
                  </div>

                  {isServerBased && (
                    <div className="mcui-form-grid-2">
                      <Form.Item
                        name="server"
                        label={tx('服务器地址 (server)', 'Server Address (server)')}
                        rules={[{ required: true, message: tx('请输入服务器地址', 'Please enter server address') }]}
                      >
                        <Input placeholder={tx('example.com 或 IP', 'example.com or IP')} />
                      </Form.Item>
                      <Form.Item
                        name="server_port"
                        label={tx('端口 (server_port)', 'Port (server_port)')}
                        rules={[{ required: true, message: tx('请输入端口', 'Please enter port') }]}
                      >
                        <InputNumber min={1} max={65535} style={{ width: '100%' }} />
                      </Form.Item>
                    </div>
                  )}

                  {(type === 'vless' || type === 'vmess' || type === 'tuic') && (
                    <div className="mcui-form-grid-2">
                      <Form.Item name="uuid" label="UUID" rules={[{ required: true, message: tx('请输入 UUID', 'Please enter UUID') }]}>
                        <Input className="mono" />
                      </Form.Item>
                      {type === 'vless' && (
                        <Form.Item name="flow" label={tx('Flow (可选)', 'Flow (optional)')}>
                          <Select
                            allowClear
                            options={[{ value: 'xtls-rprx-vision', label: 'xtls-rprx-vision' }]}
                          />
                        </Form.Item>
                      )}
                      {type === 'vmess' && (
                        <Form.Item name="vmessSecurity" label={tx('加密方式', 'Encryption')}>
                          <Select
                            options={['auto', 'aes-128-gcm', 'chacha20-poly1305', 'none', 'zero'].map((v) => ({
                              value: v,
                              label: v,
                            }))}
                          />
                        </Form.Item>
                      )}
                      {type === 'tuic' && (
                        <Form.Item name="congestion_control" label={tx('拥塞控制', 'Congestion Control')}>
                          <Select options={['bbr', 'cubic', 'new_reno'].map((v) => ({ value: v, label: v }))} />
                        </Form.Item>
                      )}
                    </div>
                  )}

                  {type === 'shadowsocks' && (
                    <div className="mcui-form-grid-2">
                      <Form.Item name="method" label={tx('加密方式 (method)', 'Method (method)')} rules={[{ required: true }]}>
                        <Select showSearch options={SINGBOX_SS_METHODS} />
                      </Form.Item>
                      <Form.Item name="password" label={tx('密码 (password)', 'Password (password)')} rules={[{ required: true }]}>
                        <Input.Password />
                      </Form.Item>
                    </div>
                  )}

                  {(type === 'trojan' || type === 'hysteria2' || type === 'anytls' || type === 'tuic') && (
                    <Form.Item
                      name="password"
                      label={tx('密码 (password)', 'Password (password)')}
                      rules={type === 'tuic' ? undefined : [{ required: true, message: tx('请输入密码', 'Please enter password') }]}
                    >
                      <Input.Password />
                    </Form.Item>
                  )}

                  {(type === 'socks' || type === 'http') && (
                    <div className="mcui-form-grid-2">
                      <Form.Item name="username" label={tx('用户名 (可选)', 'Username (optional)')}>
                        <Input />
                      </Form.Item>
                      <Form.Item name="password" label={tx('密码 (可选)', 'Password (optional)')}>
                        <Input.Password />
                      </Form.Item>
                    </div>
                  )}

                  {['vless', 'vmess', 'trojan'].includes(type) && (
                    <>
                      <Divider style={{ margin: '8px 0' }} />
                      <Form.Item name="transportType" label={tx('传输层 (transport)', 'Transport (transport)')}>
                        <Select options={transports} />
                      </Form.Item>
                      {(transportType === 'ws' || transportType === 'httpupgrade' || transportType === 'http') && (
                        <div className="mcui-form-grid-2">
                          <Form.Item name="transportPath" label={tx('路径 (path)', 'Path (path)')}>
                            <Input placeholder="/" />
                          </Form.Item>
                          <Form.Item name="transportHost" label={tx('Host / 伪装域名', 'Host / Spoof Domain')}>
                            <Input placeholder="example.com" />
                          </Form.Item>
                        </div>
                      )}
                      {transportType === 'grpc' && (
                        <Form.Item name="grpcServiceName" label="gRPC Service Name">
                          <Input placeholder="grpc" />
                        </Form.Item>
                      )}
                    </>
                  )}

                  {isServerBased && type !== 'socks' && (
                    <>
                      <Divider style={{ margin: '8px 0' }} />
                      <Space size={24} wrap style={{ marginBottom: 8 }}>
                        {!['hysteria2', 'tuic', 'anytls'].includes(type) && (
                          <Form.Item name="tlsEnabled" label={tx('启用 TLS', 'Enable TLS')} valuePropName="checked" style={{ marginBottom: 0 }}>
                            <Switch />
                          </Form.Item>
                        )}
                        {needsTls && type === 'vless' && (
                          <Form.Item name="realityEnabled" label={tx('启用 REALITY', 'Enable REALITY')} valuePropName="checked" style={{ marginBottom: 0 }}>
                            <Switch />
                          </Form.Item>
                        )}
                        {needsTls && (
                          <Form.Item name="tlsInsecure" label={tx('跳过证书验证 (insecure)', 'Skip Cert Verification (insecure)')} valuePropName="checked" style={{ marginBottom: 0 }}>
                            <Switch />
                          </Form.Item>
                        )}
                      </Space>

                      {needsTls && (
                        <div className="mcui-form-grid-2">
                          <Form.Item name="tlsServerName" label="SNI (server_name)">
                            <Input placeholder={tx('留空则使用服务器地址', 'Leave blank to use server address')} />
                          </Form.Item>
                          <Form.Item name="utlsFingerprint" label={tx('uTLS 指纹', 'uTLS Fingerprint')}>
                            <Select allowClear options={SINGBOX_FINGERPRINTS} />
                          </Form.Item>
                        </div>
                      )}

                      {needsTls && realityEnabled && type === 'vless' && (
                        <div className="mcui-form-grid-2">
                          <Form.Item
                            name="realityPublicKey"
                            label="REALITY Public Key"
                            rules={[{ required: true, message: tx('请输入 public_key', 'Please enter public_key') }]}
                          >
                            <Input className="mono" />
                          </Form.Item>
                          <Form.Item name="realityShortId" label="REALITY Short ID">
                            <Input className="mono" />
                          </Form.Item>
                        </div>
                      )}
                    </>
                  )}

                  <Divider style={{ margin: '8px 0' }} />
                  <Form.Item name="detour" label={tx('前置链式代理 (detour)', 'Upstream Chained Proxy (detour)')}>
                    <Select
                      allowClear
                      placeholder={tx('留空则直连目标服务器', 'Leave blank to connect directly')}
                      options={targetOptions
                        .filter((t) => t !== form.getFieldValue('tag'))
                        .map((t) => ({ value: t, label: t }))}
                    />
                  </Form.Item>
                </Form>
              ),
            },
            {
              key: 'json',
              label: tx('原始 JSON', 'Raw JSON'),
              children: (
                <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                  <Alert type="info" showIcon title={tx('可直接编辑 sing-box 出站 JSON 对象，保存时按 JSON 结构写入。', 'Directly edit the sing-box outbound JSON object; saved as JSON structure.')} />
                  <Input.TextArea
                    className="mono"
                    rows={16}
                    value={jsonText}
                    onChange={(e) => setJsonText(e.target.value)}
                    spellCheck={false}
                    style={{ fontSize: 12 }}
                  />
                </Space>
              ),
            },
          ]}
        />
      </Space>
    </Modal>
  );
}
