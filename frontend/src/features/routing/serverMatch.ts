export function splitMatch(match: string) {
  const i = match.indexOf(":");
  return { kind: match.slice(0, i), value: match.slice(i + 1) };
}
export function serverMatch(kind: string, raw: string) {
  const value = raw.trim().toLowerCase();
  if (!value) throw Error("Укажите значение правила");
  if (
    kind === "domain" &&
    (value.length > 253 ||
      !value
        .split(".")
        .every((s) => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(s)))
  )
    throw Error("Введите домен без протокола и пути");
  if (kind === "cidr") {
    const parts = value.split("/"),
      ip = parts[0],
      v6 = ip.includes(":");
    let valid = false;
    if (v6) {
      try {
        valid =
          /^[a-f0-9:.]+$/.test(ip) && !!new URL("http://[" + ip + "]").hostname;
      } catch {}
    } else
      valid =
        ip.split(".").length === 4 &&
        ip
          .split(".")
          .every((n) => /^(0|[1-9]\d{0,2})$/.test(n) && Number(n) <= 255);
    if (
      !valid ||
      parts.length !== 2 ||
      !/^\d{1,3}$/.test(parts[1]) ||
      Number(parts[1]) > (v6 ? 128 : 32)
    )
      throw Error("Укажите сеть с префиксом, например 192.0.2.0/24");
  }
  return kind + ":" + value;
}
