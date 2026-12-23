import React, { useEffect, useState } from "react";
import { Alert, Button, Form, Input, Radio, Steps } from "antd";
import { $, post } from "../../shared/api";

const url = "api/outbounds/warp";
type Progress = { ID: number; Step: number; Running: boolean; Error: string };
const stages = [
  "Проверка службы и порта",
  "Установка Cloudflare One Client при отсутствии",
  "Создание mdm.xml",
  "Перезапуск warp-svc",
  "Проверка SOCKS5 · до 90 секунд",
];

export default function WarpSetup({
  block,
}: {
  block: (value: boolean) => void;
}) {
  const [auto, choose] = useState(false);
  const [team, setTeam] = useState(""),
    [id, setID] = useState(""),
    [secret, setSecret] = useState("");
  const [job, setJob] = useState<Progress>(),
    [error, fail] = useState(""),
    [busy, setBusy] = useState(false);
  const done = job?.Step === stages.length && !job.Running && !job.Error;
  useEffect(() => {
    block(auto && !done);
    return () => block(false);
  }, [auto, done, block]);
  useEffect(() => {
    let live = true;
    let timer: number;
    async function check() {
      try {
        const state = await $<Progress>(url);
        if (!live) return;
        if (job && state.ID !== job.ID) {
          fail("Задача изменилась. Проверьте состояние клиента.");
          setBusy(false);
          return;
        }
        if (state.Running || job) {
          choose(true);
          setJob(state);
          setBusy(state.Running);
          setSecret("");
        }
        if (state.Running) timer = window.setTimeout(check, 900);
      } catch {
        if (live) {
          fail(
            "Нет связи с менеджером. Проверьте состояние службы перед повтором.",
          );
          setBusy(false);
        }
      }
    }
    if (!job || job.Running) void check();
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [job?.ID, job?.Running]);
  async function start() {
    setBusy(true);
    fail("");
    try {
      const state = await post<Progress>(url, {
        Team: team,
        ClientID: id,
        Secret: secret,
      });
      setJob(state);
      setBusy(state.Running);
    } catch (e) {
      fail(String(e));
      setBusy(false);
    } finally {
      setSecret("");
    }
  }
  return (
    <>
      <Form.Item label="Cloudflare One Client · 127.0.0.1:40000">
        <Radio.Group
          disabled={busy}
          value={auto}
          onChange={(e) => {
            choose(e.target.value);
            setSecret("");
          }}
        >
          <Radio.Button value={true}>Автонастройка</Radio.Button>
          <Radio.Button value={false}>Готовый клиент</Radio.Button>
        </Radio.Group>
      </Form.Item>
      {!auto ? (
        <Alert
          showIcon
          type="info"
          message="Используется установленный клиент в режиме Local proxy с MASQUE через UDP."
          description="После применения нажмите «Проверить» для проверки Gateway. Лимит запроса Cloudflare — 10 секунд."
        />
      ) : (
        <>
          {!done && !busy && (
            <>
              <Alert
                showIcon
                type="warning"
                message="Если клиента нет, сервер установит cloudflare-mesh из репозитория Cloudflare (до 10 минут)."
                description="Разрешите регистрацию по Service Token (Service Auth) и выберите MASQUE в профиле. Секрет сохранится в /var/lib/cloudflare-warp/mdm.xml только для root. Служба перезапустится сразу для всего VPS. Отмена окна не удалит файл."
              />
              <Form.Item label="Имя команды Zero Trust">
                <Input
                  autoComplete="off"
                  placeholder="my-team"
                  value={team}
                  onChange={(e) => setTeam(e.target.value.trim().toLowerCase())}
                />
              </Form.Item>
              <Form.Item label="Client ID">
                <Input
                  autoComplete="off"
                  placeholder="….access"
                  value={id}
                  onChange={(e) => setID(e.target.value.trim())}
                />
              </Form.Item>
              <Form.Item label="Client Secret">
                <Input.Password
                  autoComplete="new-password"
                  value={secret}
                  onChange={(e) => setSecret(e.target.value.trim())}
                />
              </Form.Item>
              <Button
                type="primary"
                disabled={!team || !id.endsWith(".access") || !secret}
                onClick={start}
              >
                Установить и настроить WARP
              </Button>
            </>
          )}
          {busy && !job && <p>Запрос отправлен…</p>}
          {job && (
            <Steps
              style={{ marginTop: 16 }}
              size="small"
              direction="vertical"
              current={job.Step}
              status={
                job.Error || error ? "error" : done ? "finish" : "process"
              }
              items={stages.map((title) => ({ title }))}
            />
          )}
          {(error || job?.Error) && (
            <Alert type="error" showIcon message={error || job?.Error} />
          )}
          {done && (
            <Alert
              type="success"
              showIcon
              message="Локальный SOCKS5 отвечает"
              description="Нажмите ОК, затем «Применить» и «Проверить». Подтвердите регистрацию устройства в Zero Trust."
            />
          )}
        </>
      )}
    </>
  );
}
