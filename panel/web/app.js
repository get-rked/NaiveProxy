const byId = (id) => document.getElementById(id);
const show = (id, value) => { byId(id).textContent = value == null || value === "" ? "—" : String(value); };

const moduleNames = {
  overview: "Обзор",
  users: "Пользователи",
  connections: "Соединения",
  settings: "Настройки",
};

function activateModule(name) {
  const selected = Object.hasOwn(moduleNames, name) ? name : "overview";
  document.querySelectorAll("[data-module]").forEach((page) => {
    page.hidden = page.dataset.module !== selected;
  });
  document.querySelectorAll("[data-module-link]").forEach((link) => {
    const active = link.dataset.moduleLink === selected;
    link.classList.toggle("active", active);
    if (active) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  });
  show("breadcrumb-current", moduleNames[selected]);
}

document.querySelectorAll("[data-module-link]").forEach((link) => {
  link.addEventListener("click", (event) => {
    event.preventDefault();
    const name = link.dataset.moduleLink;
    if (location.hash !== "#" + name) history.pushState(null, "", "#" + name);
    activateModule(name);
  });
});
window.addEventListener("hashchange", () => activateModule(location.hash.slice(1)));
window.addEventListener("popstate", () => activateModule(location.hash.slice(1)));
activateModule(location.hash.slice(1));

async function refreshStatus() {
  const button = byId("refresh");
  const error = byId("error");
  button.disabled = true;
  error.hidden = true;
  try {
    const response = await fetch("api/status", { cache: "no-store", credentials: "same-origin" });
    if (response.status === 401) { location.replace("login"); return; }
    if (!response.ok) throw new Error("Сервер вернул ошибку " + response.status);
    const data = await response.json();
    show("service", data.service);
    show("service-hint", data.service === "active" ? "Сервис запущен" : "Состояние службы");
    show("users", data.users_configured ? data.user_count : "Не настроены");
    show("transport", data.http3 ? "HTTP/3" : "HTTP/2");
    show("domain", data.domain);
    show("port", data.listen_port || "—");
    show("port-detail", data.listen_port ? "TCP/" + data.listen_port : "—");
    show("config-state", data.status === "configured" ? "Настроено" : "Не установлено");
    show("updated", "Обновлено: " + new Date().toLocaleTimeString());
  } catch (err) {
    error.textContent = "Не удалось получить состояние: " + err.message;
    error.hidden = false;
  } finally {
    button.disabled = false;
  }
}
byId("refresh").addEventListener("click", refreshStatus);
refreshStatus();

const csrfToken = () => sessionStorage.getItem("np-csrf-token") || "";
byId("logout").addEventListener("click", async () => {
  await fetch("api/logout", { method: "POST", headers: { "X-CSRF-Token": csrfToken() }, credentials: "same-origin" });
  sessionStorage.removeItem("np-csrf-token");
  location.replace("login");
});
byId("account-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.currentTarget;
  const message = byId("account-message");
  message.textContent = "";
  try {
    const response = await fetch("api/account", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrfToken() },
      credentials: "same-origin",
      body: JSON.stringify({
        username: form.username.value,
        current_password: form.current_password.value,
        new_password: form.new_password.value,
      }),
    });
    if (!response.ok) throw new Error(response.status === 401 ? "Текущий пароль неверен" : response.status === 403 ? "Сессия истекла или CSRF-токен недействителен" : "Не удалось обновить учётные данные");
    sessionStorage.removeItem("np-csrf-token");
    location.replace("login");
  } catch (error) {
    message.textContent = error.message;
  }
});
