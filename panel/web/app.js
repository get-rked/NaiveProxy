const byId = (id) => document.getElementById(id);
const show = (id, value) => { byId(id).textContent = value == null || value === "" ? "—" : String(value); };
async function refreshStatus() {
  const button = byId("refresh");
  const error = byId("error");
  button.disabled = true;
  error.hidden = true;
  try {
    const response = await fetch("/api/status", { cache: "no-store", credentials: "same-origin" });
    if (!response.ok) throw new Error("Сервер вернул ошибку " + response.status);
    const data = await response.json();
    show("service", data.service);
    show("service-hint", data.service === "active" ? "Сервис запущен" : "Состояние службы");
    show("users", data.users_configured ? data.user_count : "Не настроены");
    show("transport", data.http3 ? "HTTP/3" : "HTTP/2");
    show("domain", data.domain);
    show("probe", data.probe_domain);
    show("port", data.listen_port ? "TCP/" + data.listen_port : "—");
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
