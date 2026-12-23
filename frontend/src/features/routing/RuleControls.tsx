import {
  Button,
  Table,
  Input,
  Typography,
  Switch,
  Modal,
  Alert,
  Tooltip,
  Tag,
  Select,
  Space,
} from "antd";
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  DeleteOutlined,
  EditOutlined,
} from "@ant-design/icons";
import { actions } from "./routingRules";
type Row = {
  action: string;
  kind: string;
  label: string;
  disabled?: boolean;
  comment?: string;
};
type TableRule = Row & { index: number; fallback?: boolean };
export function RuleTable({
  rows,
  saving,
  fallback,
  openEditor,
  onMove,
  onToggle,
  onDelete,
}: {
  rows: Row[];
  saving: boolean;
  fallback: string;
  openEditor: (index: number) => void;
  onMove: (from: number, to: number) => void;
  onToggle: (index: number, disabled: boolean) => void;
  onDelete: (index: number) => void;
}) {
  const cols = [
    {
      title: "№",
      width: 56,
      render: (_: unknown, r: TableRule) => r.index + 1,
    },
    {
      title: "Действие",
      width: 110,
      render: (_: unknown, r: TableRule) => {
        const a = actions.find((a) => a.value === r.action) || {
          color: "blue",
          label: r.action,
        };
        return (
          <Tag
            style={{
              maxWidth: 130,
              whiteSpace: "normal",
              overflowWrap: "anywhere",
            }}
            color={a.color}
          >
            {a.label}
          </Tag>
        );
      },
    },
    {
      title: "Вкл.",
      width: 68,
      render: (_: unknown, r: TableRule) =>
        r.fallback ? null : (
          <Switch
            size="small"
            aria-label={"Правило " + (r.index + 1)}
            checked={!r.disabled}
            disabled={saving}
            onChange={(enabled) => onToggle(r.index, !enabled)}
          />
        ),
    },
    {
      title: "Тип",
      width: 120,
      render: (_: unknown, r: TableRule) =>
        r.fallback
          ? "По умолчанию"
          : r.kind === "torrent"
            ? "protocol:"
            : r.kind,
    },
    {
      title: "Правило",
      render: (_: unknown, r: TableRule) => (
        <>
          <Typography.Text
            disabled={r.disabled}
            code={!r.fallback}
            style={{ overflowWrap: "anywhere" }}
          >
            {r.fallback ? "Весь остальной трафик (TCP)" : r.label}
          </Typography.Text>
          {r.comment && (
            <div style={{ overflowWrap: "anywhere" }}>
              <Typography.Text type="secondary">{r.comment}</Typography.Text>
            </div>
          )}
        </>
      ),
    },
    {
      title: "Управление",
      width: 176,
      render: (_: unknown, r: TableRule) =>
        r.fallback ? (
          <Typography.Text type="secondary">Последнее правило</Typography.Text>
        ) : (
          <Space size={2}>
            <Tooltip title="Выше">
              <Button
                aria-label="Поднять правило"
                type="text"
                size="small"
                icon={<ArrowUpOutlined />}
                disabled={saving || r.index === 0}
                onClick={() => onMove(r.index, r.index - 1)}
              />
            </Tooltip>
            <Tooltip title="Ниже">
              <Button
                aria-label="Опустить правило"
                type="text"
                size="small"
                icon={<ArrowDownOutlined />}
                disabled={saving || r.index === rows.length - 1}
                onClick={() => onMove(r.index, r.index + 1)}
              />
            </Tooltip>
            <Tooltip title="Редактировать">
              <Button
                aria-label="Редактировать правило"
                type="text"
                size="small"
                icon={<EditOutlined />}
                disabled={saving}
                onClick={() => openEditor(r.index)}
              />
            </Tooltip>
            <Tooltip title="Удалить">
              <Button
                aria-label="Удалить правило"
                type="text"
                size="small"
                danger
                icon={<DeleteOutlined />}
                disabled={saving}
                onClick={() => onDelete(r.index)}
              />
            </Tooltip>
          </Space>
        ),
    },
  ];
  return (
    <Table<TableRule>
      style={{ marginTop: 16 }}
      onRow={(row) =>
        row.fallback || saving
          ? {}
          : {
              draggable: true,
              onDragStart: (e) =>
                e.dataTransfer.setData(
                  "application/x-route-index",
                  String(row.index),
                ),
              onDragOver: (e) => e.preventDefault(),
              onDrop: (e) => {
                e.preventDefault();
                const index = e.dataTransfer.getData(
                  "application/x-route-index",
                );
                if (/^\d+$/.test(index)) onMove(Number(index), row.index);
              },
            }
      }
      size="middle"
      pagination={false}
      scroll={{ x: 760 }}
      rowKey={(r) => (r.fallback ? "fallback" : String(r.index))}
      columns={cols}
      dataSource={[
        ...rows.map((r, index) => ({ ...r, index })),
        {
          action: fallback,
          kind: "domain",
          label: "*",
          index: rows.length,
          fallback: true,
        },
      ]}
    />
  );
}
type Option<T = string> = { value: T; label: string };
type Draft<A, K> = { action: A; kind: K; value: string; comment?: string };
export function RuleDialog<A extends string, K extends string>({
  editor,
  editError,
  actions,
  kinds,
  countryOptions,
  geositeOptions,
  edit,
  close,
  commitRule,
}: {
  editor?: { index: number; rule: Draft<A, K> };
  editError: string;
  actions: Option<A>[];
  kinds: Option<K>[];
  countryOptions: Option[];
  geositeOptions: Option[];
  edit: (patch: Partial<Draft<A, K>>) => void;
  close: () => void;
  commitRule: () => void;
}) {
  return (
    <Modal
      title={
        editor && editor.index >= 0
          ? "Редактировать правило"
          : "Добавить правило"
      }
      open={!!editor}
      onCancel={close}
      onOk={commitRule}
      okText="Применить"
      cancelText="Отмена"
    >
      {editor && (
        <Space direction="vertical" size="middle" style={{ width: "100%" }}>
          <label style={{ display: "grid", gap: 6 }}>
            Действие
            <Select<A>
              value={editor.rule.action}
              options={actions.map(({ value, label }) => ({ value, label }))}
              onChange={(action) => edit({ action })}
            />
          </label>
          <label style={{ display: "grid", gap: 6 }}>
            Тип правила
            <Select<K>
              value={editor.rule.kind}
              options={kinds}
              onChange={(kind) => edit({ kind, value: "" })}
            />
          </label>
          {editor.rule.kind === "geo" ||
          ["geosite", "service"].includes(editor.rule.kind) ? (
            <label style={{ display: "grid", gap: 6 }}>
              Набор правил
              <Select
                showSearch
                optionFilterProp="label"
                placeholder="Поиск по коду или названию"
                value={editor.rule.value || undefined}
                options={
                  editor.rule.kind === "geo" ? countryOptions : geositeOptions
                }
                onChange={(value) => edit({ value })}
              />
              <Typography.Text type="secondary">
                {editor.rule.kind === "geo"
                  ? countryOptions.length + " доступных наборов"
                  : geositeOptions.length + " доступных наборов"}
              </Typography.Text>
            </label>
          ) : ["domain", "ip", "cidr", "asn"].includes(editor.rule.kind) ? (
            <label style={{ display: "grid", gap: 6 }}>
              Значение
              <Input
                value={editor.rule.value}
                placeholder={
                  editor.rule.kind === "asn"
                    ? "13335 или AS13335"
                    : ["ip", "cidr"].includes(editor.rule.kind)
                      ? "192.0.2.0/24"
                      : "example.org"
                }
                onChange={(e) => edit({ value: e.target.value })}
              />
            </label>
          ) : (
            <Typography.Text type="secondary">
              Унаследованное правило BitTorrent. Для блокировки используйте
              переключатель.
            </Typography.Text>
          )}
          <label style={{ display: "grid", gap: 6 }}>
            Комментарий
            <Input
              maxLength={120}
              value={editor.rule.comment || ""}
              onChange={(e) => edit({ comment: e.target.value })}
            />
          </label>
          {editError && <Alert type="error" message={editError} />}
        </Space>
      )}
    </Modal>
  );
}
