import { Alert, Button, Card, Form, Input, Space, Tooltip, Typography, message } from 'antd';
import { GlobalOutlined, LockOutlined, MoonOutlined, SafetyOutlined, SunOutlined, UserOutlined } from '@ant-design/icons';
import { useState } from 'react';
import { ApiError, apiRequest, type User } from './api';
import BrandLogo from './BrandLogo';
import { useI18n } from './i18n';

interface LoginViewProps {
  isDark: boolean;
  onToggleTheme: () => void;
  onSuccess: (user: User) => void;
}

export default function LoginView({ isDark, onToggleTheme, onSuccess }: LoginViewProps) {
  const { lang, toggleLang, tx } = useI18n();
  const [loading, setLoading] = useState(false);
  const [totpRequired, setTotpRequired] = useState(false);

  const handleFinish = async (values: { username: string; password: string; totpCode?: string }) => {
    setLoading(true);
    try {
      const res = await apiRequest<{ user: User }>('/api/auth/login', {
        method: 'POST',
        body: JSON.stringify(values),
      });
      onSuccess(res.user);
    } catch (err) {
      if (err instanceof ApiError && (err.obj as { totpRequired?: boolean } | undefined)?.totpRequired) {
        setTotpRequired(true);
        message.info(tx('请输入 6 位动态码或一次性恢复码', 'Enter your 6-digit TOTP code or a one-time recovery code'));
      } else {
        message.error(err instanceof Error ? err.message : tx('登录失败', 'Sign in failed'));
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 24,
        position: 'relative',
        background: 'radial-gradient(circle at 50% 0%, var(--mcui-login-glow) 0%, var(--mcui-bg) 68%)',
      }}
    >
      <div style={{ position: 'absolute', top: 20, right: 20 }}>
        <Space size={8}>
          <Tooltip title={tx('切换界面语言', 'Switch Language')}>
            <Button shape="round" icon={<GlobalOutlined />} aria-label={tx('切换界面语言', 'Switch Language')} onClick={toggleLang}>
              {lang === 'en' ? 'EN' : '中'}
            </Button>
          </Tooltip>
          <Tooltip title={isDark ? tx('切换浅色模式', 'Light mode') : tx('切换深色模式', 'Dark mode')}>
            <Button
              shape="circle"
              icon={isDark ? <SunOutlined /> : <MoonOutlined />}
              aria-label={isDark ? tx('切换浅色模式', 'Light mode') : tx('切换深色模式', 'Dark mode')}
              onClick={onToggleTheme}
            />
          </Tooltip>
        </Space>
      </div>

      <Card
        className="mcui-card"
        style={{
          width: '100%',
          maxWidth: 400,
          borderRadius: 16,
          boxShadow: 'var(--mcui-shadow-md)',
        }}
        styles={{ body: { padding: '32px 28px 28px' } }}
      >
        <div style={{ textAlign: 'center', marginBottom: 28 }}>
          <div style={{ marginBottom: 14 }}>
            <BrandLogo size={46} shadow="0 8px 18px -6px var(--mcui-accent-shadow)" />
          </div>
          <Typography.Title level={4} style={{ margin: '0 0 4px' }}>
            {tx('MCUI 分布式面板', 'MCUI Control Plane')}
          </Typography.Title>
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx('轻量化多节点 · 零端口 Agent 集中控制面', 'Lightweight Multi-Node · Zero-Port Agent Panel')}
          </Typography.Text>
        </div>

        <Form layout="vertical" autoComplete="on" onFinish={handleFinish} requiredMark={false}>
          <Form.Item name="username" rules={[{ required: true, message: tx('请输入管理员账号', 'Username is required') }]}>
            <Input size="large" prefix={<UserOutlined />} placeholder={tx('用户名', 'Username')} autoComplete="username" autoFocus />
          </Form.Item>
          <Form.Item name="password" rules={[{ required: true, message: tx('请输入密码', 'Password is required') }]}>
            <Input.Password size="large" prefix={<LockOutlined />} placeholder={tx('密码', 'Password')} autoComplete="current-password" />
          </Form.Item>
          {totpRequired && (
            <>
              <Alert
                type="info"
                showIcon
                style={{ marginBottom: 14 }}
                title={tx(
                  '该账号已启用 2FA 两步验证，请输入身份验证器中的 6 位动态码或一次性恢复码。',
                  'Two-factor authentication is enabled. Enter the 6-digit code from your authenticator app or a one-time recovery code.',
                )}
              />
              <Form.Item name="totpCode" rules={[{ required: true, message: tx('请输入动态码或恢复码', 'Enter TOTP or recovery code') }]}>
                <Input
                  size="large"
                  prefix={<SafetyOutlined />}
                  placeholder={tx('6 位 TOTP 动态码或恢复码', '6-digit TOTP or recovery code')}
                  maxLength={32}
                  autoComplete="one-time-code"
                  autoFocus
                />
              </Form.Item>
            </>
          )}
          <Button type="primary" htmlType="submit" size="large" block loading={loading} style={{ marginTop: 6, height: 42 }}>
            {tx('登 录', 'Sign In')}
          </Button>
        </Form>
      </Card>
    </div>
  );
}
