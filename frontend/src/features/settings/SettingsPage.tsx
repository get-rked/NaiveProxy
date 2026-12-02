import React from "react";
import {Button,Card,Form,Input,Typography} from "antd";

type Props = {
  onSave: (values: {username: string; current_password: string; new_password: string}) => void;
};

export default function SettingsPage({onSave}: Props) {
  const [form] = Form.useForm();
  return <>
    <div className="page-heading">
      <div>
        <Typography.Title level={3}>Настройки</Typography.Title>
        <Typography.Text type="secondary">Безопасность панели управления</Typography.Text>
      </div>
    </div>
    <Card title="Учётная запись администратора">
      <Form form={form} layout="vertical" onFinish={onSave}>
        <Form.Item name="username" label="Новый логин" rules={[{required:true,min:3,max:64}]}>
          <Input autoComplete="username"/>
        </Form.Item>
        <Form.Item name="current_password" label="Текущий пароль" rules={[{required:true}]}>
          <Input.Password autoComplete="current-password"/>
        </Form.Item>
        <Form.Item name="new_password" label="Новый пароль" rules={[{required:true,min:16,max:256}]}>
          <Input.Password autoComplete="new-password"/>
        </Form.Item>
        <Button type="primary" htmlType="submit">Сохранить</Button>
      </Form>
    </Card>
  </>;
}
