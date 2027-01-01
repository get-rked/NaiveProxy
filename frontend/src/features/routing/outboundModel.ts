import { serverMatch } from "./serverMatch.ts";
export type Exit = {
  Name: string;
  Type: string;
  Endpoint: string;
  Transport?: "h2" | "h3" | "auto";
  UOT?: 2;
  TFO?: boolean;
  DisablePadding?: boolean;
  Username: string;
  Secret: string;
  PublicKey: string;
  Addresses: string;
  AllowedIPs?: string;
  MTU?: number | null;
  PersistentKeepalive?: number | null;
  Disabled: boolean;
};
export type Group = { Name: string; Mode: string; Members: string[] };
export type Config = {
  ProbeSeconds?:number;
  SourceIPv4?: string;
  SourceIPv6?: string;
  Default: string;
  Exits: Exit[];
  Groups: Group[];
  Rules: {
    Set?:string;Window?:string;
    Match: string;
    Target: string;
    Disabled?: boolean;
    Comment?: string;
  }[];
  Users: Record<string, string>;
};
export type Draft = { Revision: string; Config: Config };
export type Snapshot = { draft: Draft; users: string[] };
export const warpPlus = "warp-plus";
export const isWarp = (type: string) => type === "warp" || type === warpPlus || type === "retired";
export const emptyExit = (Type: string): Exit => ({
  Name: "",
  Type,
  Endpoint: "",
  Username: "",
  Secret: "",
  PublicKey: "",
  Addresses: "",
  Disabled: false,
});
export function parseProfile(raw: string, type: string): Exit {
  const e = emptyExit(type);
  if (type === "naive") {
    const url = new URL(raw.trim());
    if (
      !["naive+https:", "naive+quic:"].includes(url.protocol) ||
      !url.username ||
      !url.password ||
      !url.hostname
    )
      throw Error("Нужна ссылка naive+https или naive+quic с логином и паролем");
    const params = url.searchParams;
    const quic = params.getAll("quic");
    if (quic.length > 1 || (quic.length && !["0", "1"].includes(quic[0])) ||
        (url.protocol === "naive+quic:" && quic[0] === "0"))
      throw Error("Некорректный параметр quic в ссылке NaiveProxy");
    const http3 = url.protocol === "naive+quic:" || quic[0] === "1";
    for (const [key, expected] of [["uot","2"],["padding","1"],["tfo","1"]]) {
      const values = params.getAll(key);
      if (values.length > 1 || (values.length && values[0] !== expected && !(key === "padding" && values[0] === "0")))
        throw Error("Некорректный параметр " + key + " в ссылке NaiveProxy");
    }
    return {
      ...e,
      ...(http3 ? { Transport: "h3" as const } : {}),
      ...(params.get("padding") === "0" ? { DisablePadding: true } : {}),
      ...(params.has("uot") ? {UOT: 2 as const} : {}),
      ...(params.has("tfo") ? {TFO:true} : {}),
      Endpoint: url.hostname + ":" + (url.port || 443),
      Username: decodeURIComponent(url.username),
      Secret: decodeURIComponent(url.password),
    };
  }
  if (!["warp", warpPlus, "wireguard"].includes(type))
    throw Error("Неизвестный тип профиля");
  const values = new Map<string, string>();
  for (const line of raw.split(/\r?\n/)) {
    const s = line.split("#")[0].trim();
    if (!s || s.startsWith("[")) continue;
    const i = s.indexOf("="),
      k = s.slice(0, i).trim().toLowerCase(),
      v = s.slice(i + 1).trim();
    if (["presharedkey", "reserved"].includes(k))
      throw Error("Профили с PSK или Reserved пока не поддерживаются");
    if ((k === "address" || k === "allowedips") && values.has(k)) {
      values.set(k, values.get(k) + "," + v);
      continue;
    }
    if (values.has(k) && ["publickey", "privatekey", "endpoint"].includes(k))
      throw Error("Поддерживается один узел WireGuard");
    values.set(k, v);
  }
  e.Secret = values.get("privatekey") || "";
  e.PublicKey = values.get("publickey") || "";
  e.Endpoint = values.get("endpoint") || "";
  e.Addresses = values.get("address") || "";
  if (!e.Secret || !e.PublicKey || !e.Endpoint || !e.Addresses)
    throw Error("Проверьте ключи, Address и Endpoint");
  e.AllowedIPs = values.get("allowedips") ?? "";
  for (const [field, key] of [
    ["MTU", "mtu"],
    ["PersistentKeepalive", "persistentkeepalive"],
  ] as const) {
    const value = values.get(key);
    if (value !== undefined) {
      if (!/^\d+$/.test(value)) throw Error("Некорректное значение " + field);
      e[field] = Number(value);
    }
  }
  const problem = tunnelError(e);
  if (problem) throw Error(problem);
  return e;
}

export function tunnelError(e: Exit) {
  const nets = (e.AllowedIPs ?? "0.0.0.0/0, ::/0")
    .split(",")
    .map((n) => n.trim());
  if (nets.length > 64 || (e.AllowedIPs?.length ?? 0) > 2048)
    return "Слишком длинный список AllowedIPs";
  try {
    nets.forEach((n) => serverMatch("cidr", n));
  } catch {
    return "AllowedIPs должен содержать сети IPv4 или IPv6 с префиксом.";
  }
  if (
    e.MTU !== undefined &&
    (e.MTU === null || !Number.isInteger(e.MTU) || e.MTU < 1280 || e.MTU > 9000)
  )
    return "Укажите MTU от 1280 до 9000.";
  const k = e.PersistentKeepalive;
  if (
    k !== undefined &&
    (k === null || !Number.isInteger(k) || k < 0 || k > 65535)
  )
    return "Укажите PersistentKeepalive от 0 до 65535.";
  return "";
}

export function probeFailure(
  code: string | undefined,
  endpoint: string,
  handshake?: number,
) {
  if (code?.startsWith("cronet_ERR_")) return "Ошибка Chromium при подключении к следующему узлу · " + code.slice(7);
  const port = endpoint.split(":").pop();
  const messages: Record<string, string> = {
    allowed_ips:
      "Адреса Cloudflare Trace не входят в AllowedIPs для доступных адресов туннеля.",
    handshake:
      "Нет рукопожатия WireGuard. Проверьте исходящий UDP на порт " +
      port +
      ", адрес узла, регистрацию и ключи.",
    disabled: "Протокол отключён в настройках сети.",
    trace_eof: "Соединение закрылось до получения ответа Cloudflare Trace. Проверьте выход с последнего сервера.",
    trace_family: "Cloudflare вернул адрес другого семейства IP.",
    timeout: "Истекло время ожидания Cloudflare Trace.",
    connect:
      "Не удалось подключиться к Cloudflare Trace через выбранный выход.",
    tunnel_start:
      "Не удалось запустить WireGuard. Проверьте конфигурацию туннеля и доступность UDP-сокета на VPS.",
    peer_dns: "Не удалось определить IP узла. Проверьте Endpoint и DNS.",
    cronet_auth: "Второй сервер отклонил авторизацию прокси (HTTP 407).",
    cronet_ca: "Не удалось открыть хранилище сертификатов Ubuntu.",
    cronet_library: "Не удалось загрузить библиотеку Cronet.",
    cronet_init: "Не удалось запустить сетевой стек Chromium.",
    cronet_connect: "Второй сервер отклонил CONNECT. Проверьте учётные данные и разрешённые порты.",
    cronet_stream: "Не удалось открыть поток через Chromium.",
    peer_acl: "Доступ к узлу запрещён серверными правилами ACL.",
    tls: "Не удалось проверить TLS-сертификат Cloudflare.",
    read: "Ошибка чтения ответа Cloudflare.",
    invalid_trace: "В ответе Trace нет выходного IP.",
    warp_off: "Cloudflare ответил, но не подтвердил WARP.",
    warp_plus_off: "Cloudflare не подтвердил WARP+. Проверьте подписку и привязку устройства.",
  };
  const reason =
    code && Object.hasOwn(messages, code)
      ? messages[code]
      : code?.startsWith("http_")
        ? "Cloudflare Trace вернул HTTP " + code.slice(5)
        : "Cloudflare Trace не подтвердил подключение.";
  return handshake
    ? reason +
        " Последнее рукопожатие WireGuard — " +
        new Date(handshake * 1000).toLocaleString("ru-RU") +
        "."
    : reason;
}
export function targets(c: Config) {
  return [
    "direct",
    "block",
    ...c.Exits.map((e) => e.Name),
    ...c.Groups.map((g) => g.Name),
  ];
}
export function assign(c: Config, user: string, name?: string) {
  const Users = { ...c.Users };
  if (name)
    Object.defineProperty(Users, user, {
      value: name,
      enumerable: true,
      configurable: true,
      writable: true,
    });
  else delete Users[user];
  return { ...c, Users };
}
export function referenced(c: Config, n: string) {
  return (
    c.Default === n ||
    Object.values(c.Users).includes(n) ||
    c.Rules.some((r) => r.Target === n) ||
    c.Groups.some((g) => g.Members.includes(n))
  );
}

// A probe always uses the persisted credentials, never a draft.
export function exitNeedsApply(exit: Exit, saved: Exit[]) {
  if (exit.Name === "direct") return false;
  const previous = saved.find((row) => row.Name === exit.Name);
  return (
    !previous ||
    (Object.keys({ ...previous, ...exit }) as (keyof Exit)[]).some(
      (field) => exit[field] !== previous[field],
    )
  );
}

export function exitProbeSummary(row: {
  IP?: string; IPv6?: string; Error4?: string; Error6?: string;
  DNS4?: string; DNS6?: string;
}, endpoint: string) {
  if (row.IP && !row.IPv6 && row.Error6 !== "disabled") {
    const reason = row.Error6 ? probeFailure(row.Error6, endpoint) : "Нет результата проверки IPv6.";
    return "Выход доступен по IPv4. IPv6: " + reason +
      (row.DNS6 === "failed" ? " DoH по IPv6 тоже не ответил. Проверьте исходящий IPv6 на последнем сервере каскада." : "");
  }
  if (row.IPv6 && !row.IP && row.Error4 !== "disabled")
    return "Выход доступен по IPv6. IPv4: " + probeFailure(row.Error4, endpoint);
  if (row.DNS4 === "failed" || row.DNS6 === "failed")
    return "Выход доступен, но DoH не ответил по " +
      [row.DNS4 === "failed" && "IPv4", row.DNS6 === "failed" && "IPv6"].filter(Boolean).join(" и ");
  return "Проверка пройдена";
}
