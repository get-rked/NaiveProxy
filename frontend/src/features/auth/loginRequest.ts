export async function loginRequest(fields: FormData, signal: AbortSignal) {
  const username = String(fields.get("username") ?? "");
  const password = String(fields.get("password") ?? "");
  const code = String(fields.get("code") ?? "").trim();
  if (!username || !password) throw new Error("Введите логин и пароль.");

  const options = { credentials: "same-origin", cache: "no-store", redirect: "error", signal } as const;
  const response = await fetch("api/login", {
    ...options, method: "POST", headers: {"Content-Type": "application/json"},
    body: JSON.stringify({ username, password, code })
  });
  if (response.status === 401) {
    const totp = (await response.text()).includes("TOTP");
    throw new Error(totp ? "Введите новый код TOTP." : "Неверный логин или пароль.");
  }
  if (response.status === 429) throw new Error("Слишком много попыток или активных сессий. Попробуйте позже.");
  if (response.status === 403) throw new Error("Сервер отклонил запрос. Откройте панель по её прямому HTTPS-адресу.");
  if (!response.ok) throw new Error(`Ошибка входа (HTTP ${response.status}).`);
  const result = await response.json();
  if (typeof result?.csrf_token !== "string" || !result.csrf_token || result.username !== username)
    throw new Error("Сервер вернул некорректный ответ при входе.");
  // A missing session cookie used to silently redirect the dashboard back to login.
  const session = await fetch("api/account", options);
  if (session.status === 401) throw new Error("Сессия не сохранилась. Проверьте cookies и адрес панели.");
  if (!session.ok) throw new Error(`Ошибка проверки сессии (HTTP ${session.status}).`);
  if ((await session.json())?.username !== username) throw new Error("Не удалось подтвердить сессию администратора.");
  return result.csrf_token as string;
}
