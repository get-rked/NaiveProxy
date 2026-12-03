import React from "react";
import {Alert,Button,Card,Form,Input,Typography} from "antd";

type Props={onSave:(values:{username:string;current_password:string;new_password:string})=>void};

export default function SettingsPage({onSave}:Props) {
 const [form]=Form.useForm();
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>Настройки</Typography.Title><Typography.Text type="secondary">Безопасность и доступ к панели управления</Typography.Text></div></div>
  <Card title="Учётная запись администратора" className="settings-card">
   <Alert type="info" showIcon message="После сохранения потребуется войти в панель заново." description="Новый пароль должен содержать не менее 16 символов. Используйте уникальный пароль."/>
   <Form form={form} layout="vertical" className="settings-form" onFinish={values=>onSave({username:values.username,current_password:values.current_password,new_password:values.new_password})}>
    <Form.Item name="username" label="Новый логин" rules={[{required:true,message:"Укажите логин"},{min:3,max:64,message:"Логин должен содержать от 3 до 64 символов"},{pattern:/^[A-Za-z0-9._-]+$/,message:"Допустимы латинские буквы, цифры, точка, дефис и подчёркивание"}]}>
     <Input autoComplete="username" placeholder="Логин администратора"/>
    </Form.Item>
    <Form.Item name="current_password" label="Текущий пароль" rules={[{required:true,message:"Введите текущий пароль"}]}>
     <Input.Password autoComplete="current-password" placeholder="Текущий пароль"/>
    </Form.Item>
    <Form.Item name="new_password" label="Новый пароль" rules={[{required:true,message:"Введите новый пароль"},{min:16,max:256,message:"Пароль должен содержать от 16 до 256 символов"}]}>
     <Input.Password autoComplete="new-password" placeholder="Новый пароль"/>
    </Form.Item>
    <Form.Item name="confirm_password" label="Повторите новый пароль" dependencies={["new_password"]} rules={[{required:true,message:"Повторите новый пароль"},{validator:(_,value)=>value&&value===form.getFieldValue("new_password")?Promise.resolve():Promise.reject(new Error("Пароли не совпадают"))}]}>
     <Input.Password autoComplete="new-password" placeholder="Повторите новый пароль"/>
    </Form.Item>
    <Button type="primary" htmlType="submit">Сохранить изменения</Button>
   </Form>
  </Card>
 </>;
}
