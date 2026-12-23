export type Exit = {
  Name: string;
  Type: string;
  Endpoint: string;
  Username: string;
  Secret: string;
  PublicKey: string;
  Addresses: string;
  Disabled: boolean;
};
export type Group = { Name: string; Mode: string; Members: string[] };
export type Config = {
  Default: string;
  Exits: Exit[];
  Groups: Group[];
  Rules: {
    Match: string;
    Target: string;
    Disabled?: boolean;
    Comment?: string;
  }[];
  Users: Record<string, string>;
};
export type Draft = { Revision: string; Config: Config };
export type Snapshot = { draft: Draft; users: string[] };
export const zeroTrust = "warp-zero-trust";
export const isWarp = (type: string) => type === "warp" || type === zeroTrust;
export const emptyExit = (Type: string): Exit => ({
  Name: "",
  Type,
  Endpoint: Type === zeroTrust ? "127.0.0.1:40000" : "",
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
      url.protocol !== "naive+https:" ||
      !url.username ||
      !url.password ||
      !url.hostname
    )
      throw Error("Нужна ссылка naive+https с логином и паролем");
    return {
      ...e,
      Endpoint: url.hostname + ":" + (url.port || 443),
      Username: decodeURIComponent(url.username),
      Secret: decodeURIComponent(url.password),
    };
  }
  if (!["warp", "wireguard"].includes(type))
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
    if (k === "address" && values.has(k)) {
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
  const allowed = (values.get("allowedips") || "")
    .split(",")
    .map((x) => x.trim());
  if (
    allowed.some((x) => x !== "0.0.0.0/0" && x !== "::/0") ||
    e.Addresses.split(",").some(
      (a) => !allowed.includes(a.includes(":") ? "::/0" : "0.0.0.0/0"),
    )
  )
    throw Error(
      "Нужен профиль с полным маршрутом для каждого семейства адресов",
    );
  return e;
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
    (Object.keys(exit) as (keyof Exit)[]).some(
      (field) => exit[field] !== previous[field],
    )
  );
}
