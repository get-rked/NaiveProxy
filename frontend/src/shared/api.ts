export class ApiError extends Error {
  constructor(message: string, public readonly status: number) {
    super(message);
    this.name = "ApiError";
  }
}
export const $ = async <T = unknown>(url: string, init: RequestInit = {}): Promise<T> => {
  const response = await fetch(url, { credentials: "same-origin", cache: "no-store", ...init });
  if (response.status === 401 && url !== "api/login") {
    location.replace("login");
    throw new ApiError("Сессия завершена", response.status);
  }
  if (!response.ok) {
    const details = response.status === 403 ? "Сессия истекла или CSRF-токен недействителен" : (await response.text()).slice(0, 200) || "Ошибка сервера";
    throw new ApiError(details, response.status);
  }
  if ((url === "api/team/summary" || url === "api/outbounds" || url === "api/users/activity" || url === "api/users/activity?initial=1") && !init.method) {
    const token = response.headers.get("X-CSRF-Token");
    if (token) sessionStorage.setItem("np-csrf-token", token);
  }
  if (response.status === 204) return undefined as T;
  return await response.json() as T;
};
const csrfToken = (): string => sessionStorage.getItem("np-csrf-token") || "";
export const post = <TResponse = unknown, TPayload = unknown>(url: string, data: TPayload): Promise<TResponse> =>
  $<TResponse>(url, { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrfToken() }, body: JSON.stringify(data) });

// Browser-generated multipart boundary must not be overridden.
export const postForm = <TResponse = unknown>(url: string, data: FormData): Promise<TResponse> =>
  $<TResponse>(url, { method: "POST", headers: { "X-CSRF-Token": csrfToken() }, body: data });
