import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Descriptions,
  Divider,
  Form,
  Input,
  InputNumber,
  Modal,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
  message,
} from 'antd';
import {
  AuditOutlined,
  BellOutlined,
  CloudUploadOutlined,
  DownloadOutlined,
  ImportOutlined,
  LockOutlined,
  ReloadOutlined,
  SafetyOutlined,
  SendOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { QRCodeSVG } from 'qrcode.react';
import dayjs from 'dayjs';
import {
  apiDownload,
  apiRequest,
  apiUpload,
  getBasePath,
  type AuditLogItem,
  type BackupSettings,
  type Import3xUIReport,
  type NodeItem,
  type NotificationSettings,
  type RestoreReport,
  type SecuritySettings,
  type SubAccessLogItem,
  type User,
} from './api';
import { useI18n } from './i18n';

export function SecuritySettingsPanel({ user, onUserRefresh }: { user: User; onUserRefresh: () => void }) {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const [secForm] = Form.useForm<SecuritySettings>();
  const [totpSetup, setTotpSetup] = useState<{ secret: string; uri: string } | null>(null);
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);
  const [totpForm] = Form.useForm();
  const [disableForm] = Form.useForm();

  const { data: securitySettings, isLoading } = useQuery({
    queryKey: ['security-settings'],
    queryFn: () => apiRequest<SecuritySettings>('/api/settings/security'),
  });
  const undetected = tx('未检测到，暂不追加', 'not detected, skipped');

  useEffect(() => {
    if (securitySettings) {
      secForm.setFieldsValue(securitySettings);
    }
  }, [securitySettings, secForm]);

  const saveSecurityMutation = useMutation({
    mutationFn: (values: SecuritySettings) =>
      apiRequest<SecuritySettings>('/api/settings/security', {
        method: 'PUT',
        body: JSON.stringify(values),
      }),
    onSuccess: (saved) => {
      qc.setQueryData(['security-settings'], saved);
      secForm.setFieldsValue(saved);
      const nextBase = saved.panelBasePath || '';
      if (!saved.panelBasePathLocked && nextBase !== getBasePath()) {
        message.success(tx('面板安全路径已更新，正在跳转至新入口...', 'Panel base path updated, redirecting...'));
        window.setTimeout(() => {
          window.location.assign(`${nextBase}/settings`);
        }, 400);
        return;
      }
      message.success(tx('安全与订阅配置已保存', 'Security & subscription settings saved'));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const setupTotpMutation = useMutation({
    mutationFn: () => apiRequest<{ secret: string; uri: string }>('/api/auth/totp/setup', { method: 'POST' }),
    onSuccess: (data) => {
      setTotpSetup(data);
      totpForm.resetFields();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const enableTotpMutation = useMutation({
    mutationFn: (v: { currentPassword: string; code: string }) =>
      apiRequest<{ recoveryCodes?: string[] }>('/api/auth/totp/enable', {
        method: 'POST',
        body: JSON.stringify({ ...v, secret: totpSetup?.secret }),
      }),
    onSuccess: (res) => {
      setTotpSetup(null);
      if (Array.isArray(res?.recoveryCodes) && res.recoveryCodes.length > 0) {
        setRecoveryCodes(res.recoveryCodes);
      }
      message.success(tx('2FA 两步验证已开启', '2FA enabled'));
      onUserRefresh();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const disableTotpMutation = useMutation({
    mutationFn: (v: { currentPassword: string; code: string }) =>
      apiRequest('/api/auth/totp/disable', {
        method: 'POST',
        body: JSON.stringify(v),
      }),
    onSuccess: () => {
      setRecoveryCodes(null);
      disableForm.resetFields();
      message.success(tx('2FA 两步验证已关闭', '2FA disabled'));
      onUserRefresh();
    },
    onError: (e: Error) => message.error(e.message),
  });

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8}>
            <SafetyOutlined />
            <span>{tx('两步验证 (2FA / TOTP)', 'Two-Factor Authentication (2FA / TOTP)')}</span>
            {user.totpEnabled ? <Tag color="success">{tx('已开启', 'Enabled')}</Tag> : <Tag>{tx('未开启', 'Disabled')}</Tag>}
          </Space>
        }
      >
        {!user.totpEnabled ? (
          <Space orientation="vertical" size={12} style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              {tx(
                '开启后，管理员登录除密码外还需提供身份验证器（Google Authenticator / Bitwarden / 1Password 等）生成的 6 位动态码。',
                'When enabled, login requires a 6-digit TOTP code from your authenticator app in addition to your password.',
              )}
            </Typography.Text>
            {!totpSetup ? (
              <div>
                <Button type="primary" loading={setupTotpMutation.isPending} onClick={() => setupTotpMutation.mutate()}>
                  {tx('生成 2FA 密钥与二维码', 'Generate 2FA Secret & QR Code')}
                </Button>
              </div>
            ) : (
              <Space orientation="vertical" size={14} style={{ width: '100%' }}>
                <div style={{ display: 'flex', gap: 20, alignItems: 'center', flexWrap: 'wrap' }}>
                  <div style={{ padding: 10, background: '#fff', borderRadius: 10, border: '1px solid var(--mcui-border)' }}>
                    <QRCodeSVG value={totpSetup.uri} size={140} />
                  </div>
                  <div style={{ flex: 1, minWidth: 220 }}>
                    <Typography.Text strong>{tx('手动输入密钥 (Base32)：', 'Manual Entry Key (Base32):')}</Typography.Text>
                    <div className="code-box mono" style={{ marginTop: 6 }}>
                      {totpSetup.secret}
                    </div>
                  </div>
                </div>
                <Form form={totpForm} layout="vertical" onFinish={(v) => enableTotpMutation.mutate(v)}>
                  <div className="mcui-form-grid-2">
                    <Form.Item name="currentPassword" label={tx('当前管理员密码', 'Current Admin Password')} rules={[{ required: true }]}>
                      <Input.Password />
                    </Form.Item>
                    <Form.Item name="code" label={tx('6 位动态验证码', '6-digit TOTP Code')} rules={[{ required: true }]}>
                      <Input maxLength={6} placeholder="123456" />
                    </Form.Item>
                  </div>
                  <Space>
                    <Button type="primary" htmlType="submit" loading={enableTotpMutation.isPending}>
                      {tx('验证并开启 2FA', 'Verify & Enable 2FA')}
                    </Button>
                    <Button onClick={() => setTotpSetup(null)}>{tx('取消', 'Cancel')}</Button>
                  </Space>
                </Form>
              </Space>
            )}
          </Space>
        ) : (
          <Space orientation="vertical" size={12} style={{ width: '100%' }}>
            {recoveryCodes && recoveryCodes.length > 0 && (
              <Alert
                type="warning"
                showIcon
                closable
                onClose={() => setRecoveryCodes(null)}
                title={tx('请立即妥善保存以下一次性恢复码（仅展示一次）', 'Save these one-time recovery codes now (shown once)')}
                description={
                  <div className="code-box mono" style={{ marginTop: 8, whiteSpace: 'pre-wrap' }}>
                    {recoveryCodes.join('\n')}
                  </div>
                }
              />
            )}
            <Form form={disableForm} layout="vertical" onFinish={(v) => disableTotpMutation.mutate(v)}>
              <Alert
                type="success"
                showIcon
                style={{ marginBottom: 12 }}
                title={tx('当前账号已受 TOTP 两步验证保护。如需关闭，请验证密码与动态码或恢复码。', 'TOTP 2FA is active on your account. Enter password and TOTP or recovery code to disable.')}
              />
              <div className="mcui-form-grid-2">
                <Form.Item name="currentPassword" label={tx('当前管理员密码', 'Current Admin Password')} rules={[{ required: true }]}>
                  <Input.Password />
                </Form.Item>
                <Form.Item name="code" label={tx('6 位动态码 / 恢复码', '6-digit TOTP / Recovery Code')} rules={[{ required: true }]}>
                  <Input maxLength={32} placeholder="123456" />
                </Form.Item>
              </div>
              <Button danger htmlType="submit" loading={disableTotpMutation.isPending}>
                {tx('关闭 2FA', 'Disable 2FA')}
              </Button>
            </Form>
          </Space>
        )}
      </Card>

      <Card
        className="mcui-card"
        size="small"
        loading={isLoading}
        title={
          <Space size={8}>
            <LockOutlined />
            <span>{tx('面板安全路径与独立订阅防护', 'Panel Base Path & Subscription Protection')}</span>
          </Space>
        }
      >
        <Form form={secForm} layout="vertical" onFinish={(v) => saveSecurityMutation.mutate(v)}>
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 14 }}
            title={tx(
              '自定义面板安全路径（如 /panel-9a3f）生效后，未携带该前缀访问面板入口将返回 404；Agent 隧道与订阅端点不受影响。订阅子路径默认 /sub，无论是否配置独立订阅域名均会沿用该子路径。如需物理隔离端口，可在启动主控时传入 -sub-addr :2096。',
              'Once a custom panel base path (e.g. /panel-9a3f) is set, requests without that prefix return 404 while Agent tunnels and subscription paths keep working. Default sub path is /sub. Pass -sub-addr :2096 to isolate subscription traffic on a separate port.',
            )}
          />
          <div className="mcui-form-grid-2">
            <Form.Item
              name="panelBasePath"
              label={tx('面板自定义安全路径 (Base Path，留空为根路径 /)', 'Custom Panel Base Path (blank for /)')}
              extra={
                securitySettings?.panelBasePathLocked
                  ? tx(
                      '当前由主控启动参数 -base-path / MCUI_BASE_PATH 锁定，如需修改请调整启动参数后重启。',
                      'Locked by -base-path / MCUI_BASE_PATH startup flag; update flags and restart to change.',
                    )
                  : undefined
              }
            >
              <Input className="mono" placeholder="/panel-secret" disabled={!!securitySettings?.panelBasePathLocked} />
            </Form.Item>
            <Form.Item
              name="subPath"
              label={tx('订阅子路径 (Sub Path，默认 /sub)', 'Subscription Sub Path (default /sub)')}
              extra={
                securitySettings?.subPathLocked
                  ? tx(
                      '当前由主控启动参数 -sub-path / MCUI_SUB_PATH 锁定，如需修改请调整启动参数后重启。',
                      'Locked by -sub-path / MCUI_SUB_PATH startup flag; update flags and restart to change.',
                    )
                  : tx(
                      '无论使用当前面板域名还是独立订阅域名，均使用此子路径（如 /sub 或 /s/feed）。',
                      'Used on both the panel domain and any dedicated subscription domain (e.g. /sub or /s/feed).',
                    )
              }
            >
              <Input className="mono" placeholder="/sub" disabled={!!securitySettings?.subPathLocked} />
            </Form.Item>
          </div>
          <Form.Item name="subBaseUrl" label={tx('独立订阅域名 / 入口地址 (留空则使用当前面板域名)', 'Dedicated Subscription Base URL (optional)')}>
            <Input className="mono" placeholder="https://sub.example.com:2096" />
          </Form.Item>
          <div className="mcui-form-grid-2">
            <Form.Item name="subRateLimitPerMin" label={tx('订阅访问限流 (次/分钟，0 为不限)', 'Subscription Rate Limit (req/min, 0 = unlimited)')}>
              <InputNumber min={0} max={10000} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="subLogEnabled" label={tx('记录订阅访问日志', 'Log Subscription Access')} valuePropName="checked">
              <Switch />
            </Form.Item>
          </div>
          {securitySettings?.dockerProxyMode && (
            <Form.Item
              name="dockerProxyMode"
              label={tx('将 Docker 网络加入受信任代理', 'Add Docker Network to Trusted Proxies')}
              extra={tx(
                '默认不追加，保留启动时配置的代理。仅当网关来源都是可信反代时才加入网关。加入网段会信任其中所有主机的转发头，影响 IP 审计和限流，仅用于隔离的可信网络。',
                'Off by default. Startup proxy entries are preserved. Add the gateway only if all traffic from it is proxied by trusted hosts. Adding the subnet trusts every host for IP logging and rate limits. Use only on an isolated, trusted network.',
              )}
            >
              <Select
                options={[
                  { value: 'none', label: tx('否', 'No') },
                  { value: 'gateway', label: `${tx('加入网关', 'Add gateway')} (${securitySettings.dockerGateway || undetected})` },
                  { value: 'subnet', label: `${tx('加入网段', 'Add subnet')} (${securitySettings.dockerSubnet || undetected})` },
                ]}
              />
            </Form.Item>
          )}
          <Button type="primary" htmlType="submit" loading={saveSecurityMutation.isPending}>
            {tx('保存安全设置', 'Save Security Settings')}
          </Button>
        </Form>
      </Card>
    </Space>
  );
}

export function NotificationSettingsPanel() {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const [form] = Form.useForm<NotificationSettings>();

  const { data: settings, isLoading } = useQuery({
    queryKey: ['notification-settings'],
    queryFn: () => apiRequest<NotificationSettings>('/api/settings/notifications'),
  });

  useEffect(() => {
    if (settings) {
      form.setFieldsValue(settings);
    }
  }, [settings, form]);

  const saveMutation = useMutation({
    mutationFn: (values: NotificationSettings) =>
      apiRequest<NotificationSettings>('/api/settings/notifications', {
        method: 'PUT',
        body: JSON.stringify(values),
      }),
    onSuccess: (saved) => {
      qc.setQueryData(['notification-settings'], saved);
      message.success(tx('告警通知与 Bot 设置已保存', 'Notification & Bot settings saved'));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const testMutation = useMutation({
    mutationFn: () => apiRequest('/api/settings/notifications/test', { method: 'POST' }),
    onSuccess: () => message.success(tx('测试通知已发送，请查收', 'Test notification dispatched')),
    onError: (e: Error) => message.error(e.message),
  });

  return (
    <Card
      className="mcui-card"
      size="small"
      loading={isLoading}
      title={
        <Space size={8}>
          <BellOutlined />
          <span>{tx('统一告警通知与 Telegram Bot 运维', 'Alert Notifications & Telegram Bot Ops')}</span>
        </Space>
      }
      extra={
        <Button size="small" icon={<SendOutlined />} loading={testMutation.isPending} onClick={() => testMutation.mutate()}>
          {tx('发送测试告警', 'Send Test Alert')}
        </Button>
      }
    >
      <Form form={form} layout="vertical" onFinish={(v) => saveMutation.mutate(v)}>
        <Typography.Text strong>{tx('告警事件开关', 'Alert Events')}</Typography.Text>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 18, marginTop: 8, marginBottom: 14 }}>
          <Form.Item name="onNodeOffline" label={tx('节点离线 / 恢复', 'Node Offline / Online')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="onCoreCrash" label={tx('内核异常退出', 'Core Crash')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="onNodeRenewal" label={tx('服务器续费', 'Server renewal')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="onNodeQuota" label={tx('服务器月流量 80%/100%', 'Server monthly usage 80%/100%')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="onClientQuota" label={tx('客户端 80%/100% 流量', 'Client 80%/100% Quota')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="onCertExpiry" label={tx('证书临期 / 续期失败', 'Cert Expiry / Renewal')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="onLoginAlert" label={tx('异常登录 / 新 IP 登录', 'Login / New IP Alert')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="onRealityWatch" label={tx('REALITY 目标切换', 'REALITY Watch Switch')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
        </div>
        <div className="mcui-form-grid-2" style={{ marginBottom: 4 }}>
          <Form.Item
            name="nodeOfflineGraceSec"
            label={tx('节点离线冷静期（秒）', 'Node Offline Grace Period (sec)')}
            extra={tx(
              '仅当节点在该时长内持续处于离线状态才发送离线告警（默认 60 秒，0 表示立即告警，最大 3600 秒）。',
              'Send offline alerts only after the node remains offline for this duration (default 60s, 0 for immediate, max 3600s).',
            )}
          >
            <InputNumber min={0} max={3600} precision={0} style={{ width: '100%' }} />
          </Form.Item>
        </div>

        <Divider style={{ margin: '12px 0' }} />
        <Space size={16} align="center" style={{ marginBottom: 8 }}>
          <Typography.Text strong>{tx('Telegram Bot 通道', 'Telegram Bot Channel')}</Typography.Text>
          <Form.Item name="telegramEnabled" valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch checkedChildren={tx('告警开', 'Alerts On')} unCheckedChildren={tx('告警关', 'Alerts Off')} />
          </Form.Item>
          <Form.Item name="telegramBotOps" valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch checkedChildren={tx('交互命令开', 'Bot Ops On')} unCheckedChildren={tx('交互命令关', 'Bot Ops Off')} />
          </Form.Item>
        </Space>
        <Typography.Text type="secondary" style={{ display: 'block', fontSize: 12, marginBottom: 10 }}>
          {tx(
            '告警推送将发送至下方通知 Chat ID；开启交互命令后，群组内必须配置授权用户 ID (Allowed User IDs) 才可执行 /status、/traffic、/restart、/renew、/sub。',
            'Alerts go to the Notification Chat IDs below. When Bot Ops is enabled, group chats require Allowed User IDs to run /status, /traffic, /restart, /renew, and /sub.',
          )}
        </Typography.Text>
        <div className="mcui-form-grid-2">
          <Form.Item name="telegramBotToken" label="Bot Token">
            <Input.Password placeholder="123456:ABC-DEF..." />
          </Form.Item>
          <Form.Item name="telegramChatIds" label={tx('通知 Chat ID (多个用逗号分隔)', 'Notification Chat IDs (comma-separated)')}>
            <Input className="mono" placeholder="123456789,-1001234567890" />
          </Form.Item>
          <Form.Item
            name="telegramAllowedUserIds"
            label={tx('Bot 运维授权用户 ID (多个用逗号分隔)', 'Bot Ops Allowed User IDs (comma-separated)')}
          >
            <Input className="mono" placeholder="123456789,987654321" />
          </Form.Item>
        </div>

        <Divider style={{ margin: '12px 0' }} />
        <Space size={16} align="center" style={{ marginBottom: 8 }}>
          <Typography.Text strong>{tx('Webhook 通道', 'Webhook Channel')}</Typography.Text>
          <Form.Item name="webhookEnabled" valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
        </Space>
        <div className="mcui-form-grid-2">
          <Form.Item name="webhookUrl" label="Webhook URL">
            <Input placeholder="https://hooks.example.com/mcui" />
          </Form.Item>
          <Form.Item name="webhookSecret" label={tx('签名密钥 (可选, X-MCUI-Signature)', 'Signing Secret (optional, X-MCUI-Signature)')}>
            <Input.Password placeholder={tx('留空不签名', 'Leave blank for unsigned')} />
          </Form.Item>
        </div>

        <Divider style={{ margin: '12px 0' }} />
        <Space size={16} align="center" style={{ marginBottom: 8 }} wrap>
          <Typography.Text strong>{tx('Email (SMTP) 通道', 'Email (SMTP) Channel')}</Typography.Text>
          <Form.Item name="emailEnabled" valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
          <Form.Item name="smtpUseTls" label={tx('启用 TLS / STARTTLS', 'Use TLS / STARTTLS')} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Switch />
          </Form.Item>
        </Space>
        <div className="mcui-form-grid-2">
          <Form.Item name="smtpHost" label={tx('SMTP 服务器', 'SMTP Host')}>
            <Input placeholder="smtp.example.com" />
          </Form.Item>
          <Form.Item name="smtpPort" label={tx('SMTP 端口 (465 为隐式 TLS)', 'SMTP Port (465 = implicit TLS)')}>
            <InputNumber min={1} max={65535} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="smtpUsername" label={tx('SMTP 用户名', 'SMTP Username')}>
            <Input />
          </Form.Item>
          <Form.Item name="smtpPassword" label={tx('SMTP 密码 / 授权码', 'SMTP Password')}>
            <Input.Password />
          </Form.Item>
          <Form.Item name="smtpFrom" label={tx('发件人地址', 'From Address')}>
            <Input placeholder="mcui@example.com" />
          </Form.Item>
          <Form.Item name="smtpTo" label={tx('收件人地址 (多个用逗号分隔)', 'Recipients (comma-separated)')}>
            <Input placeholder="ops@example.com" />
          </Form.Item>
        </div>

        <Button type="primary" htmlType="submit" loading={saveMutation.isPending}>
          {tx('保存通知配置', 'Save Notification Settings')}
        </Button>
      </Form>
    </Card>
  );
}

export function BackupMigrationPanel() {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const [exportPass, setExportPass] = useState('');
  const [exporting, setExporting] = useState(false);
  const [restorePass, setRestorePass] = useState('');
  const [restoreFile, setRestoreFile] = useState<File | null>(null);
  const [restoreReport, setRestoreReport] = useState<RestoreReport | null>(null);
  const [restoring, setRestoring] = useState(false);

  const [xuiFile, setXuiFile] = useState<File | null>(null);
  const [xuiNodeId, setXuiNodeId] = useState<number | undefined>(undefined);
  const [xuiCore, setXuiCore] = useState<'xray' | 'sing-box'>('xray');
  const [xuiImporting, setXuiImporting] = useState(false);
  const [xuiReport, setXuiReport] = useState<Import3xUIReport | null>(null);

  const [schedForm] = Form.useForm<BackupSettings>();
  const targetWatch = Form.useWatch('target', schedForm) ?? 's3';

  const { data: backupSettings, isLoading } = useQuery({
    queryKey: ['backup-settings'],
    queryFn: () => apiRequest<BackupSettings>('/api/backup/settings'),
  });

  const { data: nodes = [] } = useQuery({
    queryKey: ['nodes'],
    queryFn: () => apiRequest<NodeItem[]>('/api/nodes'),
  });

  useEffect(() => {
    if (backupSettings) {
      schedForm.setFieldsValue({
        ...backupSettings,
        clearEncryptPassphrase: false,
        clearS3SecretKey: false,
        clearWebdavPassword: false,
        clearTelegramBotToken: false,
      });
    }
  }, [backupSettings, schedForm]);

  const saveSchedMutation = useMutation({
    mutationFn: (v: BackupSettings) => {
      const payload: BackupSettings = {
        ...backupSettings,
        ...v,
      };
      return apiRequest<BackupSettings>('/api/backup/settings', {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
    },
    onSuccess: (saved) => {
      qc.setQueryData(['backup-settings'], saved);
      schedForm.setFieldsValue({
        ...saved,
        clearEncryptPassphrase: false,
        clearS3SecretKey: false,
        clearWebdavPassword: false,
        clearTelegramBotToken: false,
      });
      message.success(tx('定时远程备份配置已保存', 'Remote backup settings saved'));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const runRemoteMutation = useMutation({
    mutationFn: () => apiRequest<{ file: string }>('/api/backup/run', { method: 'POST' }),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ['backup-settings'] });
      message.success(tx(`远程备份成功: ${res.file}`, `Remote backup uploaded: ${res.file}`));
    },
    onError: (e: Error) => message.error(e.message),
  });

  const handleExport = async () => {
    setExporting(true);
    try {
      const { blob, filename } = await apiDownload('/api/backup/export', { passphrase: exportPass });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      message.success(tx(`快照包已导出: ${filename}`, `Snapshot exported: ${filename}`));
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('导出失败', 'Export failed'));
    } finally {
      setExporting(false);
    }
  };

  const executeRestore = async () => {
    if (!restoreFile) return;
    setRestoring(true);
    try {
      const fd = new FormData();
      fd.append('file', restoreFile);
      if (restorePass) fd.append('passphrase', restorePass);
      const rep = await apiUpload<RestoreReport>('/api/backup/restore', fd);
      setRestoreReport(rep);
      qc.invalidateQueries();
      message.success(tx('快照恢复完成，所有节点已标记待对账同步', 'Snapshot restored; all nodes marked for reconcile'));
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('恢复失败', 'Restore failed'));
    } finally {
      setRestoring(false);
    }
  };

  const handleRestore = () => {
    if (!restoreFile) {
      message.warning(tx('请先选择快照包文件', 'Select a snapshot archive first'));
      return;
    }
    Modal.confirm({
      title: tx('确认从快照恢复面板数据？', 'Restore Panel Data from Snapshot?'),
      content: tx(
        `此操作将使用 ${restoreFile.name} 完全覆盖当前数据库、管理员账号、节点与入站配置，并使现有会话失效。`,
        `This will overwrite the current database, admin users, nodes, and inbounds with ${restoreFile.name} and invalidate active sessions.`,
      ),
      okText: tx('确认恢复', 'Restore'),
      okType: 'danger',
      cancelText: tx('取消', 'Cancel'),
      onOk: executeRestore,
    });
  };

  const handleImport3xUI = async () => {
    if (!xuiFile || !xuiNodeId) {
      message.warning(tx('请选择目标节点并上传 x-ui.db 文件', 'Select a target node and upload x-ui.db'));
      return;
    }
    setXuiImporting(true);
    try {
      const fd = new FormData();
      fd.append('file', xuiFile);
      fd.append('nodeId', String(xuiNodeId));
      fd.append('coreType', xuiCore);
      const rep = await apiUpload<Import3xUIReport>('/api/migration/3x-ui', fd);
      setXuiReport(rep);
      qc.invalidateQueries({ queryKey: ['inbounds'] });
      qc.invalidateQueries({ queryKey: ['clients'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      message.success(
        tx(
          `3x-ui 导入完成：入站 ${rep.inboundsImported} 个，客户端 ${rep.clientsImported} 个`,
          `3x-ui import complete: ${rep.inboundsImported} inbounds, ${rep.clientsImported} clients`,
        ),
      );
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('导入失败', 'Import failed'));
    } finally {
      setXuiImporting(false);
    }
  };

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8}>
            <DownloadOutlined />
            <span>{tx('本地快照导出与恢复 (SQLite VACUUM INTO + ACME 证书)', 'Local Snapshot Export & Restore (SQLite VACUUM INTO + ACME)')}</span>
          </Space>
        }
      >
        <Space orientation="vertical" size={14} style={{ width: '100%' }}>
          <Space wrap>
            <Input.Password
              style={{ width: 260 }}
              placeholder={tx('可选：AES-256-GCM 加密口令', 'Optional: AES-256-GCM passphrase')}
              value={exportPass}
              onChange={(e) => setExportPass(e.target.value)}
            />
            <Button type="primary" icon={<DownloadOutlined />} loading={exporting} onClick={handleExport}>
              {tx('导出完整快照包', 'Export Full Snapshot')}
            </Button>
          </Space>

          <Divider style={{ margin: '6px 0' }} />

          <Space wrap align="center">
            <input
              type="file"
              accept=".tar.gz,.tgz,.bak"
              onChange={(e) => setRestoreFile(e.target.files?.[0] ?? null)}
            />
            <Input.Password
              style={{ width: 220 }}
              placeholder={tx('解密口令 (未加密可留空)', 'Passphrase (if encrypted)')}
              value={restorePass}
              onChange={(e) => setRestorePass(e.target.value)}
            />
            <Button danger icon={<UploadOutlined />} loading={restoring} onClick={handleRestore}>
              {tx('恢复快照', 'Restore Snapshot')}
            </Button>
          </Space>

          {restoreReport && (
            <Alert
              type="success"
              showIcon
              title={tx(
                `恢复成功：节点 ${restoreReport.nodes} 台，入站 ${restoreReport.inbounds} 个，客户端 ${restoreReport.clients} 个，证书 ${restoreReport.certificates} 张${restoreReport.acmeRestored ? '（含 ACME 密钥目录）' : ''}`,
                `Restored: ${restoreReport.nodes} nodes, ${restoreReport.inbounds} inbounds, ${restoreReport.clients} clients, ${restoreReport.certificates} certificates${restoreReport.acmeRestored ? ' (including ACME keys)' : ''}`,
              )}
            />
          )}
        </Space>
      </Card>

      <Card
        className="mcui-card"
        size="small"
        loading={isLoading}
        title={
          <Space size={8}>
            <CloudUploadOutlined />
            <span>{tx('定时远程备份 (S3 / WebDAV / Telegram)', 'Scheduled Remote Backup (S3 / WebDAV / Telegram)')}</span>
          </Space>
        }
        extra={
          <Button size="small" loading={runRemoteMutation.isPending} onClick={() => runRemoteMutation.mutate()}>
            {tx('立即备份', 'Backup Now')}
          </Button>
        }
      >
        <Form form={schedForm} layout="vertical" onFinish={(v) => saveSchedMutation.mutate(v)}>
          <div className="mcui-form-grid-2-switch">
            <Form.Item name="schedule" label={tx('定时周期', 'Schedule')}>
              <Select
                options={[
                  { label: tx('关闭', 'Off'), value: 'off' },
                  { label: tx('每日一次', 'Daily'), value: 'daily' },
                  { label: tx('每周一次', 'Weekly'), value: 'weekly' },
                ]}
              />
            </Form.Item>
            <Form.Item name="target" label={tx('存储目标', 'Target')}>
              <Select
                options={[
                  { label: tx('S3 兼容对象存储 (R2 / MinIO / AWS)', 'S3 Compatible (R2 / MinIO / AWS)'), value: 's3' },
                  { label: 'WebDAV', value: 'webdav' },
                  { label: tx('Telegram Bot 文档', 'Telegram Bot Document'), value: 'telegram' },
                ]}
              />
            </Form.Item>
            <Form.Item name="enabled" label={tx('启用', 'Enabled')} valuePropName="checked">
              <Switch />
            </Form.Item>
          </div>

          <Form.Item name="encryptPassphrase" label={tx('远程快照加密口令（留空保持不变，强烈建议设置）', 'Remote Snapshot Passphrase (leave blank to keep)')}>
            <Input.Password placeholder={backupSettings?.encryptPassphrase ? '********' : tx('留空不加密', 'Leave blank for unencrypted')} />
          </Form.Item>
          {backupSettings?.encryptPassphrase && (
            <Form.Item name="clearEncryptPassphrase" valuePropName="checked" style={{ marginTop: -10, marginBottom: 12 }}>
              <Checkbox>{tx('清除已保存的加密口令', 'Clear saved encryption passphrase')}</Checkbox>
            </Form.Item>
          )}

          <div style={{ display: targetWatch === 's3' ? undefined : 'none' }}>
            <div className="mcui-form-grid-2">
              <Form.Item name="s3Endpoint" label="S3 Endpoint">
                <Input placeholder="https://s3.amazonaws.com" />
              </Form.Item>
              <Form.Item name="s3Region" label="Region">
                <Input placeholder="us-east-1 / auto" />
              </Form.Item>
              <Form.Item name="s3Bucket" label="Bucket">
                <Input />
              </Form.Item>
              <Form.Item name="s3Prefix" label={tx('目录前缀 (可选)', 'Key Prefix (optional)')}>
                <Input placeholder="mcui-backups" />
              </Form.Item>
              <Form.Item name="s3AccessKey" label="Access Key ID">
                <Input />
              </Form.Item>
              <Form.Item name="s3SecretKey" label={tx('Secret Access Key（留空保持不变）', 'Secret Access Key (leave blank to keep)')}>
                <Input.Password placeholder={backupSettings?.s3SecretKey ? '********' : ''} />
              </Form.Item>
              <Form.Item name="s3PathStyle" label={tx('使用 Path-Style 路径 (MinIO 推荐)', 'Use Path-Style URLs (recommended for MinIO)')} valuePropName="checked">
                <Switch />
              </Form.Item>
            </div>
            {backupSettings?.s3SecretKey && (
              <Form.Item name="clearS3SecretKey" valuePropName="checked" style={{ marginTop: -8, marginBottom: 12 }}>
                <Checkbox>{tx('清除已保存的 S3 Secret Key', 'Clear saved S3 Secret Key')}</Checkbox>
              </Form.Item>
            )}
          </div>

          <div style={{ display: targetWatch === 'webdav' ? undefined : 'none' }}>
            <div className="mcui-form-grid-2">
              <Form.Item name="webdavUrl" label={tx('WebDAV 目录 URL', 'WebDAV Directory URL')}>
                <Input placeholder="https://dav.example.com/backups" />
              </Form.Item>
              <Form.Item name="webdavUsername" label={tx('用户名', 'Username')}>
                <Input />
              </Form.Item>
              <Form.Item name="webdavPassword" label={tx('密码（留空保持不变）', 'Password (leave blank to keep)')}>
                <Input.Password placeholder={backupSettings?.webdavPassword ? '********' : ''} />
              </Form.Item>
            </div>
            {backupSettings?.webdavPassword && (
              <Form.Item name="clearWebdavPassword" valuePropName="checked" style={{ marginTop: -8, marginBottom: 12 }}>
                <Checkbox>{tx('清除已保存的 WebDAV 密码', 'Clear saved WebDAV password')}</Checkbox>
              </Form.Item>
            )}
          </div>

          <div style={{ display: targetWatch === 'telegram' ? undefined : 'none' }}>
            <div className="mcui-form-grid-2">
              <Form.Item name="telegramBotToken" label={tx('Bot Token（留空保持不变）', 'Bot Token (leave blank to keep)')}>
                <Input.Password placeholder={backupSettings?.telegramBotToken ? '********' : ''} />
              </Form.Item>
              <Form.Item name="telegramChatId" label={tx('目标 Chat ID', 'Target Chat ID')}>
                <Input className="mono" />
              </Form.Item>
            </div>
            {backupSettings?.telegramBotToken && (
              <Form.Item name="clearTelegramBotToken" valuePropName="checked" style={{ marginTop: -8, marginBottom: 12 }}>
                <Checkbox>{tx('清除已保存的 Telegram Bot Token', 'Clear saved Telegram Bot Token')}</Checkbox>
              </Form.Item>
            )}
          </div>

          {backupSettings?.lastBackupAt ? (
            <Descriptions size="small" column={{ xs: 1, sm: 2 }} style={{ marginBottom: 12 }}>
              <Descriptions.Item label={tx('上次备份时间', 'Last Backup')}>
                {dayjs(backupSettings.lastBackupAt).format('YYYY-MM-DD HH:mm:ss')}
              </Descriptions.Item>
              <Descriptions.Item label={tx('上次备份文件', 'Last Backup File')}>
                <span className="mono">{backupSettings.lastBackupFile || '-'}</span>
              </Descriptions.Item>
            </Descriptions>
          ) : null}
          {backupSettings?.lastBackupError && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 12 }}
              title={`${tx('最近一次远程备份失败', 'Last remote backup failed')}: ${backupSettings.lastBackupError}`}
            />
          )}

          <Button type="primary" htmlType="submit" loading={saveSchedMutation.isPending}>
            {tx('保存远程备份设置', 'Save Backup Settings')}
          </Button>
        </Form>
      </Card>

      <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8}>
            <ImportOutlined />
            <span>{tx('从 3x-ui (x-ui.db) 一键迁移入站与客户端', 'Import Inbounds & Clients from 3x-ui (x-ui.db)')}</span>
          </Space>
        }
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <Typography.Text type="secondary">
            {tx(
              '上传 3x-ui 的 SQLite 数据库文件（通常位于 /etc/x-ui/x-ui.db），自动导入 VLESS / VMess / Trojan / Shadowsocks 入站与客户端并建立绑定，端口冲突将自动跳过。',
              'Upload a 3x-ui SQLite database (typically /etc/x-ui/x-ui.db) to import VLESS / VMess / Trojan / Shadowsocks inbounds, clients, and bindings; port conflicts are skipped.',
            )}
          </Typography.Text>
          <Space wrap>
            <Select
              style={{ width: 220 }}
              placeholder={tx('选择目标节点', 'Select target node')}
              value={xuiNodeId}
              onChange={setXuiNodeId}
              options={nodes.map((n) => ({ label: `${n.name} (#${n.id})`, value: n.id }))}
            />
            <Select<'xray' | 'sing-box'>
              style={{ width: 130 }}
              value={xuiCore}
              onChange={setXuiCore}
              options={[
                { label: 'Xray', value: 'xray' },
                { label: 'sing-box', value: 'sing-box' },
              ]}
            />
            <input type="file" accept=".db,.sqlite,.sqlite3" onChange={(e) => setXuiFile(e.target.files?.[0] ?? null)} />
            <Button type="primary" icon={<ImportOutlined />} loading={xuiImporting} onClick={handleImport3xUI}>
              {tx('一键导入', 'Import')}
            </Button>
          </Space>

          {xuiReport && (
            <Alert
              type="success"
              showIcon
              title={tx(
                `导入完成：新增入站 ${xuiReport.inboundsImported}（跳过 ${xuiReport.inboundsSkipped}），新增客户端 ${xuiReport.clientsImported}（合并 ${xuiReport.clientsMerged}），建立绑定 ${xuiReport.bindingsCreated}`,
                `Import complete: ${xuiReport.inboundsImported} inbounds added (${xuiReport.inboundsSkipped} skipped), ${xuiReport.clientsImported} clients added (${xuiReport.clientsMerged} merged), ${xuiReport.bindingsCreated} bindings created`,
              )}
              description={
                xuiReport.warnings && xuiReport.warnings.length > 0 ? (
                  <ul style={{ margin: '6px 0 0', paddingLeft: 18 }}>
                    {xuiReport.warnings.slice(0, 10).map((w, i) => (
                      <li key={i}>{w}</li>
                    ))}
                  </ul>
                ) : undefined
              }
            />
          )}
        </Space>
      </Card>
    </Space>
  );
}

export function AuditLogsPanel() {
  const { tx } = useI18n();
  const [view, setView] = useState<'audit' | 'sub'>('audit');
  const [auditPage, setAuditPage] = useState(1);
  const [auditPageSize, setAuditPageSize] = useState(15);
  const [actionFilter, setActionFilter] = useState('');

  const { data: auditData, isLoading: loadingAudit, refetch: refetchAudit } = useQuery({
    queryKey: ['audit-logs', auditPage, auditPageSize, actionFilter],
    queryFn: () => {
      const params = new URLSearchParams({
        limit: String(auditPageSize),
        offset: String((auditPage - 1) * auditPageSize),
      });
      if (actionFilter.trim()) {
        params.set('action', actionFilter.trim());
      }
      return apiRequest<{ items: AuditLogItem[]; total: number }>(`/api/audit-logs?${params.toString()}`);
    },
    enabled: view === 'audit',
  });

  const { data: subLogs = [], isLoading: loadingSub, refetch: refetchSub } = useQuery({
    queryKey: ['all-sub-logs'],
    queryFn: () => apiRequest<SubAccessLogItem[]>('/api/sub-logs?limit=100'),
    enabled: view === 'sub',
  });

  return (
    <Card
      className="mcui-card"
      size="small"
      title={
        <Space size={8}>
          <AuditOutlined />
          <span>{tx('安全审计与订阅访问日志', 'Audit & Subscription Access Logs')}</span>
        </Space>
      }
      extra={
        <Space wrap>
          {view === 'audit' && (
            <Input
              size="small"
              allowClear
              placeholder={tx('按动作精确筛选 (如 auth.login)', 'Filter exact action (e.g. auth.login)')}
              value={actionFilter}
              onChange={(e) => {
                setActionFilter(e.target.value);
                setAuditPage(1);
              }}
              style={{ width: 220 }}
            />
          )}
          <Segmented<'audit' | 'sub'>
            size="small"
            value={view}
            onChange={setView}
            options={[
              { label: tx('管理操作审计', 'Audit Logs'), value: 'audit' },
              { label: tx('订阅访问记录', 'Sub Access Logs'), value: 'sub' },
            ]}
          />
          <Button
            size="small"
            icon={<ReloadOutlined />}
            onClick={() => (view === 'audit' ? refetchAudit() : refetchSub())}
          >
            {tx('刷新', 'Refresh')}
          </Button>
        </Space>
      }
    >
      {view === 'audit' ? (
        <Table
          rowKey="id"
          size="small"
          loading={loadingAudit}
          pagination={{
            current: auditPage,
            pageSize: auditPageSize,
            total: auditData?.total ?? 0,
            showSizeChanger: true,
            pageSizeOptions: [15, 30, 50, 100],
            onChange: (page, pageSize) => {
              setAuditPage(page);
              setAuditPageSize(pageSize);
            },
          }}
          dataSource={auditData?.items ?? []}
          scroll={{ x: 760 }}
          columns={[
            {
              title: tx('时间', 'Time'),
              dataIndex: 'createdAt',
              width: 155,
              render: (v: number) => <span className="mono">{dayjs(v).format('YYYY-MM-DD HH:mm:ss')}</span>,
            },
            { title: tx('操作者', 'Actor'), dataIndex: 'username', width: 100 },
            { title: tx('来源 IP', 'Source IP'), dataIndex: 'ip', width: 120, render: (v: string) => <span className="mono">{v}</span> },
            { title: tx('动作', 'Action'), dataIndex: 'action', width: 150, render: (v: string) => <Tag>{v}</Tag> },
            { title: tx('目标', 'Target'), dataIndex: 'target', width: 130, ellipsis: true },
            {
              title: tx('结果', 'Status'),
              dataIndex: 'success',
              width: 72,
              render: (ok: boolean) => <Tag color={ok ? 'success' : 'error'}>{ok ? tx('成功', 'OK') : tx('失败', 'Failed')}</Tag>,
            },
            { title: tx('详情', 'Detail'), dataIndex: 'detail', ellipsis: true },
          ]}
        />
      ) : (
        <Table
          rowKey="id"
          size="small"
          loading={loadingSub}
          pagination={{ pageSize: 15, hideOnSinglePage: true }}
          dataSource={subLogs}
          scroll={{ x: 760 }}
          columns={[
            {
              title: tx('时间', 'Time'),
              dataIndex: 'createdAt',
              width: 155,
              render: (v: number) => <span className="mono">{dayjs(v).format('YYYY-MM-DD HH:mm:ss')}</span>,
            },
            { title: tx('客户端', 'Client'), dataIndex: 'clientEmail', width: 140, ellipsis: true, render: (v: string) => v || '-' },
            { title: tx('来源 IP', 'Source IP'), dataIndex: 'ip', width: 125, render: (v: string) => <span className="mono">{v}</span> },
            { title: tx('格式', 'Format'), dataIndex: 'format', width: 85, render: (v: string) => <Tag>{v || 'base64'}</Tag> },
            {
              title: tx('状态', 'Status'),
              dataIndex: 'statusCode',
              width: 75,
              render: (v: number) => <Tag color={v === 200 ? 'success' : v === 429 ? 'warning' : 'error'}>{v}</Tag>,
            },
            { title: 'User-Agent', dataIndex: 'userAgent', ellipsis: true },
          ]}
        />
      )}
    </Card>
  );
}
