import React,{useEffect,useState} from "react";
import {Button,Form,Input,Space,Typography,message,Modal} from "antd";
import {$,post} from "../shared/api";
import {useKey} from "../shared/passkey";

export default function Devices(){
 const [count,set]=useState(0),[busy,lock]=useState(false);
 const [form]=Form.useForm();
 const load=()=>void $<{passkeys:number}>("api/security").then(data=>set(data.passkeys||0)).catch(()=>message.error("Не удалось проверить ключи"));
 useEffect(load,[]);
 async function perform(task:()=>Promise<unknown>){
  lock(true);
  try{await task();message.success("Изменения сохранены");load()}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось применить действие")}
  finally{lock(false);form.resetFields()}
 }
 async function push(remove:boolean){
  if(!("serviceWorker" in navigator)||!("PushManager" in window)||!("Notification" in window))throw Error("Откройте установленную панель с домашнего экрана в поддерживаемом браузере");
  if(!remove&&await Notification.requestPermission()!=="granted")throw Error("Уведомления не разрешены");
  await navigator.serviceWorker.register("./push.js",{scope:"./"});
  const worker=await navigator.serviceWorker.ready;
  const previous=await worker.pushManager.getSubscription();
  if(remove){
   if(previous){await post("api/push",{remove:true,subscription:{endpoint:previous.endpoint}});await previous.unsubscribe()}
   return;
  }
  const {key}=await $<{key:string}>("api/push");
  const sub=previous||await worker.pushManager.subscribe({userVisibleOnly:true,applicationServerKey:key});
  const data=sub.toJSON();
  try{await post("api/push",{subscription:{endpoint:data.endpoint,keys:data.keys}})}
  catch(e){if(!previous)await sub.unsubscribe();throw e}
 }
 return <div className="automation-stack">
  <section className="atlas-form-section"><Typography.Title level={5}>Ключи доступа владельца · {count} из 8</Typography.Title>
  <p>Подтверждение на устройстве через Face ID, отпечаток пальца или PIN. Ключ заменяет пароль и TOTP при входе. Для важных действий пароль и TOTP по-прежнему нужны. Смена пароля удаляет ключи.</p>
  <Form form={form} disabled={busy} layout="vertical" onFinish={values=>perform(()=>useKey(true,values))}>
   <Space wrap>
    <Form.Item name="password" label="Пароль владельца" rules={[{required:true}]}><Input.Password autoComplete="current-password"/></Form.Item>
    <Form.Item name="code" label="Новый код TOTP, если включён"><Input autoComplete="one-time-code" maxLength={6}/></Form.Item>
   </Space>
   <div><Space wrap>
    <Button type="primary" htmlType="submit" loading={busy}>Добавить ключ</Button>
    <Button danger disabled={busy||!count} onClick={()=>Modal.confirm({title:"Отозвать все ключи доступа и завершить остальные сеансы?",onOk:()=>perform(()=>post("api/key/remove",form.getFieldsValue()))})}>Отозвать все ключи</Button>
   </Space></div>
  </Form>
  </section>
  <section className="atlas-form-section"><Typography.Title level={5}>Push-уведомления</Typography.Title>
  <p>На iPhone сначала добавьте панель на экран «Домой». В уведомлениях нет имён, адресов и содержимого журнала. Подписка сохраняется после выхода.</p>
  <Space wrap>
   <Button loading={busy} onClick={()=>void perform(()=>push(false))}>Разрешить на устройстве</Button>
   <Button disabled={busy} onClick={()=>void perform(()=>push(true))}>Отключить на устройстве</Button>
  </Space>
 </section></div>;
}
