import {generatePassword} from "../../shared/password";
import { currentProxyPassword } from "./userDirectory";
import { UserExit } from "./UserExit";
import { $ } from "../../shared/api";
import React, { useEffect, useRef, useState } from "react";
import {
  singBoxProfileLinks,
  commonSubscriptionLink,
} from "./subscriptionLinks";
const makeQR = async (value: string, width: number) =>
  (await import("qrcode")).default.toDataURL(value, {
    width,
    margin: 4,
    errorCorrectionLevel: "M",
  });
import {
  Button,
  Card,
  Collapse,
  DatePicker,
  Divider,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Table,
  List,
  Grid,
  Tag,
  Typography,
  message,
  Tooltip,
  Popover,
  Progress,
  Switch,
  Segmented,
} from "antd";
import {
  CopyOutlined,
  PlusOutlined,
  LinkOutlined,
  EditOutlined,
  DeleteOutlined,
  ReloadOutlined,
  InfoCircleOutlined,
  UserOutlined,
  TeamOutlined,
  SearchOutlined,
  MobileOutlined,
  CheckCircleOutlined,
  ClockCircleOutlined,
} from "@ant-design/icons";
import dayjs, { Dayjs } from "dayjs";
import type {
  Bundle,
  PanelUser,
  UserMutation,
  UserPolicy,
} from "../../shared/models";
import { filterUsers, summarizeUsers, type UserFilter } from "./userDirectory";

type Props = {
  users: PanelUser[];
  loading: boolean;
  onMutate: (
    mutation: UserMutation,
    progress?: (label: string) => void,
  ) => Promise<void>;
  onLoadLinks: (username: string) => Promise<Bundle>;
  onLoadSubscription: (username: string) => Promise<string>;
};
type UserFormValues = {
  outbound?: string;
  username: string;
  password: string;
  expires?: Dayjs | null;
  limit?: number;
};
const GIGABYTE = 1024 ** 3;
const gigabytesToBytes = (value?: number) =>
  Number.isFinite(value) && value && value > 0
    ? Math.round(value * GIGABYTE)
    : 0;
const bytesToGigabytes = (value: number) =>
  value > 0 ? Number((value / GIGABYTE).toFixed(2)) : 0;
const formatBytes = (value: number) => {
  if (!Number.isFinite(value) || value <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let amount = value,
    index = 0;
  while (amount >= 1024 && index < units.length - 1) {
    amount /= 1024;
    index++;
  }
  return amount.toFixed(index === 0 ? 0 : 1) + " " + units[index];
};
const policyFor = (
  user: PanelUser,
  patch: Partial<UserPolicy>,
): UserPolicy => ({
  expires_at: patch.expires_at ?? user.expires_at ?? "",
  traffic_limit_bytes:
    patch.traffic_limit_bytes ?? user.traffic_limit_bytes ?? 0,
  disabled: patch.disabled ?? user.disabled ?? false,
});
const lastConnectionFor = (user: PanelUser) => {
  const devices = [...(user.active_device_details || [])].sort(
    (a, b) => Date.parse(b.last_seen || "") - Date.parse(a.last_seen || ""),
  );
  const device = devices[0];
  return {
    last_seen: device?.last_seen || user.last_seen || "",
    remote_ip: device?.remote_ip || user.last_remote_ip || "",
    user_agent: device?.user_agent || user.last_user_agent || "",
    country: device?.country || user.last_country || "",
    region: device?.region || user.last_region || "",
    city: device?.city || user.last_city || "",
    asn: device?.asn || user.last_asn || 0,
    as_organization: device?.as_organization || user.last_as_organization || "",
  };
};
export default function UsersPage({
  users,
  loading,
  onMutate,
  onLoadLinks,
  onLoadSubscription,
}: Props) {
  const [createOpen, setCreateOpen] = useState(false),
    [linkUser, setLinkUser] = useState(""),
    [editUser, setEditUser] = useState<PanelUser>(),
    [deviceUser, setDeviceUser] = useState<PanelUser>();
  const [bundle, setBundle] = useState<Bundle>(),
    [subscriptionURL, setSubscriptionURL] = useState("");
  const [subscriptionQR, setSubscriptionQR] = useState(""),
    [singBoxQR, setSingBoxQR] = useState("");
  const [singBoxJSON, setSingBoxJSON] = useState("");
  const linkRequest = useRef(0);
  const [query, setQuery] = useState(""),
    [filter, setFilter] = useState<UserFilter>("all"),
    [tablePage, setTablePage] = useState(1);
  const [saving, setSaving] = useState(false),
    [phase, setPhase] = useState("");
  const summary = React.useMemo(() => summarizeUsers(users), [users]);
  const visibleUsers = React.useMemo(
    () => filterUsers(users, query, filter),
    [users, query, filter],
  );
  useEffect(() => {
    if (!deviceUser) return;
    const name = deviceUser.username;
    const controller = new AbortController();
    $<Pick<PanelUser, "active_device_details">>(
      "api/users/" + encodeURIComponent(name) + "/devices",
      { signal: controller.signal },
    )
      .then((details) => {
        if (!controller.signal.aborted)
          setDeviceUser((old) =>
            old?.username === name ? { ...old, ...details } : old,
          );
      })
      .catch(() => {
        if (!controller.signal.aborted)
          message.warning("Не удалось обновить сведения об устройствах");
      });
    return () => controller.abort();
  }, [deviceUser?.username]);
  const [userForm] = Form.useForm(),
    [editForm] = Form.useForm();
  async function createUser(v: UserFormValues) {
    if (saving) return;
    setPhase("Сохранение…");
    setSaving(true);
    try {
      const username = v.username.trim();
      const policy = {
        username,
        expires_at: v.expires?.toISOString() || "",
        traffic_limit_bytes: gigabytesToBytes(v.limit),
      };
      await onMutate(
        {
          action: "create",
          payload: {
            ...policy,
            password: v.password,
            disabled: false,
            outbound: v.outbound,
          },
        },
        setPhase,
      );
      setCreateOpen(false);
      userForm.resetFields();
    } catch {
    } finally {
      setSaving(false);
    }
  }
  async function updatePolicy(
    user: PanelUser,
    patch: Partial<UserPolicy>,
    username = user.username,
  ) {
    const changes: Partial<UserPolicy> = {};
    if (patch.disabled !== undefined && patch.disabled !== user.disabled)
      changes.disabled = patch.disabled;
    if (
      patch.expires_at !== undefined &&
      patch.expires_at !== (user.expires_at || "")
    )
      changes.expires_at = patch.expires_at;
    if (
      patch.traffic_limit_bytes !== undefined &&
      patch.traffic_limit_bytes !== user.traffic_limit_bytes
    )
      changes.traffic_limit_bytes = patch.traffic_limit_bytes;
    if (Object.keys(changes).length)
      await onMutate({
        action: "update",
        payload: {
          username,
          policy_revision: user.policy_revision,
          ...changes,
        },
      });
  }
  const swipe = useRef<{x:number;y:number;user:string}|null>(null);
  const editRequest = useRef(0),
    savedPassword = useRef("");
  const [passwordLoading, loadPassword] = useState(false),
    [passwordError, passwordFailed] = useState(false);
  function closeEdit() {
    editRequest.current++;
    savedPassword.current = "";
    setEditUser(undefined);
    editForm.resetFields();
    loadPassword(false);
    passwordFailed(false);
  }
  async function startEdit(r: PanelUser) {
    const request = ++editRequest.current;
    savedPassword.current = "";
    loadPassword(true);
    passwordFailed(false);
    setEditUser(r);
    editForm.setFieldsValue({
      username: r.username,
      password: "",
      expires: r.expires_at ? dayjs(r.expires_at) : null,
      limit: bytesToGigabytes(r.traffic_limit_bytes || 0),
    });
    try {
      editForm.setFields([
        { name: "limit", touched: false },
        { name: "expires", touched: false },
      ]);
      const links = await $<Pick<Bundle, "naive_link">>(
        "api/users/" + encodeURIComponent(r.username) + "/edit",
      );
      if (editRequest.current !== request) return;
      savedPassword.current = currentProxyPassword(
        links.naive_link,
        r.username,
      );
      editForm.setFieldValue("password", savedPassword.current);
    } catch {
      if (editRequest.current === request) passwordFailed(true);
    } finally {
      if (editRequest.current === request) loadPassword(false);
    }
  }
  async function editUserSubmit(v: {
    outbound?: string;
    username: string;
    password?: string;
    expires?: Dayjs | null;
    limit?: number;
  }) {
    if (!editUser || saving || passwordLoading) return;
    const password =
      v.password !== savedPassword.current ? v.password : undefined;
    setPhase("Сохранение…");
    setSaving(true);
    try {
      const oldUsername = editUser.username,
        newUsername = v.username.trim();
      const new_username =
        newUsername !== oldUsername ? newUsername : undefined;
      const changedRoute = editForm.isFieldTouched("outbound");
      const policy = policyFor(editUser, {
        expires_at: editForm.isFieldTouched("expires")
          ? v.expires?.toISOString() || ""
          : editUser.expires_at,
        traffic_limit_bytes: editForm.isFieldTouched("limit")
          ? gigabytesToBytes(v.limit)
          : editUser.traffic_limit_bytes,
      });
      if (new_username || password !== undefined || changedRoute) {
        await onMutate(
          {
            action: "edit",
            payload: {
              ...policy,
              policy_revision: editUser.policy_revision,
              username: oldUsername,
              new_username,
              password,
              outbound: changedRoute ? v.outbound : undefined,
            },
          },
          setPhase,
        );
      } else if (
        policy.expires_at !== (editUser.expires_at || "") ||
        policy.traffic_limit_bytes !== editUser.traffic_limit_bytes
      ) {
        await updatePolicy(editUser, policy);
      }
      closeEdit();
    } catch {
    } finally {
      setSaving(false);
    }
  }
  async function showLinks(username: string) {
    const request = ++linkRequest.current;
    setLinkUser(username);
    setBundle(undefined);
    setSubscriptionURL("");
    setSubscriptionQR("");
    setSingBoxQR("");
    setSingBoxJSON("");
    try {
      const [nextBundle, nextSubscription] = await Promise.all([
        onLoadLinks(username),
        onLoadSubscription(username),
      ]);
      if (request !== linkRequest.current) return;
      const { profileURL } = singBoxProfileLinks(nextSubscription, username);
      setBundle(nextBundle);
      setSubscriptionURL(nextSubscription);
      const response = await fetch(profileURL, {
        headers: { Accept: "application/json" },
        credentials: "same-origin",
        cache: "no-store",
      });
      if (!response.ok) throw new Error("Не удалось загрузить JSON sing-box");
      const config = await response.json();
      if (request === linkRequest.current)
        setSingBoxJSON(JSON.stringify(config, null, 2));
    } catch (e) {
      if (request === linkRequest.current)
        message.error(e instanceof Error ? e.message : "Ссылки недоступны");
    }
  }
  async function copy(value: string) {
    try {
      await navigator.clipboard.writeText(value);
      message.success("Ссылка скопирована");
    } catch {
      message.error("Не удалось скопировать ссылку");
    }
  }
  const { profileURL: singBoxSubscriptionURL, importURL: singBoxImportURL } =
    singBoxProfileLinks(subscriptionURL, linkUser);
  const selectedSubscription = commonSubscriptionLink(
    subscriptionURL,
    linkUser,
  );
  useEffect(() => {
    let active = true;
    setSubscriptionQR("");
    if (selectedSubscription) {
      makeQR(selectedSubscription, 320)
        .then((value) => {
          if (active) setSubscriptionQR(value);
        })
        .catch(() => {
          if (active) setSubscriptionQR("");
        });
    }
    return () => {
      active = false;
    };
  }, [selectedSubscription]);
  useEffect(() => {
    let active = true;
    setSingBoxQR("");
    if (singBoxImportURL) {
      makeQR(singBoxImportURL, 320)
        .then((value) => {
          if (active) setSingBoxQR(value);
        })
        .catch(() => {
          if (active) setSingBoxQR("");
        });
    }
    return () => {
      active = false;
    };
  }, [singBoxImportURL]);
  const domain = bundle?.naive_link.match(/@([^:/?]+)/)?.[1] || "—";
  const transport = bundle?.naive_link.startsWith("naive+https://")
    ? "HTTPS / HTTP/2"
    : "—";
  const linkFields = bundle
    ? [
        {
          key: "naive",
          title: "NaiveProxy",
          value: bundle.naive_link,
          qr: bundle.naive_qr,
          hint: "Подключение NaiveProxy по HTTPS / HTTP/2.",
        },
        {
          key: "shadowrocket",
          title: "Shadowrocket",
          value: bundle.shadowrocket_link,
          qr: bundle.shadowrocket_qr,
          hint: "Для Shadowrocket используется HTTPS / HTTP/2.",
        },
      ]
    : [];
  const small = Grid.useBreakpoint().md === false;
  const columns = [
    {
      title: "Действия",
      key: "actions",
      width: 200,
      render: (_: unknown, r: PanelUser) => (
        <Space size={4} className="user-row-actions">
          <Tooltip title="Ссылка и QR-код">
            <Button
              aria-label="Ссылка и QR-код"
              type="text"
              size="small"
              icon={<LinkOutlined />}
              onClick={() => void showLinks(r.username)}
            />
          </Tooltip>
          <Popover
            trigger="click"
            placement="bottomLeft"
            content={
              <div className="user-info-popover">
                <Typography.Text strong>{r.username}</Typography.Text>
                <div>
                  <span>Статус</span>
                  <b>
                    {r.disabled
                      ? "Отключён"
                      : r.online
                        ? "В сети"
                        : "Не в сети"}
                  </b>
                </div>
                <div>
                  <span>Активные сессии</span>
                  <b>{r.active_sessions}</b>
                </div>
                <div>
                  <span>Последнее подключение</span>
                  <b>
                    {r.last_seen
                      ? new Date(r.last_seen).toLocaleString("ru-RU")
                      : "Нет данных"}
                  </b>
                </div>
                <div>
                  <span>IP клиента</span>
                  <b>{r.last_remote_ip || "Не определён"}</b>
                </div>
                <div>
                  <span>Клиентское приложение</span>
                  <b>{r.last_user_agent || "Нет данных"}</b>
                </div>
              </div>
            }
          >
            <Tooltip title="Информация о пользователе">
              <Button
                aria-label="Информация о пользователе"
                type="text"
                size="small"
                icon={<InfoCircleOutlined />}
              />
            </Tooltip>
          </Popover>
          <Popconfirm
            title={"Сбросить счётчик трафика пользователя " + r.username + "?"}
            description="Отправленный и полученный трафик будут обнулены."
            onConfirm={() =>
              onMutate({
                action: "reset-traffic",
                payload: { username: r.username },
              })
            }
          >
            <Tooltip title="Сбросить трафик">
              <Button
                aria-label="Сбросить трафик"
                type="text"
                size="small"
                icon={<ReloadOutlined />}
              />
            </Tooltip>
          </Popconfirm>
          <Tooltip title="Изменить">
            <Button
              aria-label="Изменить"
              type="text"
              size="small"
              icon={<EditOutlined />}
              onClick={() => void startEdit(r)}
            />
          </Tooltip>
          <Popconfirm
            title={"Удалить пользователя " + r.username + "?"}
            onConfirm={() =>
              onMutate({ action: "delete", payload: { username: r.username } })
            }
          >
            <Tooltip title="Удалить">
              <Button
                aria-label="Удалить пользователя"
                type="text"
                danger
                size="small"
                icon={<DeleteOutlined />}
              />
            </Tooltip>
          </Popconfirm>
        </Space>
      ),
    },
    {
      title: "Включён",
      key: "enabled",
      width: 84,
      align: "center" as const,
      render: (_: unknown, r: PanelUser) => (
        <Switch
          aria-label={"Включён: " + r.username}
          size="small"
          checked={!r.disabled}
          onChange={(checked) => void updatePolicy(r, { disabled: !checked })}
        />
      ),
    },
    {
      title: "В сети",
      key: "online",
      width: 92,
      align: "center" as const,
      render: (_: unknown, r: PanelUser) => (
        <Tag className={r.online ? "user-online-tag" : "user-offline-tag"}>
          <span className="atlas-status-dot" />
          {r.online ? "В сети" : "Не в сети"}
        </Tag>
      ),
    },
    {
      title: "Клиент",
      dataIndex: "username",
      key: "username",
      width: 180,
      render: (v: string) => (
        <div className="atlas-user-identity">
          <span className="atlas-user-avatar" aria-hidden="true">
            {v.slice(0, 2).toUpperCase()}
          </span>
          <Typography.Text strong className="user-client-name">
            {v}
          </Typography.Text>
        </div>
      ),
    },
    {
      title: "Трафик",
      key: "traffic",
      width: 270,
      render: (_: unknown, r: PanelUser) => {
        const unlimited = !r.traffic_limit_bytes;
        const percent = unlimited
          ? 0
          : Math.min(100, (r.used_bytes / r.traffic_limit_bytes) * 100);
        return (
          <Tooltip
            placement="top"
            title={
              <div className="user-traffic-tooltip">
                <div>↑ Отправлено: {formatBytes(r.uploaded_bytes || 0)}</div>
                <div>↓ Получено: {formatBytes(r.downloaded_bytes || 0)}</div>
              </div>
            }
          >
            <div className="user-traffic-cell">
              <div className="user-traffic-total">
                {formatBytes(r.used_bytes)}{" "}
                <span>
                  / {unlimited ? "∞" : formatBytes(r.traffic_limit_bytes)}
                </span>
              </div>
              {unlimited ? (
                <span className="atlas-unlimited">Без лимита</span>
              ) : (
                <Progress
                  percent={percent}
                  showInfo={false}
                  size="small"
                  strokeColor="var(--atlas-accent)"
                  trailColor="var(--atlas-line)"
                />
              )}
            </div>
          </Tooltip>
        );
      },
    },
    {
      title: "Устройство",
      key: "device",
      width: 140,
      align: "center" as const,
      render: (_: unknown, r: PanelUser) => (
        <Button
          className="atlas-device-button"
          size="small"
          icon={<MobileOutlined />}
          aria-label={"Устройства и последнее подключение: " + r.username}
          onClick={() => setDeviceUser(r)}
        >
          {r.active_devices ?? 0}
        </Button>
      ),
    },
    {
      title: "Остаток",
      key: "remaining",
      width: 110,
      align: "center" as const,
      render: (_: unknown, r: PanelUser) => (
        <span className="user-metric-pill">
          {r.traffic_limit_bytes
            ? formatBytes(Math.max(0, r.traffic_limit_bytes - r.used_bytes))
            : "∞"}
        </span>
      ),
    },
    {
      title: "Длительность",
      key: "duration",
      width: 130,
      align: "center" as const,
      render: (_: unknown, r: PanelUser) => (
        <span className="user-metric-pill">
          {r.expires_at
            ? (() => {
                const ms = new Date(r.expires_at).getTime() - Date.now();
                if (ms <= 0) return "Истёк";
                const days = Math.ceil(ms / 86400000);
                return days + " дн.";
              })()
            : "∞"}
        </span>
      ),
    },
  ];
  return (
    <>
      <div className="page-heading">
        <div>
          <Typography.Title level={3}>Пользователи</Typography.Title>
          <Typography.Text type="secondary">
            Учётные записи, активные сессии, срок действия и лимиты трафика
          </Typography.Text>
        </div>
        <Button
          type="primary"
          icon={<PlusOutlined />}
          onClick={() => setCreateOpen(true)}
        >
          Добавить пользователя
        </Button>
      </div>
      <div className="atlas-user-summary">
        {[
          {
            label: "Пользователи",
            value: summary.total,
            icon: <TeamOutlined />,
          },
          {
            label: "В сети",
            value: summary.online,
            icon: <CheckCircleOutlined />,
          },
          { label: "Включены", value: summary.enabled, icon: <UserOutlined /> },
          {
            label: "Активные устройства",
            value: summary.devices,
            icon: <MobileOutlined />,
          },
        ].map((item) => (
          <div className="atlas-summary-tile" key={item.label}>
            <span className="atlas-tile-icon">{item.icon}</span>
            <div>
              <span>{item.label}</span>
              <strong>{item.value}</strong>
            </div>
          </div>
        ))}
      </div>
      <Card className="users-table-card atlas-table-card">
        <div className="atlas-table-toolbar">
          <div>
            <strong>Список пользователей</strong>
            <small>
              Показано {visibleUsers.length} из {users.length}
            </small>
          </div>
          <div className="atlas-table-filters">
            <Segmented<UserFilter>
              aria-label="Фильтр пользователей"
              value={filter}
              onChange={(v) => {
                setFilter(v);
                setTablePage(1);
              }}
              options={[
                { label: "Все", value: "all" },
                { label: "В сети", value: "online" },
                { label: "Не в сети", value: "offline" },
                { label: "Отключены", value: "disabled" },
              ]}
            />
            <Input
              aria-label="Поиск по логину"
              prefix={<SearchOutlined />}
              placeholder="Поиск по логину"
              allowClear
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setTablePage(1);
              }}
            />
          </div>
        </div>
        {small ? <List<PanelUser>
          dataSource={visibleUsers}
          loading={loading}
          pagination={{pageSize:10,showSizeChanger:false}}
          renderItem={u=><List.Item key={u.username}>
            <Card size="small" style={{width:"100%",touchAction:"pan-y pinch-zoom"}}
              onTouchStart={e=>{
                swipe.current=null;
                if(e.touches.length!==1||(e.target as HTMLElement).closest("a,button,input,select,[role=button]"))return;
                const point=e.touches[0];
                swipe.current={x:point.clientX,y:point.clientY,user:u.username};
              }}
              onTouchCancel={()=>{swipe.current=null}}
              onTouchEnd={e=>{
                const start=swipe.current;
                swipe.current=null;
                if(!start||start.user!==u.username||e.touches.length||!e.changedTouches.length)return;
                const end=e.changedTouches[0];
                if(start.x-end.clientX>=90&&Math.abs(start.y-end.clientY)<35&&!loading&&!editUser)void startEdit(u);
              }}
              title={u.username} extra={columns[1].render(u.username,u)}>
              <Space direction="vertical" style={{width:"100%"}}>
                <Space>{columns[2].render(u.username,u)}{columns[5].render(u.username,u)}</Space>
                {columns[4].render(u.username,u)}
                <div>Остаток · {columns[6].render(u.username,u)}</div>
                <div>Срок · {columns[7].render(u.username,u)}</div>
                {columns[0].render(u.username,u)}
              </Space>
            </Card>
          </List.Item>}
        /> : <Table
          className="users-table"
          rowKey="username"
          loading={loading}
          dataSource={visibleUsers}
          pagination={{
            current: Math.min(
              tablePage,
              Math.max(1, Math.ceil(visibleUsers.length / 10)),
            ),
            pageSize: 10,
            onChange: setTablePage,
            showSizeChanger: false,
            showTotal: (total) => "Всего: " + total,
          }}
          columns={[
            columns[3],
            columns[1],
            columns[2],
            ...columns.slice(4),
            columns[0],
          ]}
          scroll={{ x: 1280 }}
          locale={{
            emptyText: users.length
              ? "Нет пользователей по выбранным условиям"
              : "Пользователей пока нет",
          }}
        />}
      </Card>
      <Modal
        centered
        forceRender
        className="atlas-user-modal"
        width={560}
        closable={!saving}
        title={
          <div className="atlas-dialog-title">
            <span className="atlas-tile-icon">
              <PlusOutlined />
            </span>
            <div>
              Новый пользователь<small>Создание учётной записи</small>
            </div>
          </div>
        }
        open={createOpen}
        onCancel={() => {
          if (!saving) {
            setCreateOpen(false);
            userForm.resetFields();
          }
        }}
        maskClosable={!saving}
        keyboard={!saving}
        footer={
          <div className="atlas-dialog-footer">
            <Button
              disabled={saving}
              onClick={() => {
                setCreateOpen(false);
                userForm.resetFields();
              }}
            >
              Отмена
            </Button>
            <Button
              type="primary"
              loading={saving}
              onClick={() => userForm.submit()}
            >
              {saving ? phase : "Создать пользователя"}
            </Button>
          </div>
        }
      >
        <Form
          form={userForm}
          layout="vertical"
          onFinish={createUser}
          disabled={saving}
          className="atlas-form"
        >
          <div className="atlas-form-section">
            <h3>
              <UserOutlined /> Учётные данные
            </h3>
            <p>Логин и пароль для подключения к прокси.</p>
            <Form.Item
              name="username"
              label="Логин"
              rules={[{ required: true, pattern: /^[A-Za-z0-9._-]{1,64}$/ }]}
            >
              <Input />
            </Form.Item>
            <Form.Item label="Пароль" required>
              <Space.Compact style={{ width: "100%" }}>
                <Form.Item
                  name="password"
                  noStyle
                  rules={[{ required: true, min: 12, max: 128 }]}
                >
                  <Input aria-label="Пароль" autoComplete="new-password" />
                </Form.Item>
                <Button
                  aria-label="Сгенерировать пароль"
                  title="Сгенерировать случайный пароль"
                  icon={<ReloadOutlined />}
                  onClick={() =>
                    userForm.setFieldsValue({ password: generatePassword() })
                  }
                />
              </Space.Compact>
            </Form.Item>
            {createOpen && <UserExit />}
          </div>
          <div className="atlas-form-section">
            <h3>
              <ClockCircleOutlined /> Ограничения доступа
            </h3>
            <p>Необязательные срок действия и лимит трафика.</p>
            <Form.Item name="expires" label="Действует до (необязательно)">
              <DatePicker showTime style={{ width: "100%" }} />
            </Form.Item>
            <Form.Item
              name="limit"
              label="Лимит трафика, ГБ"
              initialValue={0}
              extra="0 — без ограничения; 1 ГБ = 1024 МБ"
            >
              <InputNumber
                min={0}
                step={0.1}
                precision={2}
                style={{ width: "100%" }}
              />
            </Form.Item>
          </div>
        </Form>
      </Modal>
      <Modal
        centered
        forceRender
        className="atlas-user-modal"
        width={560}
        closable={!saving}
        title={
          <div className="atlas-dialog-title">
            <span className="atlas-tile-icon">
              <EditOutlined />
            </span>
            <div>
              Изменить пользователя<small>{editUser?.username}</small>
            </div>
          </div>
        }
        open={!!editUser}
        onCancel={() => {
          if (!saving) {
            closeEdit();
          }
        }}
        maskClosable={!saving}
        keyboard={!saving}
        footer={
          <div className="atlas-dialog-footer">
            <Button
              disabled={saving}
              onClick={() => {
                closeEdit();
              }}
            >
              Отмена
            </Button>
            <Button
              type="primary"
              loading={saving}
              disabled={passwordLoading}
              onClick={() => editForm.submit()}
            >
              {saving ? phase : "Сохранить изменения"}
            </Button>
          </div>
        }
      >
        <Form
          form={editForm}
          layout="vertical"
          onFinish={editUserSubmit}
          disabled={saving || passwordLoading}
          className="atlas-form"
        >
          <div className="atlas-form-section">
            <h3>
              <UserOutlined /> Учётные данные
            </h3>
            <p>
              {passwordLoading
                ? "Загрузка пароля…"
                : passwordError
                  ? "Не удалось загрузить текущий пароль. Пустое поле оставит его без изменений."
                  : "Новый пароль начнёт действовать после сохранения."}
            </p>
            <Form.Item
              name="username"
              label="Логин"
              rules={[{ required: true, pattern: /^[A-Za-z0-9._-]{1,64}$/ }]}
            >
              <Input />
            </Form.Item>
            <Form.Item label="Пароль">
              <Space.Compact style={{ width: "100%" }}>
                <Form.Item
                  name="password"
                  noStyle
                  rules={[{ required: !passwordError, min: 12, max: 128 }]}
                >
                  <Input aria-label="Пароль" autoComplete="new-password" />
                </Form.Item>
                <Button
                  disabled={passwordLoading || saving}
                  aria-label="Сгенерировать пароль"
                  title="Сгенерировать случайный пароль"
                  icon={<ReloadOutlined />}
                  onClick={() =>
                    editForm.setFieldsValue({ password: generatePassword() })
                  }
                />
              </Space.Compact>
            </Form.Item>
            {editUser && <UserExit user={editUser.username} />}
          </div>
          <div className="atlas-form-section">
            <h3>
              <ClockCircleOutlined /> Ограничения доступа
            </h3>
            <p>Управление сроком и объёмом трафика.</p>
            <Form.Item name="expires" label="Действует до (пусто — без срока)">
              <DatePicker showTime allowClear style={{ width: "100%" }} />
            </Form.Item>
            <Form.Item
              name="limit"
              label="Лимит трафика, ГБ"
              extra="0 — без ограничения"
            >
              <InputNumber
                min={0}
                step={0.1}
                precision={2}
                style={{ width: "100%" }}
              />
            </Form.Item>
          </div>
        </Form>
      </Modal>
      <Modal
        className="atlas-detail-modal"
        title={"Последнее подключение — " + (deviceUser?.username || "")}
        open={!!deviceUser}
        onCancel={() => setDeviceUser(undefined)}
        footer={
          <Button onClick={() => setDeviceUser(undefined)}>Закрыть</Button>
        }
        width={560}
      >
        {deviceUser
          ? (() => {
              const connection = lastConnectionFor(deviceUser);
              return (
                <div className="user-info-popover atlas-details-grid">
                  <div>
                    <span>Дата и время</span>
                    <b>
                      {connection.last_seen
                        ? new Date(connection.last_seen).toLocaleString("ru-RU")
                        : "Нет данных"}
                    </b>
                  </div>
                  <div>
                    <span>IP-адрес</span>
                    <b>{connection.remote_ip || "Нет данных"}</b>
                  </div>
                  <div>
                    <span>Местоположение</span>
                    <b>
                      {[connection.city, connection.region, connection.country]
                        .filter(Boolean)
                        .join(", ") || "Нет данных"}
                    </b>
                  </div>
                  <div>
                    <span>ASN</span>
                    <b>
                      {connection.asn ? "AS" + connection.asn : "Нет данных"}
                    </b>
                  </div>
                  <div>
                    <span>Провайдер</span>
                    <b>{connection.as_organization || "Нет данных"}</b>
                  </div>
                  <div>
                    <span>User-Agent</span>
                    <b>{connection.user_agent || "Нет данных"}</b>
                  </div>
                </div>
              );
            })()
          : null}
      </Modal>
      <Modal
        className="connection-links-modal"
        title={"Ссылки подключения — " + linkUser}
        open={!!linkUser}
        onCancel={() => {
          linkRequest.current++;
          setLinkUser("");
          setBundle(undefined);
          setSubscriptionURL("");
          setSubscriptionQR("");
          setSingBoxQR("");
          setSingBoxJSON("");
        }}
        footer={null}
        width={500}
        destroyOnClose
      >
        {!bundle ? (
          <Typography.Text type="secondary">
            Загружаем ссылки и QR-коды…
          </Typography.Text>
        ) : (
          <div className="connection-links-content">
            <div className="atlas-link-details">
              <div>
                <small>Домен подключения</small>
                <strong>{domain}</strong>
              </div>
              <div>
                <small>Транспорт NaiveProxy</small>
                <strong>{transport}</strong>
              </div>
            </div>
            <Divider />
            <div className="connection-link-field atlas-subscription">
              <Typography.Text strong>Общая подписка</Typography.Text>
              <Input readOnly value={selectedSubscription} />
              <Typography.Text
                type="secondary"
                className="connection-link-hint"
              >
                Общий QR-код для sing-box и Shadowrocket. При сканировании
                обычной камерой открывается страница скачивания конфигураций.
                Отдельные QR-коды приложений доступны ниже.
              </Typography.Text>
              {subscriptionQR ? (
                <img
                  className="qr-image subscription-qr"
                  src={subscriptionQR}
                  alt="QR-код общей подписки"
                />
              ) : (
                <Typography.Text type="secondary">
                  QR-код пока недоступен. Можно скопировать ссылку.
                </Typography.Text>
              )}
              <Button
                type="primary"
                block
                icon={<CopyOutlined />}
                disabled={!selectedSubscription}
                onClick={() => void copy(selectedSubscription)}
              >
                Скопировать ссылку общей подписки
              </Button>
              {typeof navigator.share==="function" && selectedSubscription &&
               <Button block onClick={()=>void navigator.share({text:selectedSubscription}).catch(e=>{if(e.name!=="AbortError")message.error("Не удалось поделиться")})}>Поделиться подпиской</Button>}
            </div>
            <Divider />
            <Collapse
              className="connection-link-qr"
              items={[
                ...linkFields.map((c) => ({
                  key: c.key,
                  label: "Подключение " + c.title,
                  children: (
                    <div className="connection-link-field">
                      <Input readOnly value={c.value} />
                      <Typography.Text
                        type="secondary"
                        className="connection-link-hint"
                      >
                        {c.hint}
                      </Typography.Text>
                      <img
                        className="qr-image"
                        src={"data:image/png;base64," + c.qr}
                        alt={"QR " + c.title}
                      />
                      <Button
                        block
                        icon={<CopyOutlined />}
                        onClick={() => void copy(c.value)}
                      >
                        Скопировать ссылку {c.title}
                      </Button>
                    </div>
                  ),
                })),
                {
                  key: "sing-box",
                  label: "Подключение sing-box (JSON)",
                  children: (
                    <div className="connection-link-field">
                      <Input readOnly value={singBoxImportURL} />
                      <Typography.Text
                        type="secondary"
                        className="connection-link-hint"
                      >
                        QR и ссылка открывают импорт удалённого профиля
                        sing-box. Приложение загрузит JSON-конфигурацию по
                        защищённому адресу подписки. Naive outbound поверх TLS и
                        HTTP/2; QUIC / HTTP/3 отключён. Профиль рассчитан на
                        sing-box 1.14.
                      </Typography.Text>
                      {singBoxQR ? (
                        <img
                          className="qr-image subscription-qr"
                          src={singBoxQR}
                          alt="QR-код импорта sing-box"
                        />
                      ) : (
                        <Typography.Text type="secondary">
                          Формируем QR-код импорта…
                        </Typography.Text>
                      )}
                      <Button
                        block
                        icon={<CopyOutlined />}
                        onClick={() => void copy(singBoxImportURL)}
                      >
                        Скопировать ссылку импорта sing-box
                      </Button>
                      <Button
                        block
                        icon={<CopyOutlined />}
                        onClick={() => void copy(singBoxSubscriptionURL)}
                      >
                        Скопировать URL JSON sing-box
                      </Button>
                      <Button
                        block
                        icon={<CopyOutlined />}
                        disabled={!singBoxJSON}
                        onClick={() => void copy(singBoxJSON)}
                      >
                        Скопировать JSON sing-box
                      </Button>
                    </div>
                  ),
                },
              ]}
            />
          </div>
        )}
      </Modal>
    </>
  );
}
