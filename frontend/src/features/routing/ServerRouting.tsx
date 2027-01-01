import WireGuardSetup, { type WireGuardResult } from "./WireGuardSetup";
import React, { useEffect, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  message,
} from "antd";
import { $, post, ApiError } from "../../shared/api";
import {
  assign,
  probeFailure,
  exitProbeSummary,
  tunnelError,
  exitNeedsApply,
  emptyExit,
  parseProfile,
  referenced,
  targets,
  isWarp,
  warpPlus,
  type Draft,
  type Exit,
  type Group,
  type Snapshot,
} from "./outboundModel";
import ServerRules from "./ServerRules";
import RoutingPage from "./RoutingPage";
const url = "api/outbounds";
const dnsState=(value?:string)=>!value?"—":value==="ok"?"✓":value==="disabled"?"Отключён":"× ("+value+")";
type Stat = {
  Hits?:number[];Failovers?:Record<string,string>;
  RetryAt?: number; AverageMS?: number; Latency4?:number; Latency6?:number;
  Error?: string;
  Error4?: string;
  Error6?: string;
  LastHandshake?: number;
  Testing?: boolean;
  Online: boolean;
  IP: string;
  IPv6: string;
  PeerIP?: string;
  LastTransport?: "h2" | "h3";
  DNS4?: string;
  DNS6?: string;
  ASN?: number;
  Country: string;
  Latency: number;
  Checked: number;
  Sent: number;
  Received: number;
  Warp: string;
};
const options = (a: string[]) => a.map((value) => ({ value, label: value }));
const types = ["naive", "https", "socks5", "wireguard", "warp", warpPlus];
const names = [
  "NaiveProxy",
  "HTTPS CONNECT",
  "SOCKS5",
  "WireGuard",
  "WARP · WireGuard",
  "WARP+ · WireGuard",
];
const modes = [
  { value: "manual", label: "Вручную · первый узел" },
  { value: "failover", label: "Резервирование" },
  { value: "balance", label: "По очереди" },
  { value: "urltest", label: "По задержке" },
];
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
  const rulesSaved=React.useRef<Draft["Config"]["Rules"]>([]);
  const [saved, remember] = useState<Exit[]>([]);
  const [notice, notify] = useState<{
    type: "success" | "error";
    text: string;
    stale?: boolean;
  }>();
  const [checks, changeChecks] = useState<Record<string, string>>({});
  const generation = React.useRef(0);
  const sequence = React.useRef(0);
  const mounted = React.useRef(true);
  function accept(next: Draft) {
    set(next);
    generation.current++;
    rulesSaved.current=next.Config.Rules;
    remember(next.Config.Exits);
    changeChecks({});
  }
  const [generating, setGenerating] = useState(false),
    [clientPublic, setPublic] = useState(""),
    [loadingKeys, fetchingKeys] = useState(false),
    [keyError, keyFail] = useState("");
  const [manual, setManual] = useState(false);
  const loadedKey = React.useRef("");
  const draftPublic = React.useRef(new WeakMap<Exit, string>());
  const [editing, edit] = useState<Exit>(),
    [original, source] = useState(""),
    [profile, paste] = useState("");
  const [group, change] = useState<Group>();
  async function load() {
    try {
      const r = await $<Snapshot>(url);
      accept(r.draft);
      notify(undefined);
      setUsers(r.users || []);
      fail("");
    } catch (e) {
      fail(String(e));
    }
  }
  async function refresh() {
    const id = ++sequence.current;
    try {
      const rows = await $<Record<string, Stat>>(url + "/status", {
        signal: AbortSignal.timeout(5000),
      });
      if (id === sequence.current) {
        report(rows);
        online(true);
      }
      return rows;
    } catch {
      if (id === sequence.current) online(false);
    }
  }
  async function check(name: string) {
    const version = generation.current;
    const show = (text: string) =>
      version === generation.current &&
      changeChecks((old) => ({ ...old, [name]: text }));
    show("Проверяем…");
    const previous = stats[name]?.Checked;
    try {
      if ((await post<boolean>(url + "/check", { Name: name })) !== true)
        throw Error("Проверка отклонена");
      const until = Date.now() + 17000;
      do {
        await new Promise((resolve) => window.setTimeout(resolve, 750));
        if (!mounted.current || version !== generation.current) return;
        const row = (await refresh())?.[name];
        if (
          row?.Checked &&
          !row.Testing &&
          (row.Testing === false || row.Checked !== previous)
        ) {
          show(
            row.Online
              ? exitProbeSummary(
                  row,
                  draft?.Config.Exits.find((e) => e.Name === name)?.Endpoint ??
                    "",
                )
              : probeFailure(
                  row.Error,
                  draft?.Config.Exits.find((e) => e.Name === name)?.Endpoint ??
                    "",
                  row.LastHandshake,
                ),
          );
          return;
        }
      } while (Date.now() < until);
      show("Нет свежего результата. Повторите проверку.");
    } catch (err) {
      show(String(err));
    }
  }
  useEffect(() => {
    mounted.current = true;
    void load();
    void refresh();
    const t = setInterval(() => {
      if (!document.hidden) void refresh();
    }, 6000);
    return () => {
      mounted.current = false;
      clearInterval(t);
    };
  }, []);
  if (!draft)
    return (
      <Card>
        {error || "Загрузка…"} <Button onClick={load}>Повторить</Button>
      </Card>
    );
  const c = draft.Config,
    all = targets(c);
  const update = (patch: Partial<typeof c>) => {
    notify(undefined);
    set({ ...draft, Config: { ...c, ...patch } });
  };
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
    const retired = e?.Type === "retired";
    if (e && retired)
      e = { ...emptyExit(warpPlus), Name: e.Name, Disabled: true };
    loadedKey.current = "";
    setPublic(e ? draftPublic.current.get(e) || "" : "");
    keyFail("");
    setManual(false);
    if (
      e &&
      !e.Secret &&
      ["naive", "https", "socks5"].includes(e.Type) &&
      saved.some(
        (row) =>
          row.Name === e.Name &&
          row.Type === e.Type &&
          row.Endpoint === e.Endpoint &&
          row.Username === e.Username,
      )
    ) {
      const { Name, Type, Endpoint, Username } = e;
      fetchingKeys(true);
      post<{ Secret: string }>(url + "/password", {
        Name,
        Type,
        Endpoint,
        Username,
        Revision: draft.Revision,
      })
        .then(({ Secret }) => {
          loadedKey.current = Secret;
          edit({ ...e, Secret });
        })
        .catch(() =>
          keyFail(
            "Не удалось загрузить пароль. Закройте окно и обновите список.",
          ),
        )
        .finally(() => fetchingKeys(false));
    }
    if (
      e &&
      !retired &&
      ["warp", warpPlus, "wireguard"].includes(e.Type) &&
      !e.Secret
    ) {
      fetchingKeys(true);
      post<WireGuardResult>("api/outbounds/wireguard", {
        Name: e.Name,
        Revision: draft.Revision,
      })
        .then((result) => {
          if (!result.Exit || result.Exit.Type !== e.Type)
            throw Error("Профиль изменён");
          loadedKey.current = result.Exit.Secret;
          setPublic(result.ClientPublicKey);
          edit({ ...e, Secret: result.Exit.Secret });
        })
        .catch(() =>
          keyFail(
            "Не удалось загрузить ключ. Закройте окно и обновите список.",
          ),
        )
        .finally(() => fetchingKeys(false));
    }
    source(e?.Name || "");
    paste("");
    edit(e || emptyExit(type));
  };
  const isWG =
    editing && ["warp", warpPlus, "wireguard"].includes(editing.Type);
  const exits = (warp: boolean) => (
    <Space direction="vertical" style={{ width: "100%" }}>
      {warp && (
        <Alert
          type="info"
          showIcon
          message="Выбор режима WARP"
          description="Оба режима используют WireGuard. Для WARP+ введите ключ действующей подписки при регистрации или импортируйте готовый профиль. Если указано «Нужна настройка», замените старый профиль через «Изменить», затем включите его."
        />
      )}
      {warp ? (
        <Button type="primary" onClick={() => begin(undefined, "warp")}>
          Добавить WARP
        </Button>
      ) : (
        <Button onClick={() => begin()}>Добавить подключение</Button>
      )}
      <Table
        rowKey="Name"
        tableLayout="fixed"
        size="small"
        style={{ width: "100%" }}
        pagination={false}
        dataSource={[
          ...(warp
            ? []
            : [emptyExit("direct")].map((e) => ({ ...e, Name: "direct" }))),
          ...c.Exits.filter((e) => isWarp(e.Type) === warp),
        ]}
        columns={[
          { title: "Имя", dataIndex: "Name", width: "13%", ellipsis: true },
          {
            title: "Вкл.",
            width: "7%",
            align: "center",
            render: (_, e) =>
              e.Name === "direct" || e.Type === "retired" ? (
                "—"
              ) : (
                <Switch
                  size="small"
                  aria-label={`Включить ${e.Name}`}
                  checked={!e.Disabled}
                  onChange={(v) =>
                    update({
                      Exits: c.Exits.map((x) =>
                        x === e ? { ...x, Disabled: !v } : x,
                      ),
                    })
                  }
                />
              ),
          },
          {
            title: "Тип",
            dataIndex: "Type",
            width: "17%",
            ellipsis: true,
            render: (value: string, e) => {
              if (value === "retired") return "Нужна настройка";
              if (value !== "naive")
                return names[types.indexOf(value)] || value;
              const mode =
                e.Transport === "auto"
                  ? "Авто"
                  : e.Transport === "h3"
                    ? "HTTP/3"
                    : "HTTP/2";
              const last = stats[e.Name]?.LastTransport;
              return (
                <Space direction="vertical" size={0}>
                  <span>NaiveProxy · {mode}</span>
                  {last && !exitNeedsApply(e, saved) && (
                    <small>
                      Последнее соединение ·{" "}
                      {last === "h3" ? "HTTP/3" : "HTTP/2"}
                    </small>
                  )}
                </Space>
              );
            },
          },
          {
            title: "Состояние",
            width: "13%",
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
              if (!s?.Checked) return "—";
              const address = (ip: string, error?: string) => {
                if (ip) return ip;
                if (!error) return "—";
                if (error === "disabled") return "Отключён";
                const label =
                  error === "timeout"
                    ? "Тайм-аут"
                    : error === "trace_eof"
                      ? "Обрыв"
                      : error === "tls"
                        ? "Ошибка TLS"
                        : error.startsWith("cronet_")
                          ? error.slice(7)
                          : error === "peer_dns"
                            ? "DNS узла"
                            : error === "peer_acl"
                              ? "ACL узла"
                              : error.startsWith("http_")
                                ? "HTTP " + error.slice(5)
                                : "Нет ответа";
                const detail = probeFailure(error, e.Endpoint);
                return (
                  <Tooltip title={detail}>
                    <Typography.Text
                      tabIndex={0}
                      type="warning"
                      aria-label={detail}
                      underline
                    >
                      {label}
                    </Typography.Text>
                  </Tooltip>
                );
              };
              return (
                <Space
                  direction="vertical"
                  size={0}
                  style={{ maxWidth: "100%", overflowWrap: "anywhere" }}
                >
                  {s.PeerIP && <small>IP узла · {s.PeerIP}</small>}
                  <span>IPv4 · {address(s.IP, s.Error4)}</span>
                  <span>IPv6 · {address(s.IPv6, s.Error6)}</span>
                  {(s.DNS4 || s.DNS6) && <small>DoH · IPv4 {dnsState(s.DNS4)} · IPv6 {dnsState(s.DNS6)}</small>}
                  <small>Задержка · IPv4 {s.Latency4 ? s.Latency4+" мс" : "—"} · IPv6 {s.Latency6 ? s.Latency6+" мс" : "—"}</small>
                  {!!s.AverageMS && <small>Средняя · {s.AverageMS} мс</small>}
                  {!!s.RetryAt && s.RetryAt*1000>Date.now() && <Tag color="orange">Резерв до {new Date(s.RetryAt*1000).toLocaleTimeString()}</Tag>}
                  <small>
                    {s.Country}
                    {s.ASN ? " · AS" + s.ASN : ""}
                    {warp ? " · WARP " + s.Warp : ""}
                  </small>
                </Space>
              );
            },
          },
          {
            title: "↑ / ↓ МиБ",
            width: "12%",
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
            width: "29%",
            onCell: () => ({ style: { verticalAlign: "middle" } }),
            render: (_, e) => (
              <Space align="center" size={4} wrap>
                <Button
                  size="small"
                  style={{ width: 100 }}
                  title={
                    exitNeedsApply(e, saved)
                      ? "Сначала нажмите «Применить»"
                      : undefined
                  }
                  loading={
                    checks[e.Name] === "Проверяем…" || stats[e.Name]?.Testing
                  }
                  disabled={busy || e.Disabled || exitNeedsApply(e, saved)}
                  onClick={() => void check(e.Name)}
                >
                  Проверить
                </Button>
                {e.Name !== "direct" && (
                  <>
                    <Button size="small" onClick={() => begin(e)}>
                      Изменить
                    </Button>
                    <Popconfirm
                      title="Удалить подключение?"
                      onConfirm={() => remove(e.Name)}
                    >
                      <Button size="small" danger>
                        Удалить
                      </Button>
                    </Popconfirm>
                  </>
                )}
              </Space>
            ),
          },
        ]}
      />
      {c.Exits.some(
        (e) =>
          isWarp(e.Type) === warp && !e.Disabled && exitNeedsApply(e, saved),
      ) && (
        <Alert
          type="info"
          message="Чтобы проверить изменённые подключения, нажмите «Применить»."
        />
      )}
      {Object.entries(checks).map(([name, result]) => {
        const profile = c.Exits.find((e) => e.Name === name);
        if (
          name === "direct"
            ? warp
            : !profile ||
              isWarp(profile.Type) !== warp ||
              profile.Disabled ||
              exitNeedsApply(profile, saved)
        )
          return null;
        return (
          <Alert
            key={name}
            showIcon
            type={
              result === "Проверяем…"
                ? "info"
                : result === "Проверка пройдена"
                  ? "success"
                  : result.startsWith("Выход доступен")
                    ? "warning"
                    : "error"
            }
            message={
              <span role="status">
                <b>{name}</b> · {result}
              </span>
            }
          />
        );
      })}
      <Typography.Text type="secondary">
        Выходные адреса проверяются через Cloudflare Trace. Для IPv6 каскада
        резервная проверка идёт через api6.ipify.org. Наведите на ошибку IPv4
        или IPv6, чтобы увидеть причину. Для каскада отдельно проверяется
        Cloudflare DNS через HTTPS. Счётчики сбрасываются при изменении профиля
        или перезапуске.
      </Typography.Text>
    </Space>
  );
  const routes = <ServerRules hits={live&&rulesSaved.current===c.Rules?stats.direct?.Hits:undefined} config={c} update={update} busy={busy} />;
  return (
    <Card
      title="Исходящий трафик"
      extra={
        <Button
          type="primary"
          loading={busy}
          onClick={async () => {
            wait(true);
            try {
              notify(undefined);
              const probes = c.Exits.filter(
                (e) =>
                  isWarp(e.Type) && !e.Disabled && exitNeedsApply(e, saved),
              );
              accept(await post<Draft>(url, draft));
              for (const e of probes) void check(e.Name);
              notify({ type: "success", text: "Настройки применены" });
              void refresh();
            } catch (e) {
              notify({
                type: "error",
                text: String(e),
                stale: e instanceof ApiError && e.status === 409,
              });
            } finally {
              wait(false);
            }
          }}
        >
          Применить
        </Button>
      }
    >
      {notice && (
        <Alert
          showIcon
          type={notice.type}
          message={notice.text}
          action={
            notice.stale ? (
              <Popconfirm
                title="Отменить несохранённые изменения?"
                onConfirm={load}
              >
                <Button>Загрузить с сервера</Button>
              </Popconfirm>
            ) : undefined
          }
        />
      )}
      {error && <Alert type="error" message={error} />}
      {!live && (
        <Alert
          type="warning"
          message="Статистика Caddy недоступна"
          action={<Button onClick={() => void refresh()}>Повторить</Button>}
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
                  <Space wrap>Проверять автоматические группы каждые <InputNumber min={30} max={3600} precision={0} value={c.ProbeSeconds||120} onChange={v=>update({ProbeSeconds:v||120})}/> сек.</Space>
                  {c.Groups.map((g) => (
                    <Space key={g.Name} wrap>
                      <b>{g.Name}</b>
                      {modes.find((m) => m.value === g.Mode)?.label} ·{" "}
                      {g.Members.join(" → ")}{live&&stats.direct?.Failovers?.[g.Name]&&<Tag>Последний выход · {stats.direct.Failovers[g.Name]}</Tag>}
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
        okButtonProps={{
          disabled:
            generating ||
            loadingKeys ||
            !!keyError ||
            (isWG && (!editing?.Secret || !!tunnelError(editing))),
        }}
        cancelButtonProps={{ disabled: generating || loadingKeys }}
        closable={!generating && !loadingKeys}
        maskClosable={!generating && !loadingKeys}
        keyboard={!generating && !loadingKeys}
        title="Исходящее подключение"
        onCancel={() => {
          loadedKey.current = "";
          setPublic("");
          edit(undefined);
          paste("");
        }}
        onOk={() => {
          if (
            generating ||
            loadingKeys ||
            !!keyError ||
            !editing ||
            (isWG && !!tunnelError(editing)) ||
            !validateName(editing.Name) ||
            !editing.Endpoint
          )
            return;
          if (clientPublic) draftPublic.current.set(editing, clientPublic);
          const prior = saved.find((e) => e.Name === original);
          const unchanged =
            prior &&
            loadedKey.current &&
            editing.Secret === loadedKey.current &&
            editing.Endpoint === prior.Endpoint &&
            editing.Username === prior.Username &&
            editing.PublicKey === prior.PublicKey;
          update({
            Exits: [
              ...c.Exits.filter((e) => e.Name !== original),
              unchanged ? { ...editing, Secret: "" } : editing,
            ],
          });
          loadedKey.current = "";
          setPublic("");
          edit(undefined);
          paste("");
        }}
      >
        {editing && (
          <Form layout="vertical" disabled={generating || loadingKeys}>
            <Form.Item label="Имя">
              <Input
                disabled={!!original || generating || loadingKeys}
                value={editing.Name}
                onChange={(e) => edit({ ...editing, Name: e.target.value })}
              />
            </Form.Item>
            <Form.Item label={isWarp(editing.Type) ? "Режим WARP" : "Тип"}>
              <Select
                disabled={!!original || generating || loadingKeys}
                options={types
                  .map((value, i) => ({ value, label: names[i] }))
                  .filter((o) => isWarp(o.value) === isWarp(editing.Type))}
                value={editing.Type}
                onChange={(v) => {
                  paste("");
                  setPublic("");
                  setManual(false);
                  edit({ ...emptyExit(v), Name: editing.Name });
                }}
              />
            </Form.Item>
            {loadingKeys && (
              <Alert type="info" message="Загрузка параметров…" />
            )}
            {keyError && <Alert type="error" message={keyError} />}
            {isWarp(editing.Type) && !loadingKeys && !keyError && (
              <>
                <Form.Item label="Настройка">
                  <Select
                    value={manual ? "manual" : "auto"}
                    disabled={generating}
                    options={[
                      { value: "auto", label: "Автоматическая регистрация" },
                      { value: "manual", label: "Ручной импорт" },
                    ]}
                    onChange={(v) => setManual(v === "manual")}
                  />
                </Form.Item>
                {!manual && (
                  <WireGuardSetup
                    key={editing.Type}
                    plus={editing.Type === warpPlus}
                    busy={generating}
                    setBusy={setGenerating}
                    existing={!!editing.Secret}
                    onProfile={(result) => {
                      setPublic(result.ClientPublicKey);
                      paste("");
                      edit({
                        ...result.Exit!,
                        Name: editing.Name,
                        Disabled: editing.Disabled,
                      });
                    }}
                  />
                )}
              </>
            )}
            {((isWG && (!isWarp(editing.Type) || manual)) ||
              editing.Type === "naive") && (
              <Form.Item
                label={
                  isWG ? "Профиль WireGuard · один Peer" : "Ссылка NaiveProxy"
                }
                extra={
                  editing.Type === "naive"
                    ? "Поддерживаются naive+https и naive+quic. После импорта можно изменить транспорт."
                    : undefined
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
                      setPublic("");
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
            <>
              <Form.Item label="Адрес узла и порт">
                <Input
                  value={editing.Endpoint}
                  placeholder="host.example:443"
                  onChange={(e) =>
                    edit({
                      ...editing,
                      Endpoint: e.target.value.trim(),
                      ...(!isWG &&
                      editing.Secret === loadedKey.current &&
                      editing.Endpoint !== e.target.value.trim()
                        ? { Secret: "" }
                        : {}),
                    })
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
                      edit({
                        ...editing,
                        Username: e.target.value,
                        ...(editing.Secret === loadedKey.current &&
                        editing.Username !== e.target.value
                          ? { Secret: "" }
                          : {}),
                      })
                    }
                  />
                </Form.Item>
              )}
              {isWG && (
                <>
                  <Form.Item
                    label="AllowedIPs"
                    extra="Сети через запятую. Адреса вне этих сетей недоступны через этот туннель."
                  >
                    <Input
                      aria-label="AllowedIPs"
                      value={editing.AllowedIPs ?? "0.0.0.0/0, ::/0"}
                      onChange={(event) =>
                        edit({ ...editing, AllowedIPs: event.target.value })
                      }
                    />
                  </Form.Item>
                  <Space align="start" wrap>
                    <Form.Item label="MTU · байт" extra="1280–9000">
                      <InputNumber
                        aria-label="MTU"
                        controls={false}
                        keyboard={false}
                        min={1280}
                        max={9000}
                        precision={0}
                        value={editing.MTU === undefined ? 1280 : editing.MTU}
                        onChange={(n) => edit({ ...editing, MTU: n })}
                      />
                    </Form.Item>
                    <Form.Item
                      label="PersistentKeepalive · сек"
                      extra="0 отключает отправку"
                    >
                      <InputNumber
                        aria-label="PersistentKeepalive"
                        controls={false}
                        keyboard={false}
                        min={0}
                        max={65535}
                        precision={0}
                        value={
                          editing.PersistentKeepalive === undefined
                            ? 25
                            : editing.PersistentKeepalive
                        }
                        onChange={(n) =>
                          edit({ ...editing, PersistentKeepalive: n })
                        }
                      />
                    </Form.Item>
                  </Space>
                  {tunnelError(editing) && (
                    <Alert type="error" message={tunnelError(editing)} />
                  )}
                </>
              )}
              {isWG && clientPublic && (
                <Form.Item label="Публичный ключ клиента">
                  <Input readOnly value={clientPublic} />
                </Form.Item>
              )}
              <Form.Item label={isWG ? "Приватный ключ" : "Пароль"}>
                {isWG ? (
                  <Input
                    autoComplete="off"
                    value={editing.Secret}
                    onChange={(e) => {
                      setPublic("");
                      edit({ ...editing, Secret: e.target.value.trim() });
                    }}
                  />
                ) : (
                  <Input
                    autoComplete="off"
                    spellCheck={false}
                    placeholder={
                      original ? "Пусто — сохранить для прежнего узла" : ""
                    }
                    value={editing.Secret}
                    onChange={(e) =>
                      edit({ ...editing, Secret: e.target.value })
                    }
                  />
                )}
              </Form.Item>
              {editing.Type === "naive" && (
                <>
                  <Form.Item
                    label="Транспорт каскада"
                    extra={
                      editing.Transport === "auto"
                        ? "Сначала HTTP/3. Если QUIC недоступен, подключение пойдёт по HTTP/2 к тому же узлу."
                        : editing.Transport === "h3"
                          ? "На следующем сервере включите HTTP/3 и разрешите UDP на порту узла. Переход на TCP отключён."
                          : "Соединение с узлом по TCP. Для существующих подключений это режим по умолчанию."
                    }
                  >
                    <Select
                      aria-label="Транспорт каскада"
                      value={editing.Transport ?? "h2"}
                      options={[
                        { value: "h2", label: "HTTP/2 · TCP" },
                        { value: "h3", label: "HTTP/3 · QUIC" },
                        { value: "auto", label: "Авто · HTTP/3 → HTTP/2" },
                      ]}
                      onChange={(v: NonNullable<Exit["Transport"]>) =>
                        edit({ ...editing, Transport: v })
                      }
                    />
                  </Form.Item>
                  <Space size="large" wrap>
                    <Form.Item label="UoT v2">
                      <Switch
                        aria-label="UoT v2"
                        checked={editing.UOT === 2}
                        onChange={(on) =>
                          edit({ ...editing, UOT: on ? 2 : undefined })
                        }
                      />
                    </Form.Item>
                    <Form.Item label="Padding">
                      <Switch
                        aria-label="Padding"
                        checked={!editing.DisablePadding}
                        onChange={(on) =>
                          edit({ ...editing, DisablePadding: !on || undefined })
                        }
                      />
                    </Form.Item>
                    {editing.Transport !== "h3" && (
                      <Form.Item
                        label={
                          editing.Transport === "auto"
                            ? "TFO для HTTP/2"
                            : "TFO"
                        }
                      >
                        <Switch
                          aria-label="TFO"
                          checked={!!editing.TFO}
                          onChange={(on) =>
                            edit({ ...editing, TFO: on || undefined })
                          }
                        />
                      </Form.Item>
                    )}
                  </Space>
                </>
              )}
            </>
          </Form>
        )}
      </Modal>
    </Card>
  );
}
