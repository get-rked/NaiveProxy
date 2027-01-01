import React, { useEffect, useState } from "react";
import { Form, Select, Typography } from "antd";
import { $ } from "../../shared/api";

type Targets = { names: string[]; current: string };

export function UserExit({ user = "" }: { user?: string }) {
  const [targets, setTargets] = useState<Targets>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    setTargets(undefined);
    setFailed(false);
    $<Targets>("api/users/targets?username=" + encodeURIComponent(user), {
      signal: controller.signal,
    })
      .then((data) => {
        if (!controller.signal.aborted) setTargets(data);
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true);
      });
    return () => controller.abort();
  }, [user]);
  if (!targets)
    return (
      <Typography.Text type="secondary">
        {failed
          ? "Маршруты недоступны. Существующий маршрут останется без изменений."
          : "Загрузка маршрутов…"}
      </Typography.Text>
    );
  return (
    <Form.Item
      label="Исходящее подключение"
      name="outbound"
      preserve={false}
      initialValue={targets.current}
    >
      <Select
        options={[
          { value: "", label: "По правилам сервера" },
          ...targets.names.map((value) => ({ value, label: value })),
        ]}
      />
    </Form.Item>
  );
}
