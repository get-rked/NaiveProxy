import React, { useEffect, useState } from "react";
import { Alert, Button, Card, Col, Form, Row, Select, Space, Typography } from "antd";
import { $, post } from "../../shared/api";
import type { Draft, Snapshot } from "../routing/outboundModel";

type Source = { ip: string; device: string; family: number };
type NetworkSnapshot = Snapshot & { sources: Source[] };
const url = "api/outbounds";

export default function NetworkSettings() {
  const [snapshot, setSnapshot] = useState<NetworkSnapshot>();
  const [ipv4, setIPv4] = useState("");
  const [ipv6, setIPv6] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);

  async function load(signal?: AbortSignal) {
    setLoading(true);
    setError("");
    setSaved(false);
    try {
      const data = await $<NetworkSnapshot>(url, { signal });
      if (signal?.aborted) return;
      if (!Array.isArray(data.sources)) throw Error("Обновите панель для выбора адресов.");
      setSnapshot(data);
      setIPv4(data.draft.Config.SourceIPv4 ?? "");
      setIPv6(data.draft.Config.SourceIPv6 ?? "");
    } catch (e) {
      if (!signal?.aborted) setError(String(e));
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }
  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, []);

  const cfg = snapshot?.draft.Config;
  const changed = ipv4 !== (cfg?.SourceIPv4 ?? "") || ipv6 !== (cfg?.SourceIPv6 ?? "");
  const invalid = ipv4 === "off" && ipv6 === "off";
  function missing(value: string) {
    return !!value && value !== "off" && !snapshot?.sources.some(s => s.ip === value);
  }
  const unavailable = !!snapshot && (missing(ipv4) || missing(ipv6));
  async function apply() {
    if (!snapshot || saving || invalid || unavailable || !changed) return;
    setSaving(true);
    setError("");
    setSaved(false);
    try {
      const draft = await post<Draft>(url, {
        ...snapshot.draft,
        Config: { ...snapshot.draft.Config, SourceIPv4: ipv4, SourceIPv6: ipv6 },
      });
      setSnapshot({ ...snapshot, draft });
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  }
  return <Card className="atlas-settings-card" title="Исходящий IP-адрес" loading={loading}>
    <Typography.Paragraph>Выберите адрес для прямого доступа в интернет и подключения к следующему прокси. Входящие подключения останутся без изменений.</Typography.Paragraph>
    <Form layout="vertical" disabled={saving || loading} onFinish={apply}>
      <Row gutter={16}>
        {[4, 6].map(family => {
          const value = family === 4 ? ipv4 : ipv6;
          return <Col xs={24} lg={12} key={family}>
            <Form.Item label={"IPv" + family} htmlFor={"source-" + family}>
              <Select id={"source-" + family} value={value} disabled={saving || !snapshot}
                onChange={next => {
                  (family === 4 ? setIPv4 : setIPv6)(next);
                  setSaved(false);
                  setError("");
                }}
                options={[
                  { value: "", label: "Автоматически" },
                  ...(snapshot?.sources ?? []).filter(s => s.family === family)
                    .map(s => ({ value: s.ip, label: s.ip + " · " + s.device })),
                  ...(missing(value) ? [{ value, label: value + " · недоступен", disabled: true }] : []),
                  { value: "off", label: "Отключить IPv" + family },
                ]}/>
            </Form.Item>
          </Col>;
        })}
      </Row>
      <Typography.Paragraph type="secondary">Если включены оба семейства, выбор между ними зависит от адресов назначения. Чтобы выходить только по IPv6, отключите IPv4. Сайты без IPv6 тогда будут недоступны напрямую.</Typography.Paragraph>
      <Typography.Paragraph type="secondary">WARP и WireGuard используют настройки туннеля. При NAT публичный адрес может отличаться от выбранного.</Typography.Paragraph>
      <Space direction="vertical" style={{width:"100%"}}>
        {invalid && <Alert showIcon type="warning" message="Оставьте включённым хотя бы одно семейство адресов."/>}
        {unavailable && <Alert showIcon type="warning" message="Адрес отсутствует на сервере. Выберите доступный IP или автоматический режим."/>}
        {error && <Alert showIcon type="error" message={error}/>}
        {saved && <Alert showIcon type="success" message="Настройки применены к новым соединениям. При отключении или включении IPv4 или IPv6 обновите подписки sing-box и перезапустите подключение."/>}
        <Space wrap>
          <Button type="primary" htmlType="submit" loading={saving} disabled={!changed || !snapshot || invalid || unavailable}>Применить</Button>
          <Button onClick={() => void load()}>Обновить список</Button>
        </Space>
      </Space>
    </Form>
  </Card>;
}
