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
  if (selected === "users") loadUsers();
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
    show("connection-domain", data.domain);
    show("connection-transport", data.http3 ? "HTTP/3" : "HTTP/2");
    show("connection-port", data.listen_port || "—");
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


const diagnosticStatusNames = {
  tls_valid: "TLS исправен",
  tls_invalid: "Сертификат не прошёл проверку",
  dns_error: "Ошибка DNS",
  tls_unreachable: "Сервер недоступен",
  tls_handshake_error: "Ошибка TLS handshake",
  certificate_missing: "Сертификат отсутствует",
  invalid_target: "Некорректный домен или порт",
};

function addDiagnosticLine(container, label, value) {
  const line = document.createElement("div");
  line.className = "diagnostic-line";
  const name = document.createElement("span");
  name.className = "diagnostic-label";
  name.textContent = label;
  const content = document.createElement("strong");
  content.textContent = value == null || value === "" ? "—" : String(value);
  line.append(name, content);
  container.append(line);
}

async function checkConnectionTLS() {
  const button = byId("tls-check");
  const results = byId("tls-results");
  const summary = byId("connection-tls-summary");
  const checkedAt = byId("tls-checked-at");
  button.disabled = true;
  button.textContent = "Проверка…";
  summary.textContent = "Проверяется";
  results.replaceChildren();
  const loading = document.createElement("p");
  loading.className = "diagnostic-empty";
  loading.textContent = "Проверяем DNS и TLS-сертификат текущего подключения…";
  results.append(loading);
  try {
    const response = await fetch("api/connection/diagnostics", { cache: "no-store", credentials: "same-origin" });
    if (response.status === 401) { location.replace("login"); return; }
    if (!response.ok) throw new Error("Сервер вернул ошибку " + response.status);
    const data = await response.json();
    const statusName = diagnosticStatusNames[data.status] || "Неизвестный результат";
    summary.textContent = statusName;
    checkedAt.textContent = "Проверено: " + new Date(data.checked_at).toLocaleString();
    results.replaceChildren();
    results.classList.toggle("diagnostic-result-good", data.status === "tls_valid");
    results.classList.toggle("diagnostic-result-bad", data.status !== "tls_valid");
    addDiagnosticLine(results, "Домен", data.domain);
    addDiagnosticLine(results, "DNS-адреса", (data.resolved_ips || []).join(", ") || "Не найдены");
    addDiagnosticLine(results, "Результат TLS", statusName);
    if (data.tls_version) addDiagnosticLine(results, "Версия TLS", data.tls_version);
    if (data.cipher_suite) addDiagnosticLine(results, "Шифр", data.cipher_suite);
    if (data.subject) addDiagnosticLine(results, "Сертификат", data.subject);
    if (data.issuer) addDiagnosticLine(results, "Издатель", data.issuer);
    if (data.not_after) {
      addDiagnosticLine(results, "Действителен до", new Date(data.not_after).toLocaleString());
      addDiagnosticLine(results, "Осталось дней", data.days_remaining);
    }
    if (data.error) {
      const error = document.createElement("p");
      error.className = "diagnostic-error";
      error.textContent = data.error;
      results.append(error);
    }
  } catch (error) {
    summary.textContent = "Проверка не удалась";
    results.replaceChildren();
    const message = document.createElement("p");
    message.className = "diagnostic-error";
    message.textContent = error.message;
    results.append(message);
  } finally {
    button.disabled = false;
    button.textContent = "Проверить DNS и TLS";
  }
}
byId("tls-check").addEventListener("click", checkConnectionTLS);


async function loadUsers() {
  const list = byId("users-list");
  const total = byId("users-total");
  const error = byId("users-load-error");
  if (!list || !total || !error) return;
  error.hidden = true;
  list.replaceChildren();
  const loading = document.createElement("p");
  loading.className = "diagnostic-empty";
  loading.textContent = "Загружаем список пользователей…";
  list.append(loading);
  try {
    const response = await fetch("api/users", { cache: "no-store", credentials: "same-origin" });
    if (response.status === 401) { location.replace("login"); return; }
    if (!response.ok) throw new Error("Сервер вернул ошибку " + response.status);
    const data = await response.json();
    const usernames = Array.isArray(data.users) ? data.users : [];
    total.textContent = "Всего: " + usernames.length;
    list.replaceChildren();
    if (usernames.length === 0) {
      const empty = document.createElement("p");
      empty.className = "diagnostic-empty";
      empty.textContent = "Пользователи ещё не добавлены.";
      list.append(empty);
      return;
    }
    usernames.forEach((username, index) => {
      const item = document.createElement("div");
      item.className = "user-list-item";
      item.setAttribute("role", "listitem");
      const number = document.createElement("span");
      number.className = "user-list-index";
      number.textContent = String(index + 1).padStart(2, "0");
      const name = document.createElement("strong");
      name.className = "user-list-name";
      name.textContent = username;
      const state = document.createElement("span");
      state.className = "user-list-state";
      state.textContent = "Активен";
      item.append(number, name, state);
      list.append(item);
    });
  } catch (err) {
    list.replaceChildren();
    total.textContent = "Недоступно";
    error.textContent = "Не удалось загрузить пользователей: " + err.message;
    error.hidden = false;
  }
}
