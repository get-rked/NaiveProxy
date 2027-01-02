import React, { useEffect, useRef, useState } from "react";
import { Button, Layout, Menu, Space, Tag, Typography, Badge } from "antd";
import { ThemeControl } from "./PanelTheme";
import BrandLogo from "./BrandLogo";
import {
  MenuOutlined,
  CloseOutlined,
  AppstoreOutlined,
  TeamOutlined,
  GlobalOutlined,
  DatabaseOutlined,
  LogoutOutlined,
  ToolOutlined,
  LockOutlined,
  SafetyCertificateOutlined,
  HistoryOutlined,
  CloudDownloadOutlined,
  BellOutlined,
  SettingOutlined,
  DesktopOutlined,
  SendOutlined,
  BranchesOutlined,
  ClusterOutlined,
  SwapOutlined,
  BarChartOutlined,
} from "@ant-design/icons";
import type {
  Bundle,
  Conn,
  Status,
  UserMutation,
  ConnectionUpdate,
  AccountUpdate,
  ConnectionDiagnostics,
  PanelUser,
} from "../shared/models";
import { $ } from "../shared/api";
import {
  navigation,
  systemTools,
  navigationPage,
  expandActiveParent,
  initialOpenKeys,
} from "./navigation";
import type { MenuProps } from "antd";
const SystemToolPage = React.lazy(() => import("./SystemToolPage"));
const OverviewPage = React.lazy(
  () => import("../features/overview/OverviewPage"),
);
const ConnectionsPage = React.lazy(
  () => import("../features/connections/ConnectionsPage"),
);
const SettingsPage = React.lazy(
  () => import("../features/settings/SettingsPage"),
);
const UsersPage = React.lazy(() => import("../features/users/UsersPage"));
const BackupsPage = React.lazy(() => import("../features/backups/BackupsPage"));
const DiagnosticsPage = React.lazy(
  () => import("../features/diagnostics/DiagnosticsPage"),
);
const DecoySitesPage = React.lazy(
  () => import("../features/connections/DecoySitesPage"),
);
const ACLPage = React.lazy(() => import("../features/connections/ACLPage"));
const RoutingPage = React.lazy(
  () => import("../features/routing/ServerRouting"),
);
const SecurityPage = React.lazy(
  () => import("../features/security/SecurityPage"),
);
const AuditPage = React.lazy(() => import("../features/audit/AuditPage"));
const UpdatesPage = React.lazy(() => import("../features/updates/UpdatesPage"));
const NotificationsPage = React.lazy(
  () => import("../features/notifications/NotificationsPage"),
);
const { Header, Sider, Content } = Layout;
type Props = {
  status?: Status;
  users: PanelUser[];
  connections: Conn[];
  loading: boolean;
  diagnostic?: ConnectionDiagnostics;
  holder: React.ReactNode;
  onRefresh: () => void;
  onMutateUser: (
    mutation: UserMutation,
    progress?: (label: string) => void,
  ) => Promise<void>;
  onLoadUserLinks: (username: string) => Promise<Bundle>;
  onLoadUserSubscription: (username: string) => Promise<string>;
  onCheckTLS: () => void;
  onUpdateConnection: (
    values: ConnectionUpdate,
    progress: (label: string) => void,
  ) => Promise<boolean>;
  onSaveAccount: (values: AccountUpdate) => Promise<void>;
  onLogout: () => void;
};
const menuIcons: Record<string, React.ReactNode> = {
  overview: <AppstoreOutlined />,
  users: <TeamOutlined />,
  telegram: <SendOutlined />,
  route: <BranchesOutlined />,
  fleet: <ClusterOutlined />,
  traffic: <SwapOutlined />,
  statistics: <BarChartOutlined />,
  "domain-group": <GlobalOutlined />,
  acl: <LockOutlined />,
  routing: <GlobalOutlined />,
  "system-group": <DesktopOutlined />,
  security: <SafetyCertificateOutlined />,
  updates: <CloudDownloadOutlined />,
  diagnostics: <ToolOutlined />,
  audit: <HistoryOutlined />,
  backups: <DatabaseOutlined />,
  settings: <SettingOutlined />,
  notifications: <BellOutlined />,
};
const menuItems: MenuProps["items"] = navigation.map((item) => ({
  key: item.key,
  label: item.label,
  icon: menuIcons[item.key],
  children: item.children?.map((child) => ({
    key: child.key,
    label: child.label,
    icon: menuIcons[child.key],
  })),
}));
export default function AppShell(props: Props) {
  const [active, setActive] = useState(
    () => navigationPage(location.hash.slice(1)).key,
  );
  const [openKeys, setOpenKeys] = useState(() => initialOpenKeys(active));
  useEffect(() => {
    const onHashChange = () =>
      setActive(navigationPage(location.hash.slice(1)).key);
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);
  useEffect(() => {
    setOpenKeys((keys) => expandActiveParent(keys, active));
  }, [active]);
  const [unread, setUnread] = useState(0);
  const [collapsed, setCollapsed] = useState(
    () => window.matchMedia("(max-width: 991px)").matches,
  );
  const [narrow, setNarrow] = useState(
    () => window.matchMedia("(max-width: 991px)").matches,
  );
  useEffect(() => {
    if (!narrow || collapsed) return;
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape") setCollapsed(true);
    };
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [narrow, collapsed]);
  const noticeRequest = useRef(0);
  const refreshNotices = () => {
    if (document.hidden) return;
    const id = ++noticeRequest.current;
    void $<{ items: { read: boolean; active: boolean }[] }>("api/notifications")
      .then((v) => {
        if (id === noticeRequest.current)
          setUnread(v.items.filter((i) => !i.read && i.active).length);
      })
      .catch(() => undefined);
  };
  useEffect(() => {
    refreshNotices();
    const timer = window.setInterval(refreshNotices, 30000);
    return () => window.clearInterval(timer);
  }, []);
  const current = navigationPage(active).label;
  const tool = systemTools.find((item) => item.key === active);
  return (
    <>
      {props.holder}
      <Layout className="shell">
        {narrow && !collapsed && (
          <button
            className="atlas-nav-mask"
            aria-label="Закрыть боковое меню"
            onClick={() => setCollapsed(true)}
          />
        )}
        <Sider
          className="panel-sider"
          theme="dark"
          width={242}
          breakpoint="lg"
          collapsedWidth={0}
          collapsed={collapsed}
          onBreakpoint={(broken) => {
            setNarrow(broken);
            setCollapsed(broken);
          }}
          trigger={null}
        >
          <div className="brand">
            <BrandLogo />
          </div>
          {narrow && (
            <Button
              className="atlas-nav-close"
              type="text"
              aria-label="Закрыть боковое меню"
              icon={<CloseOutlined />}
              onClick={() => setCollapsed(true)}
            />
          )}
          <div className="workspace-label">РАБОЧЕЕ ПРОСТРАНСТВО</div>
          <Menu
            className="panel-navigation"
            theme="dark"
            mode="inline"
            inlineIndent={18}
            selectedKeys={[active]}
            openKeys={openKeys}
            onOpenChange={setOpenKeys}
            items={menuItems}
            onClick={({ key }) => {
              setActive(key);
              location.hash = key;
              if (narrow) setCollapsed(true);
            }}
          />
          <div className="sider-bottom">
            <Tag color="success">API подключено</Tag>
            <span>Администрирование</span>
          </div>
        </Sider>
        <Layout>
          <Header className="topbar">
            <div className="topbar-breadcrumb">
              <Button
                type="text"
                aria-label="Переключить боковое меню"
                aria-expanded={!collapsed}
                icon={<MenuOutlined />}
                onClick={() => setCollapsed((v) => !v)}
              />
              <span className="breadcrumb-prefix">Панель управления /</span>
              <Typography.Text strong>{current}</Typography.Text>
            </div>
            <Space wrap className="topbar-actions">
              <ThemeControl />
              <Badge count={unread} size="small">
                <Button
                  aria-label="Уведомления"
                  icon={<BellOutlined />}
                  onClick={() => {
                    setActive("notifications");
                    location.hash = "notifications";
                  }}
                />
              </Badge>
              <Button icon={<LogoutOutlined />} onClick={props.onLogout}>
                Выйти
              </Button>
            </Space>
          </Header>
          <Content className="content">
            <React.Suspense fallback={<div role="status">Загрузка…</div>}>
              {tool && (
                <SystemToolPage
                  tool={tool}
                  users={props.users}
                  refresh={props.onRefresh}
                />
              )}
              {active === "overview" && (
                <OverviewPage
                  status={props.status}
                  users={props.users.map((user) => user.username)}
                  connections={props.connections}
                  onRefresh={props.onRefresh}
                />
              )}
              {active === "users" && (
                <UsersPage
                  users={props.users}
                  loading={props.loading}
                  onMutate={props.onMutateUser}
                  onLoadLinks={props.onLoadUserLinks}
                  onLoadSubscription={props.onLoadUserSubscription}
                />
              )}
              {active === "connections" && (
                <ConnectionsPage
                  status={props.status}
                  connections={props.connections}
                  diagnostic={props.diagnostic}
                  onCheckTLS={props.onCheckTLS}
                  onUpdateConnection={props.onUpdateConnection}
                />
              )}
              {active === "decoys" && (
                <DecoySitesPage connections={props.connections} />
              )}
              {active === "acl" && <ACLPage />}
              {active === "routing" && <RoutingPage />}
              {active === "backups" && <BackupsPage />}
              {active === "diagnostics" && <DiagnosticsPage />}
              {active === "security" && <SecurityPage users={props.users} />}
              {active === "audit" && <AuditPage />}
              {active === "updates" && <UpdatesPage />}
              {active === "notifications" && (
                <NotificationsPage onRead={refreshNotices} />
              )}
              {active === "settings" && (
                <SettingsPage onSave={props.onSaveAccount} />
              )}
            </React.Suspense>
          </Content>
        </Layout>
      </Layout>
    </>
  );
}
