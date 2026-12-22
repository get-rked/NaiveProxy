import React, { useEffect, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
} from "antd";
import { $, post } from "../../shared/api";
import {
  assign,
  emptyExit,
  parseProfile,
  referenced,
  targets,
  isWarp,
  zeroTrust,
  type Draft,
  type Exit,
  type Group,
  type Snapshot,
} from "./outboundModel";
import RoutingPage from "./RoutingPage";
const url = "api/outbounds";
type Stat = {
  Online: boolean;
  IP: string;
  IPv6: string;
  ASN?: number;
  Country: string;
  Latency: number;
  Checked: number;
  Sent: number;
  Received: number;
  Warp: string;
  Gateway: string;
};
const options = (a: string[]) => a.map((value) => ({ value, label: value }));
const types = ["naive", "https", "socks5", "wireguard", "warp", zeroTrust];
const names = [
  "NaiveProxy · HTTP/2",
  "HTTPS CONNECT",
  "SOCKS5",
  "WireGuard",
  "WARP · WireGuard",
  "WARP · Zero Trust",
];
const modes = [
  { value: "manual", label: "Вручную · первый узел" },
  { value: "failover", label: "Резервирование" },
  { value: "balance", label: "По очереди" },
  { value: "urltest", label: "По задержке" },
];
export function UserExit({ user }: { user: string }) {
  const [draft, set] = useState<Draft>(),
    [busy, wait] = useState(false);
  useEffect(() => {
    let active = true;
    set(undefined);
    $<Snapshot>(url)
      .then((r) => {
        if (active) set(r.draft);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [user]);
  if (!draft)
    return (
      <Typography.Text type="secondary">
        Настройки маршрута недоступны
      </Typography.Text>
    );
  const c = draft.Config;
  return (
    <Form.Item label="Исходящее подключение · применяется сразу">
      <Select
        disabled={busy}
        value={Object.hasOwn(c.Users, user) ? c.Users[user] : ""}
        options={[
          { value: "", label: "По правилам сервера" },
          ...options(targets(c)),
        ]}
        onChange={async (value) => {
          wait(true);
          try {
            set(
              await post<Draft>(url, {
                ...draft,
                Config: assign(c, user, value),
              }),
            );
            message.success("Маршрут сохранён");
          } catch (e) {
            message.error(String(e));
          } finally {
            wait(false);
          }
        }}
      />
    </Form.Item>
  );
}
export default function ServerRouting() {
  const [tab, select] = useState("client");
  return (
    <Tabs
      activeKey={tab}
      onChange={select}
      items={[
        {
          key: "client",
          label: "Клиентская маршрутизация",
          children: <RoutingPage />,
        },
        {
          key: "server",
          label: "Серверная маршрутизация",
          children: <Editor />,
        },
      ]}
    />
  );
}
function Editor() {
  const [draft, set] = useState<Draft>(),
    [users, setUsers] = useState<string[]>([]),
    [error, fail] = useState(""),
    [busy, wait] = useState(false);
  const [stats, report] = useState<Record<string, Stat>>({}),
    [live, online] = useState(false);
  const [editing, edit] = useState<Exit>(),
    [original, source] = useState(""),
    [profile, paste] = useState("");
  const [group, change] = useState<Group>(),
    [match, rule] = useState(""),
    [target, pick] = useState("block");
  async function load() {
    try {
      const r = await $<Snapshot>(url);
      set(r.draft);
      setUsers(r.users || []);
      fail("");
    } catch (e) {
      fail(String(e));
    }
  }
  async function refresh() {
    try {
      report(await $<Record<string, Stat>>(url + "/status"));
      online(true);
    } catch {
      online(false);
    }
  }
  useEffect(() => {
    void load();
    void refresh();
    const t = setInterval(() => {
      if (!document.hidden) void refresh();
    }, 6000);
    return () => clearInterval(t);
  }, []);
  if (!draft)
    return (
      <Card>
        {error || "Загрузка…"} <Button onClick={load}>Повторить</Button>
      </Card>
    );
  const c = draft.Config,
    all = targets(c);
  const update = (patch: Partial<typeof c>) =>
    set({ ...draft, Config: { ...c, ...patch } });
  function validateName(n: string) {
    if (!/^[a-zA-Z0-9_-]{1,48}$/.test(n) || (!original && all.includes(n))) {
      message.error(
        "Нужно уникальное имя латиницей, до 48 знаков без пробелов",
      );
      return false;
    }
    return true;
  }
  const remove = (n: string) => {
    if (referenced(c, n)) {
      message.warning("Сначала уберите все ссылки на этот выход");
      return;
    }
    update({
      Exits: c.Exits.filter((x) => x.Name !== n),
      Groups: c.Groups.filter((g) => g.Name !== n),
    });
  };
  const begin = (e?: Exit, type = "naive") => {
    source(e?.Name || "");
    paste("");
    edit(e || emptyExit(type));
  };
  const isWG = editing && ["warp", "wireguard"].includes(editing.Type);
  const exits = (warp: boolean) => (
    <Space direction="vertical" style={{ width: "100%" }}>
      {warp && (
        <Alert
          type="info"
          showIcon
          message="Выбор режима WARP"
          description="WireGuard использует импортированный профиль. Zero Trust подключается к Cloudflare One Client на этом сервере. Добавьте отдельный выход для каждого режима, затем выберите его в правилах или у пользователя."
        />
      )}
      {warp ? (
        <Space wrap>
          <Button onClick={() => begin(undefined, "warp")}>
            Добавить WARP · WireGuard
          </Button>
          <Button onClick={() => begin(undefined, zeroTrust)}>
            Добавить WARP · Zero Trust
          </Button>
        </Space>
      ) : (
        <Button onClick={() => begin()}>Добавить подключение</Button>
      )}
      <Table
        rowKey="Name"
        scroll={{ x: 850 }}
        pagination={false}
        dataSource={[
          ...(warp
            ? []
            : [emptyExit("direct")].map((e) => ({ ...e, Name: "direct" }))),
          ...c.Exits.filter((e) => isWarp(e.Type) === warp),
        ]}
        columns={[
          { title: "Имя", dataIndex: "Name" },
          {
            title: "Тип",
            dataIndex: "Type",
            render: (value: string) => names[types.indexOf(value)] || value,
          },
          {
            title: "Состояние",
            render: (_, e) => {
              const s = stats[e.Name];
              return (
                <Tag
                  color={
                    e.Disabled || !s?.Checked
                      ? "default"
                      : s.Online
                        ? "green"
                        : "red"
                  }
                >
                  {e.Disabled
                    ? "Отключено"
                    : !s?.Checked
                      ? "Нет проверки"
                      : s.Online
                        ? s.Latency + " мс"
                        : "Ошибка"}
                </Tag>
              );
            },
          },
          {
            title: "Выходной IP",
            render: (_, e) => {
              const s = stats[e.Name];
              return s?.IP || s?.IPv6 ? (
                <Space direction="vertical" size={0}>
                  <span>{s.IP}</span>
                  <span>{s.IPv6}</span>
                  <small>
                    {s.Country}
                    {s.ASN ? " · AS" + s.ASN : ""}
                    {e.Type === zeroTrust
                      ? " · Gateway " + (s.Gateway || "не подтверждён")
                      : warp
                        ? " · WARP " + s.Warp
                        : ""}
                  </small>
                </Space>
              ) : (
                "—"
              );
            },
          },
          {
            title: "↑ / ↓ МиБ",
            render: (_, e) => {
              const s = stats[e.Name];
              return s
                ? [s.Sent, s.Received]
                    .map((v) => (v / 1048576).toFixed(2))
                    .join(" / ")
                : "—";
            },
          },
          {
            title: "Действия",
            render: (_, e) => (
              <Space wrap>
                <Button
                  disabled={!stats[e.Name] || e.Disabled}
                  onClick={async () => {
                    try {
                      await post(url + "/check", { Name: e.Name });
                      message.info("Проверка запущена");
                    } catch (err) {
                      message.error(String(err));
                    }
                  }}
                >
                  Проверить
                </Button>
                {e.Name !== "direct" && (
                  <>
                    <Switch
                      checked={!e.Disabled}
                      onChange={(v) =>
                        update({
                          Exits: c.Exits.map((x) =>
                            x === e ? { ...x, Disabled: !v } : x,
                          ),
                        })
                      }
                    />
                    <Button onClick={() => begin(e)}>Изменить</Button>
                    <Popconfirm
                      title="Удалить подключение?"
                      onConfirm={() => remove(e.Name)}
                    >
                      <Button danger>Удалить</Button>
                    </Popconfirm>
                  </>
                )}
              </Space>
            ),
          },
        ]}
      />
      <Typography.Text type="secondary">
        Проверка выполняется для сохранённого профиля через Cloudflare Trace.
        Счётчики сбрасываются при изменении профиля или перезапуске.
      </Typography.Text>
    </Space>
  );
  const routes = (
    <Space direction="vertical" style={{ width: "100%" }}>
      <Form.Item label="Если ни одно правило не подошло">
        <Select
          style={{ minWidth: 200 }}
          value={c.Default}
          options={options(all)}
          onChange={(Default) => update({ Default })}
        />
      </Form.Item>
      <Typography.Paragraph>
        Первое совпадение сверху вниз. Поддерживаются domain:example.org,
        cidr:8.8.8.0/24, geo:ru и service:apple, google, youtube, telegram. Для
        geo обновите базу стран в клиентской маршрутизации.
      </Typography.Paragraph>
      <Space wrap>
        <Input
          placeholder="domain:example.org"
          value={match}
          onChange={(e) => rule(e.target.value)}
        />
        <Select
          style={{ width: 170 }}
          options={options(all)}
          value={target}
          onChange={pick}
        />
        <Button
          disabled={!match.trim() || !all.includes(target)}
          onClick={() => {
            update({
              Rules: [
                ...c.Rules,
                { Match: match.toLowerCase().trim(), Target: target },
              ],
            });
            rule("");
          }}
        >
          Добавить правило
        </Button>
      </Space>
      {c.Rules.map((r, i) => (
        <Space key={i} wrap>
          <Input
            value={r.Match}
            onChange={(e) =>
              update({
                Rules: c.Rules.map((a, j) =>
                  j === i ? { ...a, Match: e.target.value.toLowerCase() } : a,
                ),
              })
            }
          />
          <Select
            style={{ width: 170 }}
            options={options(all)}
            value={r.Target}
            onChange={(Target) =>
              update({
                Rules: c.Rules.map((a, j) => (j === i ? { ...a, Target } : a)),
              })
            }
          />
          {[-1, 1].map((d) => (
            <Button
              key={d}
              disabled={!c.Rules[i + d]}
              onClick={() => {
                const Rules = c.Rules.slice();
                [Rules[i], Rules[i + d]] = [Rules[i + d], Rules[i]];
                update({ Rules });
              }}
            >
              {d === -1 ? "↑" : "↓"}
            </Button>
          ))}
          <Button
            danger
            onClick={() => update({ Rules: c.Rules.filter((_, j) => i !== j) })}
          >
            Удалить
          </Button>
        </Space>
      ))}
    </Space>
  );
  return (
    <Card
      title="Исходящий трафик"
      extra={
        <Button
          type="primary"
          loading={busy}
          disabled={!live}
          onClick={async () => {
            wait(true);
            try {
              set(await post<Draft>(url, draft));
              message.success("Настройки применены");
              void refresh();
            } catch (e) {
              message.error(String(e));
            } finally {
              wait(false);
            }
          }}
        >
          Применить
        </Button>
      }
    >
      {!live && (
        <Alert
          type="warning"
          message="Нет связи с модулем маршрутизации Caddy"
        />
      )}
      <Alert
        showIcon
        type="info"
        message="Изменения применяются к новым соединениям. При отказе подключения прямой выход возможен только при явном выборе direct."
      />
      <fieldset disabled={busy} style={{ border: 0, padding: 0, minWidth: 0 }}>
        <Tabs
          items={[
            { key: "routes", label: "Правила", children: routes },
            {
              key: "exits",
              label: "Исходящие подключения",
              children: exits(false),
            },
            { key: "warp", label: "Cloudflare WARP", children: exits(true) },
            {
              key: "groups",
              label: "Группы",
              children: (
                <Space direction="vertical">
                  <Button
                    onClick={() => {
                      source("");
                      change({ Name: "", Mode: "failover", Members: [] });
                    }}
                  >
                    Создать группу
                  </Button>
                  {c.Groups.map((g) => (
                    <Space key={g.Name} wrap>
                      <b>{g.Name}</b>
                      {modes.find((m) => m.value === g.Mode)?.label} ·{" "}
                      {g.Members.join(" → ")}
                      <Button
                        onClick={() => {
                          source(g.Name);
                          change(g);
                        }}
                      >
                        Изменить
                      </Button>
                      <Button danger onClick={() => remove(g.Name)}>
                        Удалить
                      </Button>
                    </Space>
                  ))}
                </Space>
              ),
            },
            {
              key: "users",
              label: "Пользователи",
              children: (
                <>
                  <p>
                    Персональный выход имеет приоритет над правилами, кроме
                    блокировок.
                  </p>
                  <Table
                    rowKey={(u) => u}
                    dataSource={Array.from(
                      new Set([...users, ...Object.keys(c.Users)]),
                    )}
                    columns={[
                      { title: "Пользователь", render: (_, u) => u },
                      {
                        title: "Маршрут",
                        render: (_, u) => (
                          <Select
                            style={{ minWidth: 200 }}
                            value={Object.hasOwn(c.Users, u) ? c.Users[u] : ""}
                            options={[
                              { value: "", label: "По правилам сервера" },
                              ...options(all),
                            ]}
                            onChange={(n) => update(assign(c, u, n))}
                          />
                        ),
                      },
                    ]}
                  />
                </>
              ),
            },
          ]}
        />
      </fieldset>
      <Modal
        open={!!group}
        title="Группа подключений"
        onCancel={() => change(undefined)}
        onOk={() => {
          if (!group || !validateName(group.Name) || !group.Members.length)
            return;
          update({
            Groups: [...c.Groups.filter((g) => g.Name !== original), group],
          });
          change(undefined);
        }}
      >
        {group && (
          <Form layout="vertical">
            <Form.Item label="Имя">
              <Input
                disabled={!!original}
                value={group.Name}
                onChange={(e) => change({ ...group, Name: e.target.value })}
              />
            </Form.Item>
            <Form.Item label="Режим">
              <Select
                options={modes}
                value={group.Mode}
                onChange={(Mode) => change({ ...group, Mode })}
              />
            </Form.Item>
            <Form.Item label="Узлы в порядке выбора">
              <Select
                mode="multiple"
                options={options(["direct", ...c.Exits.map((e) => e.Name)])}
                value={group.Members}
                onChange={(Members) => change({ ...group, Members })}
              />
            </Form.Item>
          </Form>
        )}
      </Modal>
      <Modal
        open={!!editing}
        title="Исходящее подключение"
        onCancel={() => {
          edit(undefined);
          paste("");
        }}
        onOk={() => {
          if (!editing || !validateName(editing.Name) || !editing.Endpoint)
            return;
          update({
            Exits: [...c.Exits.filter((e) => e.Name !== original), editing],
          });
          edit(undefined);
          paste("");
        }}
      >
        {editing && (
          <Form layout="vertical">
            <Form.Item label="Имя">
              <Input
                disabled={!!original}
                value={editing.Name}
                onChange={(e) => edit({ ...editing, Name: e.target.value })}
              />
            </Form.Item>
            <Form.Item label="Тип">
              <Select
                disabled={!!original}
                options={types
                  .map((value, i) => ({ value, label: names[i] }))
                  .filter((o) => isWarp(o.value) === isWarp(editing.Type))}
                value={editing.Type}
                onChange={(v) => {
                  paste("");
                  edit({ ...emptyExit(v), Name: editing.Name });
                }}
              />
            </Form.Item>
            {(isWG || editing.Type === "naive") && (
              <Form.Item
                label={
                  isWG
                    ? "Профиль WireGuard · один Peer, полный туннель"
                    : "Ссылка naive+https"
                }
              >
                <Input.TextArea
                  autoComplete="off"
                  rows={2}
                  value={profile}
                  onChange={(e) => paste(e.target.value)}
                />
                <Button
                  onClick={() => {
                    try {
                      edit({
                        ...parseProfile(profile, editing.Type),
                        Name: editing.Name,
                      });
                      paste("");
                    } catch (e) {
                      message.error(String(e));
                    }
                  }}
                >
                  Заполнить из профиля
                </Button>
              </Form.Item>
            )}
            {editing.Type === "socks5" && (
              <Alert
                type="warning"
                message="SOCKS5 не шифрует пароли. Используйте только доверенную сеть."
              />
            )}
            {editing.Type === zeroTrust ? (
              <Alert
                showIcon
                type="info"
                message="Cloudflare One Client · 127.0.0.1:40000"
                description="Зарегистрируйте VPS в своей организации Zero Trust и включите Local proxy на порту 40000 с MASQUE через UDP. Токен в панели не нужен. После сохранения нажмите «Проверить» и убедитесь, что Gateway включён. Cloudflare ограничивает запросы в этом режиме 10 секундами."
              />
            ) : (
              <>
                <Form.Item label="Адрес узла и порт">
                  <Input
                    value={editing.Endpoint}
                    placeholder="host.example:443"
                    onChange={(e) =>
                      edit({ ...editing, Endpoint: e.target.value.trim() })
                    }
                  />
                </Form.Item>
                {isWG ? (
                  <>
                    <Form.Item label="Адреса интерфейса с префиксом">
                      <Input
                        value={editing.Addresses}
                        onChange={(e) =>
                          edit({ ...editing, Addresses: e.target.value })
                        }
                      />
                    </Form.Item>
                    <Form.Item label="Публичный ключ узла">
                      <Input
                        value={editing.PublicKey}
                        onChange={(e) =>
                          edit({ ...editing, PublicKey: e.target.value })
                        }
                      />
                    </Form.Item>
                  </>
                ) : (
                  <Form.Item label="Логин">
                    <Input
                      value={editing.Username}
                      onChange={(e) =>
                        edit({ ...editing, Username: e.target.value })
                      }
                    />
                  </Form.Item>
                )}
                <Form.Item label={isWG ? "Приватный ключ" : "Пароль"}>
                  <Input.Password
                    autoComplete="new-password"
                    placeholder={
                      original ? "Пусто — сохранить для прежнего узла" : ""
                    }
                    value={editing.Secret}
                    onChange={(e) =>
                      edit({ ...editing, Secret: e.target.value })
                    }
                  />
                </Form.Item>
              </>
            )}
          </Form>
        )}
      </Modal>
    </Card>
  );
}
