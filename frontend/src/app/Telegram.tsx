import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,Input,Select,Space,Switch,Typography,message} from "antd";
import {$,post} from "../shared/api";
import type {Config} from "./Control";

type Response={settings:Config};

export default function Telegram(){
 const [settings,set]=useState<Config>();
 const [busy,lock]=useState(false);
 const [failed,fail]=useState(false);
 const [form]=Form.useForm<Config>();
 const control=Form.useWatch("Control",form);
 useEffect(()=>{
  void $<Response>("api/automation").then(data=>set(data.settings)).catch(()=>fail(true));
 },[]);
 async function save(values:Config){
  if(!settings||busy)return;
  lock(true);
  try{
   const data=await post<Response>("api/automation",{
    ...settings,...values,Token:values.Token?.trim()||"",Chat:values.Chat?.trim()||"",Owner:values.Owner?.trim()||""
   });
   set(data.settings);
   form.setFieldsValue({...data.settings,Token:"",AdminPassword:"",AdminCode:""});
   message.success("Настройки Telegram сохранены");
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось сохранить настройки Telegram")}
  finally{lock(false)}
 }
 if(failed)return <Alert type="error" message="Не удалось загрузить настройки Telegram. Обновите страницу."/>;
 return <>
  <Typography.Title level={3}>Telegram</Typography.Title>
  <Card loading={!settings}>
  {settings&&<Form form={form} layout="vertical" disabled={busy} initialValues={settings} onFinish={save}>
  <Typography.Title level={5}>Уведомления</Typography.Title>
  <Form.Item label="Отправлять в Telegram заголовки активных уведомлений за последние сутки" name="Telegram" valuePropName="checked"><Switch/></Form.Item>
  <Space wrap>
   <Form.Item name="Chat" label="ID чата для уведомлений" extra="Для личных уведомлений укажите свой Telegram ID."><Input/></Form.Item>
   <Form.Item name="Token" label="Токен бота" extra="Пустое поле сохраняет токен. Отключение удаляет его."><Input.Password autoComplete="new-password"/></Form.Item>
  </Space>
  <Form.Item name="Categories" label="Темы Telegram" extra="Пустой список включает все темы."><Select mode="multiple" allowClear options={[
   {value:"accounts",label:"Лимиты и сроки"},{value:"network",label:"Сеть и TLS"},{value:"security",label:"Вход и блокировки"},
   {value:"updates",label:"Обновления"},{value:"tasks",label:"Операции"},{value:"system",label:"Система"}
  ]}/></Form.Item>
  <Typography.Title level={5}>Управление сервером</Typography.Title>
  <Form.Item name="Control" label="Управление сервером через Telegram" valuePropName="checked" extra="Требуется включить Telegram выше. Один бот на сервер. Укажите свой числовой ID, даже если уведомления идут в группу."><Switch/></Form.Item>
  {control&&<>
   <Form.Item name="Owner" label="Telegram ID владельца" rules={[{required:true,pattern:/^[1-9][0-9]{0,15}$/}]}><Input/></Form.Item>
   <p>Подтвердите пароль и TOTP при включении управления, смене владельца или токена. Бот принимает команды только в личном чате.</p>
   <Space wrap>
    <Form.Item name="AdminPassword" label="Пароль администратора"><Input.Password autoComplete="current-password"/></Form.Item>
    <Form.Item name="AdminCode" label="Новый TOTP, если включён"><Input autoComplete="one-time-code" maxLength={6}/></Form.Item>
   </Space>
   <p>Отправьте боту /start в личном чате. Изменения подтверждаются в течение 60 секунд.</p>
   <p>Команды · /help · /status · /selftest · /create alice 30 10 · /disable alice · /enable alice · /backup · /restart caddy · /restart panel · /restart bridge · /restart fail2ban</p>
  </>}
  <Button type="primary" loading={busy} htmlType="submit">Сохранить</Button>
  </Form>}
  </Card>
 </>;
}
