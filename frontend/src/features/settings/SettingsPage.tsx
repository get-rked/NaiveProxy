import {AutomationSettings} from "../../app/AutomationSettings";
import NetworkSettings from "./NetworkSettings";
import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,Input,Typography,Tabs} from "antd";
import {$} from "../../shared/api";
import {UserOutlined,LockOutlined} from "@ant-design/icons";
import type {AccountUpdate} from "../../shared/models";

type Props={onSave:(values:AccountUpdate)=>Promise<void>};
type UsernameForm={username:string;current_password:string};
type PasswordForm={current_password:string;new_password:string;confirm_password:string};

export default function SettingsPage({onSave}:Props){
 const [usernameForm]=Form.useForm<UsernameForm>();
 const [passwordForm]=Form.useForm<PasswordForm>();
 const [currentUsername,setCurrentUsername]=useState("");
 const [loadError,setLoadError]=useState("");
 const [saving,setSaving]=useState<"username"|"password">();
 useEffect(()=>{
  let alive=true;
  $<{username:string}>("api/account").then(v=>{if(alive)setCurrentUsername(v.username)}).catch(e=>{if(alive)setLoadError(e instanceof Error?e.message:"Не удалось загрузить логин")});
  return()=>{alive=false};
 },[]);
 const changeUsername=async(values:UsernameForm)=>{
  if(saving)return;
  setSaving("username");
  try{await onSave({kind:"username",username:values.username,current_password:values.current_password})}
  finally{setSaving(undefined)}
 };
 const changePassword=async(values:PasswordForm)=>{
  if(saving)return;
  setSaving("password");
  try{await onSave({kind:"password",current_password:values.current_password,new_password:values.new_password})}
  finally{setSaving(undefined)}
 };
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>Настройки</Typography.Title></div></div>
  <Tabs items={[
   {key:"account",label:"Учётная запись",children:<>
  <div className="atlas-settings-grid"><Card className="atlas-settings-card" title={<div className="atlas-dialog-title"><span className="atlas-tile-icon"><UserOutlined/></span><div>Изменение логина<small>Учётная запись администратора</small></div></div>}>
   {loadError&&<Alert type="warning" showIcon message={loadError} style={{marginBottom:16}}/>}
   <Typography.Paragraph>Текущий логин: <Typography.Text strong>{currentUsername||"—"}</Typography.Text></Typography.Paragraph>
   <Typography.Paragraph type="secondary">Пароль и настройки двухфакторной авторизации останутся прежними.</Typography.Paragraph>
   <Form form={usernameForm} layout="vertical" onFinish={changeUsername} disabled={!!saving} style={{maxWidth:480}}>
    <Form.Item name="username" label="Новый логин" rules={[{required:true,message:"Введите новый логин"},{min:3,max:64,message:"От 3 до 64 символов"},{validator:(_,value:string)=>!value||value===value.trim()?Promise.resolve():Promise.reject(new Error("Уберите пробелы в начале и конце"))}]}>
     <Input autoComplete="username"/>
    </Form.Item>
    <Form.Item name="current_password" label="Текущий пароль" rules={[{required:true,message:"Введите текущий пароль"}]}><Input.Password autoComplete="current-password"/></Form.Item>
    <Button type="primary" htmlType="submit" loading={saving==="username"}>Изменить логин</Button>
   </Form>
  </Card>
  <Card className="atlas-settings-card" title={<div className="atlas-dialog-title"><span className="atlas-tile-icon"><LockOutlined/></span><div>Изменение пароля<small>Защита учётной записи</small></div></div>}>
   <Typography.Paragraph type="secondary">Логин и настройки двухфакторной авторизации останутся прежними.</Typography.Paragraph>
   <Form form={passwordForm} layout="vertical" onFinish={changePassword} disabled={!!saving} style={{maxWidth:480}}>
    <Form.Item name="current_password" label="Текущий пароль" rules={[{required:true,message:"Введите текущий пароль"}]}><Input.Password autoComplete="current-password"/></Form.Item>
    <Form.Item name="new_password" label="Новый пароль" rules={[{required:true,message:"Введите новый пароль"},{min:16,max:256,message:"От 16 до 256 символов"}]}><Input.Password autoComplete="new-password"/></Form.Item>
    <Form.Item name="confirm_password" label="Повторите новый пароль" dependencies={["new_password"]} rules={[{required:true,message:"Подтвердите новый пароль"},({getFieldValue})=>({validator:(_,value)=>!value||getFieldValue("new_password")===value?Promise.resolve():Promise.reject(new Error("Пароли не совпадают"))})]}>
     <Input.Password autoComplete="new-password"/>
    </Form.Item>
    <Button type="primary" htmlType="submit" loading={saving==="password"}>Изменить пароль</Button>
   </Form>
  </Card></div>
  <Alert type="info" showIcon message="После изменения логина или пароля потребуется войти в панель заново." style={{marginTop:16}}/>
   <AutomationSettings kind="sessions"/>
   </>},
   {key:"network",label:"Сеть",children:<NetworkSettings/>}
  ]}/>
 </>;
}
