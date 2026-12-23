import React, { useEffect, useRef, useState } from "react";
import { Alert, Button, Checkbox, Input, Form, Steps } from "antd";
import { post } from "../../shared/api";
import type { Exit } from "./outboundModel";

export type WireGuardResult = {
  ID: string;
  Step: number;
  Error: string;
  Exit?: Exit;
  ClientPublicKey: string;
};
export default function WireGuardSetup({
  plus,
  onProfile,
  busy,
  setBusy,
  existing,
}: {
  plus: boolean;
  onProfile: (result: WireGuardResult) => void;
  busy: boolean;
  setBusy: (busy: boolean) => void;
  existing: boolean;
}) {
  const [consent, agree] = useState(false),
    [stage, step] = useState(-1),
    [error, fail] = useState("");
  const [license, setLicense] = useState("");
  const valid = !plus || /^[a-zA-Z0-9-]{8,128}$/.test(license);
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  async function generate() {
    if (!consent || busy || !valid) return;
    setBusy(true);
    fail("");
    step(0);
    try {
      let state = await post<WireGuardResult>("api/outbounds/wgcf", {
        AcceptTerms: true,
        ...(plus ? { Plus: true, License: license } : {}),
      });
      const until = Date.now() + 210000;
      while (active.current) {
        step(!plus && state.Step > 2 ? state.Step - 1 : state.Step);
        if (state.Error) throw Error(state.Error);
        if (state.Exit) {
          onProfile(state);
          agree(false);
          break;
        }
        if (Date.now() > until) throw Error("Истекло время регистрации");
        await new Promise((resolve) => window.setTimeout(resolve, 900));
        if (!active.current) return;
        state = await post<WireGuardResult>("api/outbounds/wgcf?poll=1", {
          ID: state.ID,
        });
      }
    } catch (e) {
      if (active.current) fail(String(e));
    } finally {
      if (active.current) { setLicense(""); setBusy(false); }
    }
  }
  return (
    <div style={{ marginBottom: 16 }}>
      {plus && (
        <Form.Item label="Ключ лицензии WARP+" extra="Каждая генерация добавляет устройство в подписку. Панель не сохраняет лицензию.">
          <Input.Password autoComplete="new-password" value={license} disabled={busy}
            status={license && !valid ? "error" : undefined}
            onChange={e => setLicense(e.target.value.trim())} />
        </Form.Item>
      )}
      <Checkbox
        checked={consent}
        disabled={busy}
        onChange={(e) => agree(e.target.checked)}
      >
        Принимаю{" "}
        <a
          target="_blank"
          rel="noreferrer"
          href="https://www.cloudflare.com/application/terms/"
        >
          условия Cloudflare
        </a>{" "}
        для регистрации нового устройства через неофициальный клиент wgcf
      </Checkbox>
      <Button
        style={{ marginBlock: 12 }}
        type="primary"
        loading={busy}
        disabled={!consent || !valid}
        onClick={generate}
      >
        {existing ? "Сгенерировать заново" : "Сгенерировать конфигурацию"}
      </Button>
      {stage >= 0 && (
        <Steps
          size="small"
          direction="vertical"
          current={stage}
          status={error ? "error" : stage === (plus ? 4 : 3) ? "finish" : "process"}
          items={[
            "Загрузка и проверка wgcf",
            "Генерация ключей и регистрация в Cloudflare",
            ...(plus ? ["Привязка лицензии WARP+"] : []),
            "Получение адресов и сборка профиля",
          ].map((title) => ({ title }))}
        />
      )}
      {error && <Alert showIcon type="error" message={error} />}
      {stage === (plus ? 4 : 3) && !error && (
        <Alert
          showIcon
          type="success"
          message="Профиль готов. Нажмите ОК и «Применить» для сохранения и проверки подключения."
        />
      )}
    </div>
  );
}
