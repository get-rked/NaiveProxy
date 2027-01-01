import React,{useState} from "react";
import {Alert,Button,Form,Input,InputNumber,Modal,Select,Space,message} from "antd";
import {post} from "../shared/api";
const choices=[
 ["diagnose","Самодиагностика"],["check","Проверить обновления"],["install","Установить проверенную версию"],
 ["backup","Создать резервную копию"],["restart","Перезапустить службу"],["copy","Перенести запись в отключённом состоянии"],
 ["sync","Синхронизировать политику и статус"],["share","Разделить общую квоту пополам"],
].map(([value,label])=>({value,label}));
type Reply={OK:boolean;Message:string;Operation:string;Commit:string};
export default function FleetActions({peers,users,refresh}:{peers:string[];users:{value:string;label:string}[];refresh:()=>void}){
 const [form]=Form.useForm();
 const [versions,set]=useState<Record<string,string>>({});
 const [result,show]=useState(""),[busy,lock]=useState(false);
 const action=Form.useWatch("action",form);
 const peer=Form.useWatch("peer",form);
 const write=!!action&&!["check","diagnose"].includes(action);
 if(!peers.length)return <Alert type="info" message="Управление узлами выключено. Для записи настройте взаимное доверие сертификатов на обоих серверах."/>;
 async function submit(values:Record<string,string>){
  const payload={...values,commit:action==="install"?versions[peer]:""};
  async function send(){
   lock(true);show("");
   try{
    const response=await post<Reply>("api/fleet/action",payload);
    if(action==="check"||action==="install")set(prev=>({...prev,[peer]:response.Commit||""}));
    show(peer+" · "+response.Message+(response.Operation?" Номер операции · "+response.Operation:""));
    refresh();
   }catch(e){message.error(e instanceof Error?e.message:"Не удалось связаться с узлом")}
   finally{lock(false);form.resetFields(["password","code"])}
  }
  if(!write)return send();
  Modal.confirm({title:choices.find(item=>item.value===action)?.label+" · "+peer+"?",content:"Проверьте выбранный сервер. Применённые изменения могут прервать подключения.",okText:"Подтвердить",cancelText:"Отмена",onOk:send})
 }
 return <Form form={form} disabled={busy} layout="vertical" preserve={false} onFinish={submit}>
  <Space wrap>
   <Form.Item name="peer" label="Удалённый сервер" rules={[{required:true}]}><Select style={{width:210}} options={peers.map(value=>({value,label:value}))}/></Form.Item>
   <Form.Item name="action" label="Действие" rules={[{required:true}]}><Select style={{width:340,maxWidth:"85vw"}} options={choices}/></Form.Item>
   {["copy","share","sync"].includes(action)&&<Form.Item name="username" label="Пользователь" rules={[{required:true}]}><Select showSearch style={{width:210}} options={users}/></Form.Item>}
   {action==="restart"&&<Form.Item name="unit" label="Служба" rules={[{required:true}]}><Select style={{width:150}} options={["caddy","fail2ban"].map(value=>({value,label:value}))}/></Form.Item>}
   {action==="share"&&<Form.Item name="gib" label="Общий лимит, ГиБ" rules={[{required:true}]}><InputNumber min={1} max={100000} precision={0}/></Form.Item>}
  </Space>
  {action==="share"&&<p>Статическое распределение 50/50 между этим сервером и выбранным узлом. Локальная доля применяется первой. При сбое проверьте обе записи. Счётчики остаются раздельными.</p>}
  {action==="copy"&&<p>Пароль прокси передаётся по защищённому соединению. Исходная запись сохраняется. На узле будет создана отключённая запись с тем же паролем, сроком и лимитом.</p>}
  {action==="sync"&&<p>Перезапишет лимит, срок, группу, ограничения и статус записи с тем же паролем на удалённом сервере. Индивидуальный маршрут и счётчики останутся прежними.</p>}
  {action==="install"&&<p>{versions[peer]||"Сначала проверьте обновления этого сервера."}</p>}
  {write&&<Space wrap>
   <Form.Item name="password" label="Пароль владельца этой панели" rules={[{required:true}]}><Input.Password autoComplete="current-password"/></Form.Item>
   <Form.Item name="code" label="Новый код TOTP, если включён"><Input autoComplete="one-time-code" maxLength={6}/></Form.Item>
  </Space>}
  <div><Button loading={busy} disabled={action==="install"&&!versions[peer]} htmlType="submit" type="primary">Выполнить</Button></div>
  {result&&<Alert style={{marginTop:12}} type="info" message={result}/>}
 </Form>
}
