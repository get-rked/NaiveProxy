export const $ = async <T = any>(url: string, init: RequestInit = {}): Promise<T> => {
  const response = await fetch(url, { credentials: "same-origin", cache: "no-store", ...init });
  if (response.status === 401) {
    location.replace("login");
    throw new Error("Сессия завершена");
  }
  if (!response.ok) {
    const details = response.status === 403
      ? "Сессия истекла или CSRF-токен недействителен"
      : (await response.text()).slice(0, 200) || "Ошибка сервера";
    throw new Error(details);
  }
  return response.status === 204 ? undefined as T : await response.json() as T;
};

const csrfToken = (): string => sessionStorage.getItem("np-csrf-token") || "";

export const post = <T = unknown>(url: string, data: T) =>
  $<any>(url, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrfToken() },
    body: JSON.stringify(data),
  });
