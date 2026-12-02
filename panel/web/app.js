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
  if (selected === "connections") loadConnections();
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

const connectionForm = byId("connection-form");
if (connectionForm) {
  connectionForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    const submit = connectionForm.querySelector("button[type='submit']");
    const domain = connectionForm.elements.namedItem("domain").value.trim();
    const http3 = connectionForm.elements.namedItem("http3").value === "true";
    submit.disabled = true;
    setUserMessage("connection-update-message", "Проверяем DNS и применяем настройки. Это может занять несколько минут…");
    try {
      const response = await fetch("api/connection/update", { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrfToken() }, credentials: "same-origin", body: JSON.stringify({ domain, http3 }) });
      if (response.status === 401) { location.replace("login"); return; }
      if (response.status === 403) throw new Error("Сессия истекла или CSRF-токен недействителен");
      if (response.status === 400) throw new Error("Укажите корректный DNS-домен");
      if (!response.ok) throw new Error("Не удалось запустить изменение подключения");
      const accepted = await response.json();
      if (!accepted.operation_id) throw new Error("Сервер не вернул идентификатор операции");
      await waitForUserOperation(accepted.operation_id);
      setUserMessage("connection-update-message", "Подключение обновлено. Проверяю TLS…", "success");
      await refreshStatus();
      await loadConnections();
      await loadUsers();
      await checkConnectionTLS();
      setUserMessage("connection-update-message", "Настройки применены. Результат TLS-проверки показан в блоке диагностики.", "success");
    } catch (error) {
      setUserMessage("connection-update-message", error.message, "error");
    } finally { submit.disabled = false; }
  });
}


function setUserMessage(id, message, state) {
  const target = byId(id);
  if (!target) return;
  target.textContent = message;
  if (state) target.dataset.state = state;
  else delete target.dataset.state;
}

async function startUserOperation(action, payload) {
  const response = await fetch("api/users/" + action, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrfToken() },
    credentials: "same-origin",
    body: JSON.stringify(payload),
  });
  if (response.status === 401) { location.replace("login"); throw new Error("Сессия завершена"); }
  if (response.status === 403) throw new Error("Сессия истекла или CSRF-токен недействителен");
  if (response.status === 400) throw new Error("Проверьте логин и пароль");
  if (!response.ok) throw new Error("Не удалось запустить изменение пользователя");
  const accepted = await response.json();
  if (!accepted.operation_id) throw new Error("Сервер не вернул идентификатор операции");
  return waitForUserOperation(accepted.operation_id);
}

async function waitForUserOperation(operationId) {
  for (let attempt = 0; attempt < 300; attempt += 1) {
    await new Promise((resolve) => setTimeout(resolve, 1500));
    let response;
    try {
      response = await fetch("api/operations/" + encodeURIComponent(operationId), {
        cache: "no-store",
        credentials: "same-origin",
      });
    } catch (_) {
      continue;
    }
    if (response.status === 401) { location.replace("login"); throw new Error("Сессия завершена"); }
    if (response.status === 503 || response.status >= 500) continue;
    if (!response.ok) throw new Error("Не удалось получить состояние операции");
    const result = await response.json();
    if (result.status === "succeeded") return result;
    if (result.status === "failed") throw new Error("Операция не завершена. Проверьте состояние сервера через менеджер");
    if (result.status !== "accepted" && result.status !== "running") {
      throw new Error("Сервер вернул неизвестное состояние операции");
    }
  }
  throw new Error("Операция выполняется дольше ожидаемого. Обновите данные позже");
}

async function loadUsers() {
  const list = byId("users-list");
  const total = byId("users-total");
  const error = byId("users-load-error");
  const selector = byId("user-rotate-username");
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
    if (selector) {
      selector.replaceChildren();
      const placeholder = document.createElement("option");
      placeholder.value = "";
      placeholder.textContent = usernames.length ? "Выберите пользователя" : "Нет пользователей";
      selector.append(placeholder);
      usernames.forEach((username) => {
        const option = document.createElement("option");
        option.value = username;
        option.textContent = username;
        selector.append(option);
      });
      selector.disabled = usernames.length === 0;
    }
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
      const actions = document.createElement("div");
      actions.className = "user-list-actions";
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "button button-secondary";
      remove.textContent = "Удалить";
      remove.addEventListener("click", async () => {
        if (!window.confirm("Удалить пользователя " + username + "?")) return;
        remove.disabled = true;
        setUserMessage("users-action-message", "Применяем удаление пользователя…");
        try {
          await startUserOperation("delete", { username });
          setUserMessage("users-action-message", "Пользователь удалён", "success");
          await loadUsers();
          refreshStatus();
        } catch (mutationError) {
          setUserMessage("users-action-message", mutationError.message, "error");
          remove.disabled = false;
        }
      });
      actions.append(remove);

      const reveal = document.createElement("button");
      reveal.type = "button";
      reveal.className = "button button-secondary";
      reveal.textContent = "Подключение";
      const details = document.createElement("div");
      details.className = "user-client-details";
      details.hidden = true;
      let detailsLoaded = false;
      reveal.addEventListener("click", async () => {
        if (!details.hidden) {
          details.hidden = true;
          reveal.textContent = "Подключение";
          return;
        }
        details.hidden = false;
        reveal.textContent = "Скрыть";
        if (detailsLoaded) return;
        details.replaceChildren();
        const loading = document.createElement("p");
        loading.className = "diagnostic-empty";
        loading.textContent = "Загружаем ссылки и QR-коды…";
        details.append(loading);
        reveal.disabled = true;
        try {
          const response = await fetch("api/users/" + encodeURIComponent(username) + "/clients", { cache: "no-store", credentials: "same-origin" });
          if (response.status === 401) { location.replace("login"); return; }
          if (!response.ok) throw new Error(response.status === 404 ? "Данные подключения пока недоступны" : "Сервер вернул ошибку " + response.status);
          const bundle = await response.json();
          details.replaceChildren();
          const makeClientCard = (title, link, qr, label) => {
            const card = document.createElement("section");
            card.className = "user-client-card";
            const heading = document.createElement("strong");
            heading.className = "user-client-heading";
            heading.textContent = title;
            const linkText = document.createElement("div");
            linkText.className = "user-client-link";
            linkText.textContent = link;
            const image = document.createElement("img");
            image.className = "user-client-qr";
            image.alt = "QR-код " + title + " для " + username;
            image.src = "data:image/png;base64," + qr;
            const actions = document.createElement("div");
            actions.className = "user-client-actions";
            const copy = document.createElement("button");
            copy.type = "button";
            copy.className = "button button-secondary";
            copy.textContent = "Копировать ссылку";
            copy.addEventListener("click", async () => {
              try {
                await navigator.clipboard.writeText(link);
                copy.textContent = "Скопировано";
              } catch (_) {
                copy.textContent = "Копирование недоступно";
              }
            });
            actions.append(copy);
            card.append(heading, linkText, image, actions);
            return card;
          };
          details.append(
            makeClientCard("Naive", bundle.naive_link, bundle.naive_qr, "Naive"),
            makeClientCard("Shadowrocket", bundle.shadowrocket_link, bundle.shadowrocket_qr, "Shadowrocket")
          );
          detailsLoaded = true;
        } catch (clientError) {
          details.replaceChildren();
          const message = document.createElement("p");
          message.className = "diagnostic-error";
          message.textContent = "Не удалось получить данные подключения: " + clientError.message;
          details.append(message);
        } finally {
          reveal.disabled = false;
        }
      });
      actions.append(reveal);
      item.append(number, name, state, actions, details);
      list.append(item);
    });
  } catch (err) {
    list.replaceChildren();
    total.textContent = "Недоступно";
    error.textContent = "Не удалось загрузить пользователей: " + err.message;
    error.hidden = false;
  }
}

const createUserForm = byId("user-create-form");
if (createUserForm) {
  createUserForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    const username = createUserForm.elements.namedItem("username").value.trim();
    const password = createUserForm.elements.namedItem("password").value;
    const submit = createUserForm.querySelector('button[type="submit"]');
    submit.disabled = true;
    setUserMessage("user-create-message", "Применяем изменение…");
    try {
      await startUserOperation("create", { username, password });
      createUserForm.reset();
      setUserMessage("user-create-message", "Пользователь добавлен", "success");
      await loadUsers();
      refreshStatus();
    } catch (err) {
      setUserMessage("user-create-message", err.message, "error");
    } finally {
      submit.disabled = false;
    }
  });
}

const rotateUserForm = byId("user-rotate-form");
if (rotateUserForm) {
  rotateUserForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    const username = rotateUserForm.elements.namedItem("username").value;
    const password = rotateUserForm.elements.namedItem("password").value;
    if (!username) return;
    const submit = rotateUserForm.querySelector('button[type="submit"]');
    submit.disabled = true;
    setUserMessage("user-rotate-message", "Применяем новый пароль…");
    try {
      await startUserOperation("rotate", { username, password });
      rotateUserForm.reset();
      setUserMessage("user-rotate-message", "Пароль обновлён", "success");
      await loadUsers();
      refreshStatus();
    } catch (err) {
      setUserMessage("user-rotate-message", err.message, "error");
    } finally {
      submit.disabled = false;
    }
  });
}

async function loadConnections() {
  const list = byId("connections-list");
  const total = byId("connections-total");
  const error = byId("connections-load-error");
  if (!list || !total || !error) return;
  error.hidden = true;
  list.replaceChildren();
  const loading = document.createElement("p");
  loading.className = "diagnostic-empty";
  loading.textContent = "Загружаем список подключений…";
  list.append(loading);
  try {
    const response = await fetch("api/connections", { cache: "no-store", credentials: "same-origin" });
    if (response.status === 401) { location.replace("login"); return; }
    if (!response.ok) throw new Error("Сервер вернул ошибку " + response.status);
    const data = await response.json();
    const connections = Array.isArray(data.connections) ? data.connections : [];
    total.textContent = connections.length ? "1 подключение" : "Не настроено";
    list.replaceChildren();
    if (connections.length === 0) {
      const empty = document.createElement("p");
      empty.className = "diagnostic-empty";
      empty.textContent = "Подключения ещё не настроены.";
      list.append(empty);
      show("connection-domain", "—");
      show("connection-port", "—");
      show("connection-transport", "—");
      if (connectionForm) { connectionForm.elements.namedItem("domain").value = ""; connectionForm.elements.namedItem("http3").value = "false"; }
      return;
    }
    const primary = connections[0];
    show("connection-domain", primary.domain);
    show("connection-port", primary.port);
    show("connection-transport", (primary.protocols || []).join(" + ").toUpperCase());
    if (connectionForm) { connectionForm.elements.namedItem("domain").value = primary.domain; connectionForm.elements.namedItem("http3").value = (primary.protocols || []).includes("http3") ? "true" : "false"; }
    if (primary) {
      const item = document.createElement("div");
      item.className = "connection-list-item";
      item.setAttribute("role", "listitem");
      const number = document.createElement("span");
      number.className = "connection-list-index";
      number.textContent = "01";
      const main = document.createElement("div");
      main.className = "connection-list-main";
      const name = document.createElement("strong");
      name.className = "connection-list-name";
      name.textContent = "Основное подключение";
      const domain = document.createElement("span");
      domain.className = "connection-list-domain";
      domain.textContent = primary.domain + ":" + primary.port;
      const meta = document.createElement("div");
      meta.className = "connection-list-meta";
      (primary.protocols || []).forEach((protocol) => {
        const tag = document.createElement("span");
        tag.className = "connection-protocol";
        tag.textContent = protocol.toUpperCase();
        meta.append(tag);
      });
      main.append(name, domain);
      item.append(number, main, meta);
      list.append(item);
    }
  } catch (err) {
    list.replaceChildren();
    total.textContent = "Недоступно";
    error.textContent = "Не удалось загрузить подключения: " + err.message;
    error.hidden = false;
  }
}
