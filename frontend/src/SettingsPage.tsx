import { Suspense, lazy, useState } from 'react';
import { Alert, Button, Card, Descriptions, Form, Input, Segmented, Skeleton, Space, Switch, Tabs, Tag, Typography, message } from 'antd';
import {
  ApiOutlined,
  AuditOutlined,
  BellOutlined,
  BgColorsOutlined,
  CheckOutlined,
  CloudDownloadOutlined,
  CloudUploadOutlined,
  DesktopOutlined,
  GlobalOutlined,
  MoonOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SunOutlined,
  SyncOutlined,
  TeamOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { apiRequest, type AgentUpdateSettings, type User } from './api';
import { useI18n, type Lang } from './i18n';
const APITokensAndDocsPanel = lazy(() =>
  import('./SettingsEcosystemPanels').then((m) => ({ default: m.APITokensAndDocsPanel })),
);
const LDAPSyncPanel = lazy(() =>
  import('./SettingsEcosystemPanels').then((m) => ({ default: m.LDAPSyncPanel })),
);
const StatusSettingsPanel = lazy(() => import('./StatusSettingsPanel'));
const SecuritySettingsPanel = lazy(() =>
  import('./SettingsOpsPanels').then((m) => ({ default: m.SecuritySettingsPanel })),
);
const NotificationSettingsPanel = lazy(() =>
  import('./SettingsOpsPanels').then((m) => ({ default: m.NotificationSettingsPanel })),
);
const BackupMigrationPanel = lazy(() =>
  import('./SettingsOpsPanels').then((m) => ({ default: m.BackupMigrationPanel })),
);
const AuditLogsPanel = lazy(() =>
  import('./SettingsOpsPanels').then((m) => ({ default: m.AuditLogsPanel })),
);

function SettingsPanelFallback() {
  return (
    <Card className="mcui-card" size="small">
      <Skeleton active paragraph={{ rows: 5 }} />
    </Card>
  );
}
import {
  DEFAULT_THEME_CONFIG,
  getThemePalettes,
  type ThemeConfig,
  type ThemeMode,
  type ThemeStyle,
} from './theme';

interface SettingsPageProps {
  user: User;
  themeConfig: ThemeConfig;
  onChangeTheme: (next: ThemeConfig) => void;
  onPasswordChanged: () => void;
  onUserUpdated?: (user: User) => void;
}

export default function SettingsPage({ user, themeConfig, onChangeTheme, onPasswordChanged, onUserUpdated }: SettingsPageProps) {
  const { lang, setLang, tx } = useI18n();
  const styleOptions: Array<{ id: ThemeStyle; title: string; description: string }> = [
    { id: 'flat', title: tx('经典扁平', 'Classic Flat'), description: tx('干净克制、低视觉干扰的现代扁平风格', 'Clean, restrained modern flat appearance with minimal visual noise') },
    { id: '3d', title: tx('精致微立体', 'Subtle 3D'), description: tx('高光描边与柔和景深，卡片与控件更具层次触感', 'Crisp highlights and soft depth for layered cards and controls') },
  ];
  const qc = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const validTabs = new Set(['general', 'security', 'notifications', 'status', 'backup', 'api', 'ldap', 'audit']);
  const requestedTab = searchParams.get('tab') || 'general';
  const activeTab = validTabs.has(requestedTab) ? requestedTab : 'general';
  const [loading, setLoading] = useState(false);
  const [checking, setChecking] = useState(false);
  const [form] = Form.useForm();

  const refreshMe = async () => {
    try {
      const updated = await apiRequest<User>('/api/auth/me');
      onUserUpdated?.(updated);
    } catch {
      // ignore
    }
  };

  const { data: agentUpdateSettings, isLoading: loadingUpdateSettings } = useQuery({
    queryKey: ['agent-update-settings'],
    queryFn: () => apiRequest<AgentUpdateSettings>('/api/settings/agent-update'),
  });

  const toggleDevMutation = useMutation({
    mutationFn: (checked: boolean) =>
      apiRequest<AgentUpdateSettings>('/api/settings/agent-update', {
        method: 'PUT',
        body: JSON.stringify({ agentUpdateCheckDev: checked }),
      }),
    onSuccess: (data) => {
      qc.setQueryData(['agent-update-settings'], data);
      qc.invalidateQueries({ queryKey: ['nodes'] });
      message.success(
        data.agentUpdateCheckDev
          ? tx('已开启 Agent 开发版 (alpha) 检测', 'Enabled Agent pre-release (alpha) checks')
          : tx('已切换为仅检测 Agent 稳定版', 'Switched to stable Agent releases only'),
      );
    },
    onError: (e: Error) => message.error(e.message),
  });

  const handleCheckNow = async () => {
    setChecking(true);
    try {
      const data = await apiRequest<AgentUpdateSettings>('/api/settings/agent-update?refresh=1');
      qc.setQueryData(['agent-update-settings'], data);
      qc.invalidateQueries({ queryKey: ['nodes'] });
      if (data.checkError) {
        message.warning(
          tx(`检查完成，但获取发布信息异常: ${data.checkError}`, `Check completed with release fetch error: ${data.checkError}`),
        );
      } else {
        message.success(
          data.latestAgentVersion
            ? tx(`最新可用版本: ${data.latestAgentVersion}`, `Latest available version: ${data.latestAgentVersion}`)
            : tx('已刷新版本信息', 'Version info refreshed'),
        );
      }
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('检查更新失败', 'Failed to check for updates'));
    } finally {
      setChecking(false);
    }
  };

  const onFinish = async (values: { currentPassword: string; newUsername: string; newPassword: string }) => {
    setLoading(true);
    try {
      await apiRequest('/api/auth/password', {
        method: 'POST',
        body: JSON.stringify(values),
      });
      message.success(tx('管理员凭据已更新，请重新登录', 'Admin credentials updated, please sign in again'));
      onPasswordChanged();
    } catch (e) {
      message.error(e instanceof Error ? e.message : tx('修改失败', 'Update failed'));
    } finally {
      setLoading(false);
    }
  };

  const isDefaultTheme =
    themeConfig.mode === DEFAULT_THEME_CONFIG.mode &&
    themeConfig.style === DEFAULT_THEME_CONFIG.style &&
    themeConfig.palette === DEFAULT_THEME_CONFIG.palette;

  return (
    <Space orientation="vertical" size={16} className="mcui-settings-shell">
      <div className="mcui-page-header">
        <div className="mcui-page-header-meta">
          <Typography.Title level={5} style={{ margin: '0 0 2px' }}>
            {tx('系统设置与运维中心', 'Settings & Operations Center')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx(
              '外观与多语言、账号与 2FA 加固、告警与 Bot、API Token 与 OpenAPI、LDAP 同步、备份迁移以及审计日志',
              'Appearance & language, security & 2FA, notifications, API tokens & OpenAPI, LDAP sync, backups, and audit logs',
            )}
          </Typography.Text>
        </div>
      </div>

      <Tabs
        activeKey={activeTab}
        onChange={(nextKey) => {
          const next = new URLSearchParams(searchParams);
          if (nextKey === 'general') {
            next.delete('tab');
          } else {
            next.set('tab', nextKey);
          }
          setSearchParams(next, { replace: true });
        }}
        items={[
          {
            key: 'general',
            label: (
              <Space size={6}>
                <BgColorsOutlined />
                <span>{tx('外观与常规', 'General')}</span>
              </Space>
            ),
            children: (
              <div className="mcui-settings-general-grid">
                <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8}>
            <BgColorsOutlined />
            <span>{tx('外观与语言', 'Appearance & Language')}</span>
          </Space>
        }
        extra={
          <Button
            size="small"
            icon={<ReloadOutlined />}
            disabled={isDefaultTheme}
            onClick={() => {
              onChangeTheme({ ...DEFAULT_THEME_CONFIG });
              message.success(tx('已恢复默认外观', 'Restored default theme'));
            }}
          >
            {tx('恢复默认', 'Reset')}
          </Button>
        }
      >
        <Space orientation="vertical" size={16} style={{ width: '100%' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 12 }}>
            <div>
              <Typography.Text strong>{tx('界面语言', 'Interface Language')}</Typography.Text>
              <div>
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  {tx('切换控制面板中文 / 英文界面（订阅页同步支持双语）', 'Switch panel language between Chinese and English')}
                </Typography.Text>
              </div>
            </div>
            <Segmented<Lang>
              value={lang}
              onChange={(next) => setLang(next)}
              options={[
                { label: '简体中文', value: 'zh', icon: <GlobalOutlined /> },
                { label: 'English', value: 'en', icon: <GlobalOutlined /> },
              ]}
            />
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 12 }}>
            <div>
              <Typography.Text strong>{tx('明暗模式', 'Color Mode')}</Typography.Text>
              <div>
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  {tx('支持浅色、深色或自动跟随操作系统外观切换', 'Choose light, dark, or follow system appearance')}
                </Typography.Text>
              </div>
            </div>
            <Segmented<ThemeMode>
              value={themeConfig.mode}
              onChange={(mode) => onChangeTheme({ ...themeConfig, mode })}
              options={[
                { label: tx('浅色', 'Light'), value: 'light', icon: <SunOutlined /> },
                { label: tx('深色', 'Dark'), value: 'dark', icon: <MoonOutlined /> },
                { label: tx('跟随系统', 'System'), value: 'system', icon: <DesktopOutlined /> },
              ]}
            />
          </div>

          <div>
            <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>
              {tx('视觉风格', 'Visual Style')}
            </Typography.Text>
            <div className="mcui-theme-style-grid">
              {styleOptions.map((opt) => {
                const active = themeConfig.style === opt.id;
                return (
                  <button
                    key={opt.id}
                    type="button"
                    aria-pressed={active}
                    className={`mcui-theme-style-option ${active ? 'is-active' : ''}`}
                    onClick={() => onChangeTheme({ ...themeConfig, style: opt.id })}
                  >
                    <div className="mcui-theme-preview">
                      <div className={`mcui-theme-preview-card ${opt.id === '3d' ? 'is-3d' : ''}`}>
                        <span
                          style={{
                            width: 10,
                            height: 10,
                            borderRadius: 3,
                            background: 'var(--mcui-accent-gradient)',
                            flexShrink: 0,
                          }}
                        />
                        <span
                          style={{
                            flex: 1,
                            height: 6,
                            borderRadius: 3,
                            background: 'var(--mcui-border-strong)',
                            opacity: 0.55,
                          }}
                        />
                      </div>
                      <span className={`mcui-theme-preview-btn ${opt.id === '3d' ? 'is-3d' : ''}`} />
                    </div>
                    <div>
                      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                        <Typography.Text strong style={{ fontSize: 13.5 }}>
                          {opt.title}
                        </Typography.Text>
                        {active && (
                          <Tag color="processing" style={{ marginInlineEnd: 0 }}>
                            {tx('当前使用', 'Active')}
                          </Tag>
                        )}
                      </div>
                      <Typography.Text type="secondary" style={{ fontSize: 12, display: 'block', marginTop: 2 }}>
                        {opt.description}
                      </Typography.Text>
                    </div>
                  </button>
                );
              })}
            </div>
          </div>

          <div>
            <Typography.Text strong style={{ display: 'block', marginBottom: 8 }}>
              {tx('配色方案', 'Color Palette')}
            </Typography.Text>
            <div className="mcui-palette-grid">
              {getThemePalettes(tx).map((p) => {
                const active = themeConfig.palette === p.id;
                return (
                  <button
                    key={p.id}
                    type="button"
                    aria-pressed={active}
                    className={`mcui-palette-option ${active ? 'is-active' : ''}`}
                    onClick={() => onChangeTheme({ ...themeConfig, palette: p.id })}
                  >
                    <span className="mcui-palette-swatch" style={{ background: p.gradient }}>
                      {active && <CheckOutlined />}
                    </span>
                    <div style={{ minWidth: 0 }}>
                      <Typography.Text strong style={{ fontSize: 13, display: 'block', lineHeight: 1.25 }}>
                        {p.name}
                      </Typography.Text>
                      <Typography.Text
                        type="secondary"
                        style={{ fontSize: 11.5, display: 'block', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}
                      >
                        {p.description}
                      </Typography.Text>
                    </div>
                  </button>
                );
              })}
            </div>
          </div>
        </Space>
      </Card>

      <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <Card className="mcui-card" size="small" title={tx('当前管理员信息', 'Current Admin')}>
        <Descriptions className="mcui-descriptions" size="small" column={{ xs: 1, sm: 2 }}>
          <Descriptions.Item label={tx('账号 ID', 'Account ID')}>#{user.id}</Descriptions.Item>
          <Descriptions.Item label={tx('当前用户名', 'Username')}>
            <Typography.Text strong>{user.username}</Typography.Text>
          </Descriptions.Item>
        </Descriptions>
      </Card>

      <Card
        className="mcui-card"
        size="small"
        loading={loadingUpdateSettings}
        title={
          <Space size={8}>
            <CloudDownloadOutlined />
            <span>{tx('Agent 更新检测设置', 'Agent Update Settings')}</span>
          </Space>
        }
        extra={
          <Button size="small" icon={<SyncOutlined spin={checking} />} loading={checking} onClick={handleCheckNow}>
            {tx('立即检查更新', 'Check Now')}
          </Button>
        }
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 16 }}>
            <div>
              <Typography.Text strong>{tx('Agent 更新是否检测开发版', 'Check Agent Pre-releases')}</Typography.Text>
              <div>
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  {tx('开启后将同时检测 GitHub Release 中的 ', 'When enabled, also checks ')}
                  <span className="mono">-alpha</span>
                  {tx(' 开发版；关闭时仅检测稳定版。', ' pre-releases on GitHub Releases; otherwise checks stable releases only.')}
                </Typography.Text>
              </div>
            </div>
            <Switch
              aria-label={tx('Agent 更新是否检测开发版', 'Check Agent pre-releases')}
              checked={!!agentUpdateSettings?.agentUpdateCheckDev}
              loading={toggleDevMutation.isPending}
              onChange={(checked) => toggleDevMutation.mutate(checked)}
            />
          </div>
          <Descriptions className="mcui-descriptions" size="small" column={{ xs: 1, sm: 2 }}>
            <Descriptions.Item label={tx('当前检测渠道', 'Release Channel')}>
              {agentUpdateSettings?.agentUpdateCheckDev ? (
                <Tag color="warning">{tx('稳定版 + 开发版 (alpha)', 'Stable + Dev (alpha)')}</Tag>
              ) : (
                <Tag color="success">{tx('仅稳定版', 'Stable Only')}</Tag>
              )}
            </Descriptions.Item>
            <Descriptions.Item label={tx('最新可用版本', 'Latest Version')}>
              <span className="mono">{agentUpdateSettings?.latestAgentVersion || '-'}</span>
            </Descriptions.Item>
          </Descriptions>
          {agentUpdateSettings?.checkError && (
            <Alert
              type="warning"
              showIcon
              title={tx(
                `最近一次 GitHub Release 检查失败: ${agentUpdateSettings.checkError}`,
                `Last GitHub Release check failed: ${agentUpdateSettings.checkError}`,
              )}
            />
          )}
        </Space>
      </Card>
      </Space>
              </div>
            ),
          },
          {
            key: 'security',
            label: (
              <Space size={6}>
                <SafetyCertificateOutlined />
                <span>{tx('账号与安全', 'Account & Security')}</span>
              </Space>
            ),
            children: (
              <Space orientation="vertical" size={16} style={{ width: '100%', maxWidth: 740 }}>
                <Suspense fallback={<SettingsPanelFallback />}>
                  <SecuritySettingsPanel user={user} onUserRefresh={refreshMe} />
                </Suspense>
                <Card
        className="mcui-card"
        size="small"
        title={
          <Space size={8}>
            <SafetyCertificateOutlined />
            <span>{tx('修改管理员账号与密码', 'Change Admin Username & Password')}</span>
          </Space>
        }
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            title={tx(
              '提交后系统会签发新的凭据哈希并吊销当前 Cookie 会话，你需要使用新密码重新登录。',
              'Submitting issues a new credential hash and revokes the current cookie session; you will need to sign in again.',
            )}
          />
          <Form
            form={form}
            layout="vertical"
            autoComplete="on"
            initialValues={{ newUsername: user.username }}
            onFinish={onFinish}
          >
            <Form.Item
              name="newUsername"
              label={tx('管理员用户名', 'Admin Username')}
              rules={[{ required: true, message: tx('请输入管理员用户名', 'Please enter admin username') }]}
            >
              <Input autoComplete="username" />
            </Form.Item>
            <Form.Item
              name="currentPassword"
              label={tx('当前密码', 'Current Password')}
              rules={[{ required: true, message: tx('请输入当前密码', 'Please enter current password') }]}
            >
              <Input.Password autoComplete="current-password" />
            </Form.Item>
            <Form.Item
              name="newPassword"
              label={tx('新密码 (至少 6 位)', 'New Password (min 6 chars)')}
              rules={[
                { required: true, message: tx('请输入新密码', 'Please enter new password') },
                { min: 6, message: tx('密码至少 6 位', 'Password must be at least 6 characters') },
                {
                  validator: (_, value: string) =>
                    new TextEncoder().encode(value || '').length <= 72
                      ? Promise.resolve()
                      : Promise.reject(new Error(tx('密码不能超过 72 字节', 'Password cannot exceed 72 bytes'))),
                },
              ]}
            >
              <Input.Password autoComplete="new-password" />
            </Form.Item>
            <Button type="primary" htmlType="submit" loading={loading}>
              {tx('保存并吊销旧会话', 'Save & Revoke Sessions')}
            </Button>
          </Form>
        </Space>
      </Card>
              </Space>
            ),
          },
          {
            key: 'notifications',
            label: (
              <Space size={6}>
                <BellOutlined />
                <span>{tx('告警与 Bot', 'Alerts & Bot')}</span>
              </Space>
            ),
            children: (
              <Suspense fallback={<SettingsPanelFallback />}>
                <NotificationSettingsPanel />
              </Suspense>
            ),
          },
          {
            key: 'status',
            label: <Space size={6}><GlobalOutlined />{tx('公开状态页', 'Public status')}</Space>,
            children: <Suspense fallback={<SettingsPanelFallback />}><StatusSettingsPanel /></Suspense>,
          },
          {
            key: 'backup',
            label: (
              <Space size={6}>
                <CloudUploadOutlined />
                <span>{tx('备份与迁移', 'Backup & Migration')}</span>
              </Space>
            ),
            children: (
              <Suspense fallback={<SettingsPanelFallback />}>
                <BackupMigrationPanel />
              </Suspense>
            ),
          },
          {
            key: 'api',
            label: (
              <Space size={6}>
                <ApiOutlined />
                <span>{tx('API 与文档', 'API & OpenAPI')}</span>
              </Space>
            ),
            children: (
              <Suspense fallback={<SettingsPanelFallback />}>
                <APITokensAndDocsPanel />
              </Suspense>
            ),
          },
          {
            key: 'ldap',
            label: (
              <Space size={6}>
                <TeamOutlined />
                <span>{tx('LDAP 同步', 'LDAP Sync')}</span>
              </Space>
            ),
            children: (
              <Suspense fallback={<SettingsPanelFallback />}>
                <LDAPSyncPanel />
              </Suspense>
            ),
          },
          {
            key: 'audit',
            label: (
              <Space size={6}>
                <AuditOutlined />
                <span>{tx('审计与日志', 'Audit & Logs')}</span>
              </Space>
            ),
            children: (
              <Suspense fallback={<SettingsPanelFallback />}>
                <AuditLogsPanel />
              </Suspense>
            ),
          },
        ]}
      />
    </Space>
  );
}
