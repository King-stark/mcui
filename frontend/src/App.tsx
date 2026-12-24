import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import {
  Button,
  Card,
  ConfigProvider,
  Drawer,
  Grid,
  Layout,
  Menu,
  Modal,
  Result,
  Skeleton,
  Spin,
  Tooltip,
  Typography,
} from 'antd';
import zhCN from 'antd/locale/zh_CN';
import enUS from 'antd/locale/en_US';
import dayjs from 'dayjs';
import {
  ApartmentOutlined,
  BranchesOutlined,
  ClusterOutlined,
  DashboardOutlined,
  GlobalOutlined,
  LogoutOutlined,
  MenuFoldOutlined,
  MenuOutlined,
  MenuUnfoldOutlined,
  MoonOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  SunOutlined,
  TeamOutlined,
  SnippetsOutlined,
} from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import { Link, Navigate, Route, Routes, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { ApiError, apiRequest, withBasePath, type NodeItem, type User } from './api';
import { useI18n } from './i18n';
import BrandLogo from './BrandLogo';
import { WsStatusContext } from './wsContext';

const loadLoginView = () => import('./LoginView');
const loadOverviewPage = () => import('./OverviewPage');
const loadAgentBatchPage = () => import('./AgentBatchPage');
const loadNodesPage = () => import('./NodesPage');
const loadInboundsPage = () => import('./InboundsPage');
const loadRoutingPage = () => import('./RoutingPage');
const loadSubscriptionsPage = () => import('./SubscriptionsPage');
const loadClientsPage = () => import('./ClientsPage');
const loadSettingsPage = () => import('./SettingsPage');
const loadCertificatesPage = () => import('./CertificatesPage');

const LoginView = lazy(loadLoginView);
const OverviewPage = lazy(loadOverviewPage);
const AgentBatchPage = lazy(loadAgentBatchPage);
const NodesPage = lazy(loadNodesPage);
const InboundsPage = lazy(loadInboundsPage);
const RoutingPage = lazy(loadRoutingPage);
const SubscriptionsPage = lazy(loadSubscriptionsPage);
const ClientsPage = lazy(loadClientsPage);
const SettingsPage = lazy(loadSettingsPage);
const CertificatesPage = lazy(loadCertificatesPage);

const routePrefetchers: Record<string, () => Promise<unknown>> = {
  '/login': loadLoginView,
  '/overview': loadOverviewPage,
  '/nodes': loadNodesPage,
  '/nodes/batch-update': loadAgentBatchPage,
  '/inbounds': loadInboundsPage,
  '/routing': loadRoutingPage,
  '/clients': loadClientsPage,
  '/subscriptions': loadSubscriptionsPage,
  '/certificates': loadCertificatesPage,
  '/settings': loadSettingsPage,
};

function prefetchRoute(pathname: string) {
  if (pathname === '/nodes/batch-update') {
    void loadAgentBatchPage();
    return;
  }
  const key = pathname.startsWith('/login') ? '/login' : resolveNavKey(pathname) || '/overview';
  void routePrefetchers[key]?.();
}
import {
  applyThemeToDocument,
  buildAntdTheme,
  getSystemPrefersDark,
  loadThemeConfig,
  resolveIsDark,
  saveThemeConfig,
  type ThemeConfig,
} from './theme';

interface NavRouteMeta {
  key: string;
  path: string;
  label: string;
  subtitle: string;
  icon: ReactNode;
}

function buildNavRoutes(tx: (zh: string, en: string) => string): NavRouteMeta[] {
  return [
    {
      key: '/overview',
      path: '/overview',
      label: tx('概览监控', 'Overview'),
      subtitle: tx('全网节点运行状态与实时流量分布', 'Fleet status, analytics, and real-time traffic'),
      icon: <DashboardOutlined />,
    },
    {
      key: '/nodes',
      path: '/nodes',
      label: tx('节点与内核', 'Nodes & Cores'),
      subtitle: tx('零端口 Agent 接入与多代理内核生命周期', 'Zero-port Agent fleet and multi-core lifecycle'),
      icon: <ClusterOutlined />,
    },
    {
      key: '/inbounds',
      path: '/inbounds',
      label: tx('入站管理', 'Inbounds'),
      subtitle: tx('跨节点集中编排与实时配置下发', 'Cross-node inbound orchestration & Host overrides'),
      icon: <ApartmentOutlined />,
    },
    {
      key: '/routing',
      path: '/routing',
      label: tx('路由与出站', 'Routing & Outbounds'),
      subtitle: tx('按节点和内核管理出站与分流规则', 'Per-node outbounds, latency probes, and routing'),
      icon: <BranchesOutlined />,
    },
    {
      key: '/clients',
      path: '/clients',
      label: tx('客户端', 'Clients'),
      subtitle: tx('一次定义账号、跨节点绑定与聚合订阅', 'Global clients, inbound bindings, and subscriptions'),
      icon: <TeamOutlined />,
    },
    {
      key: '/subscriptions',
      path: '/subscriptions',
      label: tx('订阅中心', 'Subscriptions'),
      subtitle: tx('管理订阅方案、分组、远程订阅与模板', 'Manage profiles, groups, remote subscriptions and templates'),
      icon: <SnippetsOutlined />,
    },
    {
      key: '/certificates',
      path: '/certificates',
      label: tx('证书管理', 'Certificates'),
      subtitle: tx('ACME 集中申请、自动续期与节点证书下发', 'Central ACME issuance (domain & IP) and node deployment'),
      icon: <SafetyCertificateOutlined />,
    },
    {
      key: '/settings',
      path: '/settings',
      label: tx('系统设置', 'Settings'),
      subtitle: tx('外观主题、安全加固、API/LDAP 与运维中心', 'Appearance, security, API tokens, LDAP, and backups'),
      icon: <SettingOutlined />,
    },
  ];
}

function safeRedirectTarget(raw: string | null): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//')) return '/overview';
  if (raw === '/' || raw.startsWith('/login')) return '/overview';
  return raw;
}

function LegacySingboxRouting() {
  const location = useLocation();
  const params = new URLSearchParams(location.search);
  params.set('core', 'sing-box');
  return <Navigate to={`/routing?${params.toString()}`} replace />;
}

function resolveNavKey(pathname: string): string {
  if (pathname === '/' || pathname.startsWith('/overview')) return '/overview';
  if (pathname.startsWith('/nodes')) return '/nodes';
  if (pathname.startsWith('/inbounds')) return '/inbounds';
  if (pathname.startsWith('/routing')) return '/routing';
  if (pathname.startsWith('/singbox-routing')) return '/routing';
  if (pathname.startsWith('/subscriptions')) return '/subscriptions';
  if (pathname.startsWith('/clients')) return '/clients';
  if (pathname.startsWith('/certificates')) return '/certificates';
  if (pathname.startsWith('/settings')) return '/settings';
  return '';
}

function isModifiedClick(event: MouseEvent): boolean {
  return event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0;
}

export default function App() {
  const { lang, toggleLang, tx } = useI18n();
  const qc = useQueryClient();
  const location = useLocation();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const screens = Grid.useBreakpoint();
  const isMobile = screens.md === false;

  const [themeConfig, setThemeConfig] = useState<ThemeConfig>(() => loadThemeConfig());
  const [systemPrefersDark, setSystemPrefersDark] = useState<boolean>(() => getSystemPrefersDark());
  const isDark = resolveIsDark(themeConfig.mode, systemPrefersDark);
  const [siderCollapsed, setSiderCollapsed] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [user, setUser] = useState<User | null>(null);
  const [booting, setBooting] = useState(true);
  const [wsConnected, setWsConnected] = useState(false);
  const routingDirtyRef = useRef(false);
  const handleRoutingDirtyChange = useCallback((dirty: boolean) => {
    routingDirtyRef.current = dirty;
  }, []);
  const allowPasswordAutofill = location.pathname === '/login' || location.pathname === '/settings';

  useEffect(() => {
    dayjs.locale(lang === 'en' ? 'en' : 'zh-cn');
  }, [lang]);

  const navRoutes = useMemo(() => buildNavRoutes(tx), [tx]);
  const activeNavKey = resolveNavKey(location.pathname);
  const activeRouteMeta = useMemo(
    () => navRoutes.find((r) => r.key === activeNavKey),
    [navRoutes, activeNavKey],
  );

  useEffect(() => {
    const mq = window.matchMedia?.('(prefers-color-scheme: dark)');
    if (!mq) return;
    const onChange = (e: MediaQueryListEvent) => setSystemPrefersDark(e.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  useEffect(() => {
    applyThemeToDocument(themeConfig, isDark);
    saveThemeConfig(themeConfig, isDark);
  }, [themeConfig, isDark]);

  const toggleDarkMode = () => {
    setThemeConfig((prev) => ({ ...prev, mode: isDark ? 'light' : 'dark' }));
  };

  const antdTheme = useMemo(() => buildAntdTheme(themeConfig, isDark), [themeConfig, isDark]);

  useEffect(() => {
    if (!user) {
      document.title = tx('登录 · MCUI 控制面板', 'Sign In · MCUI Panel');
      return;
    }
    document.title = activeRouteMeta ? `${activeRouteMeta.label} · MCUI` : tx('MCUI 控制面板', 'MCUI Panel');
  }, [user, activeRouteMeta, tx]);

  useEffect(() => {
    setMobileMenuOpen(false);
  }, [location.pathname, location.search]);

  useEffect(() => {
    if (allowPasswordAutofill) return;

    const selector = 'input, textarea, select';
    const isFormField = (el: Element) =>
      el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT';
    const markFields = (node: Node) => {
      if (node.nodeType !== 1) return;
      const el = node as Element;
      if (el.tagName === 'SVG' || el.tagName === 'svg' || el.namespaceURI === 'http://www.w3.org/2000/svg') return;
      if (isFormField(el)) el.setAttribute('data-bwignore', 'true');
      if (el.childElementCount > 0) {
        el.querySelectorAll(selector).forEach((field) => field.setAttribute('data-bwignore', 'true'));
      }
    };

    markFields(document.body);
    const observer = new MutationObserver((mutations) => {
      for (let i = 0; i < mutations.length; i += 1) {
        const added = mutations[i].addedNodes;
        for (let j = 0; j < added.length; j += 1) {
          markFields(added[j]);
        }
      }
    });
    observer.observe(document.body, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, [allowPasswordAutofill]);

  useEffect(() => {
    prefetchRoute(location.pathname);
    apiRequest<User>('/api/auth/me')
      .then((u) => {
        setUser(u);
        if (location.pathname === '/' || location.pathname.startsWith('/login')) {
          prefetchRoute(safeRedirectTarget(searchParams.get('redirect')));
        }
      })
      .catch(() => {
        setUser(null);
        void loadLoginView();
      })
      .finally(() => setBooting(false));

    const onUnauth = () => setUser(null);
    window.addEventListener('mcui:unauthorized', onUnauth);
    return () => window.removeEventListener('mcui:unauthorized', onUnauth);
  }, []);

  // Realtime WebSocket bridge for live node telemetry updates
  useEffect(() => {
    if (!user) {
      setWsConnected(false);
      return;
    }
    let closed = false;
    let ws: WebSocket | null = null;
    let retryTimer: number | undefined;

    const connect = () => {
      if (closed) return;
      let opened = false;
      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      ws = new WebSocket(`${proto}//${window.location.host}${withBasePath('/api/ws')}`);
      ws.onopen = () => {
        opened = true;
        if (!closed) setWsConnected(true);
      };
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data) as { type: string; data: NodeItem };
          if (msg.type.startsWith('node.') && msg.data?.id) {
            qc.setQueryData<NodeItem[]>(['nodes'], (prev) => {
              if (!prev) return prev;
              const idx = prev.findIndex((n) => n.id === msg.data.id);
              if (idx === -1) return [...prev, msg.data];
              const next = [...prev];
              next[idx] = msg.data;
              return next;
            });
            if (msg.type === 'node.online' || msg.type === 'node.offline') {
              qc.invalidateQueries({ queryKey: ['overview'] });
            }
          }
        } catch {
          // ignore non-json frames
        }
      };
      ws.onclose = () => {
        if (closed) return;
        setWsConnected(false);
        if (!opened) {
          apiRequest('/api/auth/me')
            .then(() => {
              if (!closed) {
                retryTimer = window.setTimeout(connect, 5000);
              }
            })
            .catch((e) => {
              if (e instanceof ApiError && e.status === 401) {
                window.dispatchEvent(new CustomEvent('mcui:unauthorized'));
                return;
              }
              if (!closed) {
                retryTimer = window.setTimeout(connect, 5000);
              }
            });
          return;
        }
        retryTimer = window.setTimeout(connect, 3000);
      };
    };

    connect();
    return () => {
      closed = true;
      setWsConnected(false);
      if (retryTimer) window.clearTimeout(retryTimer);
      ws?.close();
    };
  }, [user, qc]);

  const handleLogout = async () => {
    await apiRequest('/api/auth/logout', { method: 'POST' }).catch(() => {});
    setUser(null);
    qc.clear();
    navigate('/login', { replace: true });
  };

  const menuItems = useMemo(
    () =>
      navRoutes.map((item) => ({
        key: item.key,
        icon: item.icon,
        label: (
          <Link
            to={item.path}
            onMouseEnter={() => prefetchRoute(item.path)}
            onFocus={() => prefetchRoute(item.path)}
            onClick={(e) => {
              if (!isModifiedClick(e)) e.preventDefault();
            }}
          >
            {item.label}
          </Link>
        ),
      })),
    [navRoutes],
  );

  const guardNavigate = (target: string) => {
    if (routingDirtyRef.current && activeNavKey === '/routing' && resolveNavKey(target) !== '/routing') {
      Modal.confirm({
        title: tx('存在未保存的路由修改', 'Unsaved routing changes'),
        content: tx('离开当前页面将丢弃未保存的修改，是否继续？', 'Leaving this page will discard unsaved changes. Continue?'),
        okText: tx('放弃修改并离开', 'Discard & Leave'),
        cancelText: tx('继续编辑', 'Keep Editing'),
        okButtonProps: { danger: true },
        onOk: () => {
          routingDirtyRef.current = false;
          navigate(target);
          setMobileMenuOpen(false);
        },
      });
      return;
    }
    navigate(target);
    setMobileMenuOpen(false);
  };

  const renderNavBrand = (collapsed: boolean) => (
    <Link
      to="/overview"
      onClick={(e) => {
        if (!isModifiedClick(e)) {
          e.preventDefault();
          guardNavigate('/overview');
        }
      }}
      style={{
        height: 58,
        display: 'flex',
        alignItems: 'center',
        justifyContent: collapsed ? 'center' : 'flex-start',
        gap: 10,
        padding: collapsed ? '0 12px' : '0 18px',
        borderBottom: '1px solid var(--mcui-border)',
        textDecoration: 'none',
        color: 'inherit',
      }}
    >
      <BrandLogo size={30} />
      {!collapsed && (
        <div style={{ lineHeight: 1.15, overflow: 'hidden' }}>
          <Typography.Text strong style={{ fontSize: 15, letterSpacing: 0.3, display: 'block' }}>
            MCUI
          </Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 11, display: 'block' }}>
            Multi-Core Panel
          </Typography.Text>
        </div>
      )}
    </Link>
  );

  const renderMenu = (className: string, items: typeof menuItems) => (
    <Menu
      className={`mcui-nav-menu ${className}`}
      mode="inline"
      selectedKeys={activeNavKey ? [activeNavKey] : []}
      onClick={({ key, domEvent }) => {
        if (isModifiedClick(domEvent as MouseEvent)) return;
        guardNavigate(key);
      }}
      items={items}
    />
  );

  const renderNavigation = (collapsed: boolean) => (
    <nav className="mcui-nav">
      {renderNavBrand(collapsed)}
      {renderMenu('mcui-nav-main', menuItems.filter(item => item.key !== '/settings'))}
      {renderMenu('mcui-nav-footer', menuItems.filter(item => item.key === '/settings'))}
    </nav>
  );

  const loginRedirectTarget = safeRedirectTarget(searchParams.get('redirect'));
  const currentPathWithQuery = `${location.pathname}${location.search}`;
  const unauthLoginUrl =
    currentPathWithQuery && currentPathWithQuery !== '/' && !location.pathname.startsWith('/login')
      ? `/login?redirect=${encodeURIComponent(currentPathWithQuery)}`
      : '/login';

  return (
    <ConfigProvider
      locale={lang === 'en' ? enUS : zhCN}
      input={{ autoComplete: 'off' }}
      textArea={{ autoComplete: 'off' }}
      select={{ autoComplete: 'off' }}
      theme={antdTheme}
    >
      {booting ? (
        <div className="mcui-boot-screen">
          <BrandLogo size={44} shadow="0 10px 24px -8px var(--mcui-accent-shadow)" />
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            {tx('正在加载控制面板...', 'Loading MCUI Panel...')}
          </Typography.Text>
          <Spin size="small" />
        </div>
      ) : !user ? (
        <Suspense
          fallback={
            <div className="mcui-boot-screen">
              <BrandLogo size={44} shadow="0 10px 24px -8px var(--mcui-accent-shadow)" />
              <Spin size="small" />
            </div>
          }
        >
          <Routes>
            <Route
              path="/login"
              element={
                <LoginView
                  isDark={isDark}
                  onToggleTheme={toggleDarkMode}
                  onSuccess={(u) => {
                    setUser(u);
                    navigate(loginRedirectTarget, { replace: true });
                  }}
                />
              }
            />
            <Route path="*" element={<Navigate to={unauthLoginUrl} replace />} />
          </Routes>
        </Suspense>
      ) : (
        <WsStatusContext.Provider value={wsConnected}>
        <Layout style={{ minHeight: '100vh', background: 'var(--mcui-bg)' }}>
          {!isMobile && (
            <Layout.Sider
              className="mcui-sider"
              width={220}
              collapsedWidth={68}
              collapsible
              trigger={null}
              collapsed={siderCollapsed}
            >
              {renderNavigation(siderCollapsed)}
            </Layout.Sider>
          )}

          {isMobile && (
            <Drawer
              placement="left"
              size={240}
              open={mobileMenuOpen}
              onClose={() => setMobileMenuOpen(false)}
              styles={{ body: { padding: 0, background: 'var(--mcui-surface)' }, header: { display: 'none' } }}
            >
              {renderNavigation(false)}
            </Drawer>
          )}

          <Layout style={{ background: 'var(--mcui-bg)', minWidth: 0 }}>
            <Layout.Header className="mcui-header">
              <div className="mcui-header-left">
                <Tooltip
                  title={
                    isMobile
                      ? tx('打开导航菜单', 'Open navigation menu')
                      : siderCollapsed
                        ? tx('展开侧边栏', 'Expand sidebar')
                        : tx('收起侧边栏', 'Collapse sidebar')
                  }
                >
                  <Button
                    type="text"
                    style={{ flexShrink: 0 }}
                    aria-label={
                      isMobile
                        ? tx('打开导航菜单', 'Open navigation menu')
                        : siderCollapsed
                          ? tx('展开侧边栏', 'Expand sidebar')
                          : tx('收起侧边栏', 'Collapse sidebar')
                    }
                    icon={
                      isMobile ? (
                        <MenuOutlined />
                      ) : siderCollapsed ? (
                        <MenuUnfoldOutlined />
                      ) : (
                        <MenuFoldOutlined />
                      )
                    }
                    onClick={() => (isMobile ? setMobileMenuOpen(true) : setSiderCollapsed((c) => !c))}
                  />
                </Tooltip>
                <div className="mcui-header-title-wrap">
                  <Typography.Text strong className="mcui-header-title" style={{ fontSize: 14.5 }}>
                    {activeRouteMeta?.label ?? tx('MCUI 控制面板', 'MCUI Panel')}
                  </Typography.Text>
                  {!isMobile && activeRouteMeta?.subtitle && (
                    <Typography.Text type="secondary" className="mcui-header-subtitle" style={{ fontSize: 12 }}>
                      {activeRouteMeta.subtitle}
                    </Typography.Text>
                  )}
                </div>
              </div>

              <div className="mcui-header-right">
                <Tooltip title={wsConnected ? tx('WebSocket 实时状态推送已连接', 'WebSocket live updates connected') : tx('实时通道重连中', 'Reconnecting live channel')}>
                  {isMobile ? (
                    <span
                      className="mcui-status-dot-btn"
                      role="status"
                      aria-label={wsConnected ? tx('实时同步已连接', 'Live sync connected') : tx('实时通道重连中', 'Reconnecting live channel')}
                    >
                      <span className={`mcui-dot mcui-dot-sm ${wsConnected ? 'mcui-dot-online' : 'mcui-dot-warn'}`} />
                    </span>
                  ) : (
                    <span className="mcui-status-pill" role="status">
                      <span className={`mcui-dot ${wsConnected ? 'mcui-dot-online' : 'mcui-dot-warn'}`} />
                      {wsConnected ? tx('实时同步', 'Live') : tx('重连中', 'Syncing')}
                    </span>
                  )}
                </Tooltip>
                <Tooltip title={tx('切换界面语言 (中文 / English)', 'Switch language (中文 / English)')}>
                  <Button
                    type="text"
                    size="small"
                    icon={<GlobalOutlined />}
                    aria-label={tx('切换界面语言', 'Switch language')}
                    onClick={toggleLang}
                  >
                    {lang === 'en' ? 'EN' : '中'}
                  </Button>
                </Tooltip>
                <Tooltip title={isDark ? tx('切换浅色模式', 'Light mode') : tx('切换深色模式', 'Dark mode')}>
                  <Button
                    type="text"
                    icon={isDark ? <SunOutlined /> : <MoonOutlined />}
                    aria-label={isDark ? tx('切换浅色模式', 'Light mode') : tx('切换深色模式', 'Dark mode')}
                    onClick={toggleDarkMode}
                  />
                </Tooltip>
                <Typography.Text
                  strong
                  className="mcui-ellipsis"
                  style={{ fontSize: 13, maxWidth: isMobile ? 96 : 160 }}
                  title={user.username}
                >
                  {user.username}
                </Typography.Text>
                <Tooltip title={tx('退出登录', 'Sign out')}>
                  <Button
                    type="text"
                    icon={<LogoutOutlined />}
                    aria-label={tx('退出登录', 'Sign out')}
                    onClick={handleLogout}
                  />
                </Tooltip>
              </div>
            </Layout.Header>

            <Layout.Content className="mcui-content">
              <Suspense
                fallback={
                  <Card className="mcui-card" size="small">
                    <Skeleton active paragraph={{ rows: 6 }} />
                  </Card>
                }
              >
                <Routes>
                <Route path="/" element={<Navigate to="/overview" replace />} />
                <Route path="/login" element={<Navigate to={loginRedirectTarget} replace />} />
                <Route path="/overview" element={<OverviewPage />} />
                <Route path="/nodes" element={<NodesPage />} />
                <Route path="/nodes/batch-update" element={<AgentBatchPage />} />
                <Route path="/nodes/:nodeId" element={<NodesPage />} />
                <Route path="/inbounds" element={<InboundsPage />} />
                <Route
                  path="/routing"
                  element={<RoutingPage onDirtyChange={handleRoutingDirtyChange} />}
                />
                <Route path="/singbox-routing" element={<LegacySingboxRouting />} />
                <Route path="/subscriptions" element={<SubscriptionsPage />} />
                <Route path="/clients" element={<ClientsPage />} />
                <Route path="/certificates" element={<CertificatesPage />} />
                <Route
                  path="/settings"
                  element={
                    <SettingsPage
                      user={user}
                      themeConfig={themeConfig}
                      onChangeTheme={setThemeConfig}
                      onUserUpdated={setUser}
                      onPasswordChanged={() => {
                        setUser(null);
                        qc.clear();
                        navigate('/login', { replace: true });
                      }}
                    />
                  }
                />
                <Route
                  path="*"
                  element={
                    <Result
                      status="404"
                      title={tx('页面不存在', 'Page Not Found')}
                      subTitle={tx(`未找到路径 ${location.pathname}，请返回控制面板概览页。`, `Path ${location.pathname} was not found.`)}
                      extra={
                        <Button type="primary" onClick={() => navigate('/overview')}>
                          {tx('返回概览', 'Back to Overview')}
                        </Button>
                      }
                    />
                  }
                />
              </Routes>
              </Suspense>
            </Layout.Content>
          </Layout>
        </Layout>
        </WsStatusContext.Provider>
      )}
    </ConfigProvider>
  );
}
