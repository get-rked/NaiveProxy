import { useEffect, useState } from "react";
import { Button, Card, Form, Select, Space, Typography } from "antd";
import { PlusOutlined } from "@ant-design/icons";
import { $ } from "../../shared/api";
import { RuleDialog, RuleTable } from "./RuleControls";
import { moveRule } from "./routingRules";
import { targets, type Config } from "./outboundModel";
import { serverMatch, splitMatch } from "./serverMatch";

type Draft = { action: string; kind: string; value: string; comment: string };
const kinds = [
  { value: "geo", label: "geo: — страна по IP" },
  { value: "service", label: "service: — сервис" },
  { value: "domain", label: "domain: — домен и поддомены" },
  { value: "cidr", label: "cidr: — сеть IPv4 или IPv6" },
];
const services = ["apple", "google", "youtube", "telegram"].map((value) => ({
  value,
  label: "service:" + value,
}));
const regions = new Intl.DisplayNames(["ru"], { type: "region" });
export default function ServerRules({
  config,
  update,
  busy,
}: {
  config: Config;
  update: (p: Partial<Config>) => void;
  busy: boolean;
}) {
  const [editor, setEditor] = useState<{ index: number; rule: Draft }>(),
    [error, fail] = useState(""),
    [countries, setCountries] = useState<string[]>([]);
  useEffect(() => {
    if (editor?.rule.kind !== "geo") return;
    let active = true;
    $<{ countries?: string[] }>("api/routing/geo")
      .then((v) => {
        if (active) setCountries(v.countries || []);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [editor?.rule.kind]);
  const rows = config.Rules;
  const actions = targets(config).map((value) => ({
    value,
    label: value === "direct" ? "Direct" : value === "block" ? "Block" : value,
  }));
  const countryOptions = Array.from(
    new Set([
      ...countries,
      ...rows
        .filter((r) => r.Match.startsWith("geo:"))
        .map((r) => r.Match.slice(4)),
    ]),
  )
    .filter((code) => /^[a-z]{2}$/.test(code))
    .map((value) => ({
      value,
      label: "geo:" + value + " — " + regions.of(value.toUpperCase()),
    }));
  const setRows = (Rules: Config["Rules"]) => update({ Rules });
  function openEditor(index: number) {
    const row = rows[index];
    fail("");
    setEditor({
      index,
      rule: {
        action: row?.Target ?? "direct",
        comment: row?.Comment ?? "",
        ...splitMatch(row?.Match ?? "domain:"),
      },
    });
  }
  function commitRule() {
    if (!editor) return;
    const { rule, index } = editor;
    try {
      const Match = serverMatch(rule.kind, rule.value);
      if (rows.some((r, i) => i !== index && r.Match === Match))
        return fail("Такое правило уже есть в таблице");
      const next = {
        ...rows[index],
        Match,
        Target: rule.action,
        Comment: rule.comment.trim(),
      };
      setRows(
        index < 0
          ? [...rows, next]
          : rows.map((r, i) => (i === index ? next : r)),
      );
      setEditor(undefined);
    } catch (e) {
      fail((e as Error).message);
    }
  }
  return (
    <Space direction="vertical" style={{ width: "100%" }}>
      <Form.Item
        label="Действие при аварии"
        extra="Выход для трафика, который не совпал с правилами. Резервный выход при сбое настраивается в группах."
      >
        <Select
          style={{ minWidth: 200 }}
          value={config.Default}
          options={actions}
          disabled={busy}
          onChange={(Default) => update({ Default })}
        />
      </Form.Item>
      <Card
        title="Правила маршрутизации"
        extra={
          <Button
            type="primary"
            icon={<PlusOutlined />}
            disabled={busy || rows.length >= 512}
            onClick={() => openEditor(-1)}
          >
            Добавить правило
          </Button>
        }
      >
        <Typography.Paragraph type="secondary">
          Правила проверяются сверху вниз. Для geo обновите базу стран в
          клиентской маршрутизации.
        </Typography.Paragraph>
        <RuleTable
          rows={rows.map((r) => ({
            action: r.Target,
            kind: splitMatch(r.Match).kind,
            label: r.Match,
            comment: r.Comment,
            disabled: r.Disabled,
          }))}
          saving={busy}
          fallback={config.Default}
          openEditor={openEditor}
          onMove={(from, to) => setRows(moveRule(rows, from, to))}
          onToggle={(index, Disabled) =>
            setRows(rows.map((r, i) => (i === index ? { ...r, Disabled } : r)))
          }
          onDelete={(index) => setRows(rows.filter((_, i) => i !== index))}
        />
      </Card>
      <RuleDialog
        editor={editor}
        editError={error}
        actions={actions}
        kinds={kinds}
        countryOptions={countryOptions}
        geositeOptions={services}
        close={() => setEditor(undefined)}
        edit={(patch) => {
          fail("");
          if (editor)
            setEditor({ ...editor, rule: { ...editor.rule, ...patch } });
        }}
        commitRule={commitRule}
      />
    </Space>
  );
}
