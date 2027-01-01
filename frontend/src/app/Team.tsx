import React,{useEffect,useState} from "react";
import {Button,Card,Form,Input,Modal,Select,Space,Table,Typography,message} from "antd";
import {$,post} from "../shared/api";

type Team={members:Record<string,string>;password?:string;secret?:string};
const label=(v:string)=>v==="operator"?"Оператор":"Наблюдатель";
const error=(e:unknown)=>message.error(e instanceof Error?e.message:"Не удалось выполнить действие");
export default function TeamAdmin(){
 const [team,set]=useState<Team>({members:{}}),[busy,lock]=useState(false);
 const [form]=Form.useForm();
 const [dialog,open]=useState<string|null>(null);
 function close(){form.resetFields();open(null)}
 useEffect(()=>{void $<Team>("api/team").then(set).catch(error)},[]);
 async function save(values:Record<string,string>){
  lock(true);
  try{
   const result=await post<Team>("api/team",dialog?{Action:"remove",Username:dialog,Password:values.Password,Code:values.Code}:{...values,Action:"add"});
   set({members:result.members});
   close();
   if(result.password)Modal.info({title:"Сохраните данные для "+values.Username,content:<>
    <p>Пароль</p><Typography.Text copyable>{result.password}</Typography.Text>
    <p>Ключ TOTP для приложения. Передайте его отдельно от пароля.</p><Typography.Text copyable>{result.secret}</Typography.Text>
    <p>Оба значения показываются только сейчас.</p></>});
   else message.success("Доступ отозван");
  }catch(e){error(e)}finally{lock(false)}
 }
 return <>
  <p>Наблюдатель видит список пользователей и счётчики. Оператор также может включать и отключать записи и запускать диагностику. Для обоих обязателен TOTP.</p>
  <Button type="primary" style={{marginBottom:16}} disabled={busy} onClick={()=>open("")}>Создать администратора</Button>
  <Table size="small" rowKey="name" scroll={{x:440}} dataSource={Object.entries(team.members).map(([name,role])=>({name,role}))} columns={[
   {title:"Логин",dataIndex:"name"},{title:"Роль",render:(_,r)=>label(r.role)},
   {title:"Доступ",render:(_,r)=><Button disabled={busy} danger onClick={()=>open(r.name)}>Удалить</Button>}]}/>
  <Modal centered open={dialog!==null} title={dialog?"Удалить администратора":"Создать администратора"}
    okText={dialog?"Удалить":"Создать"} cancelText="Отмена" okButtonProps={{danger:!!dialog}}
    confirmLoading={busy} cancelButtonProps={{disabled:busy}} closable={!busy} keyboard={!busy}
    maskClosable={false} onCancel={close} onOk={()=>form.submit()}>
   <Form form={form} layout="vertical" disabled={busy} initialValues={{Role:"viewer"}} onFinish={save}>
    {dialog?<p>Отозвать доступ у <strong>{dialog}</strong> и завершить все сеансы этой учётной записи?</p>:<>
     <Form.Item name="Username" label="Логин" rules={[{required:true,pattern:/^[a-zA-Z0-9._-]{3,64}$/,message:"Введите от 3 до 64 символов латиницей. Допустимы цифры, точка, дефис и подчёркивание."}]}><Input autoComplete="off" maxLength={64}/></Form.Item>
     <Form.Item name="Role" label="Роль" rules={[{required:true}]}><Select options={["viewer","operator"].map(value=>({value,label:label(value)}))}/></Form.Item>
    </>}
    <Form.Item name="Password" label="Пароль владельца" rules={[{required:true,message:"Введите пароль владельца"}]}><Input.Password autoComplete="current-password"/></Form.Item>
    <Form.Item name="Code" label="Код TOTP владельца, если включён"><Input autoComplete="one-time-code" maxLength={6}/></Form.Item>
   </Form>
  </Modal>
 </>;
}

type Summary={name:string;revision:string;used:number;disabled:boolean;online:boolean};
export function TeamHome({role}:{role:string}){
 const [rows,set]=useState<Summary[]>([]),[busy,lock]=useState(false);
 const operator=role==="operator";
 const load=()=>void $<Summary[]>("api/team/summary").then(set).catch(error);
 useEffect(load,[]);
 async function toggle(row:Summary){
  lock(true);
  try{await post("api/team/toggle",{username:row.name,revision:row.revision,disabled:!row.disabled});load()}
  catch(e){error(e)}finally{lock(false)}
 }
 async function check(){
  lock(true);
  try{
   const data=await $<{checks:{key:string;label:string;status:string}[]}>("api/diagnostics/selfcheck");
   Modal.info({title:"Самодиагностика",content:data.checks.map(v=><p key={v.key}>{v.label} · {v.status}</p>)});
  }catch(e){error(e)}finally{lock(false)}
 }
 return <main className="content"><Card title={"NaiveProxy · "+label(role)}>
  <Space wrap>
   <Button onClick={load}>Обновить</Button>
   {operator&&<Button loading={busy} onClick={check}>Самодиагностика</Button>}
   <Button onClick={()=>void post("api/logout",{}).then(()=>location.replace("login")).catch(error)}>Выйти</Button>
  </Space>
  <Table<Summary> rowKey="name" dataSource={rows} scroll={{x:530}} columns={[
   {title:"Имя",dataIndex:"name"},{title:"Состояние",render:(_,r)=>r.disabled?"Отключён":r.online?"В сети":"Не в сети"},
   {title:"Трафик",render:(_,r)=>(r.used/1024**3).toFixed(2)+" ГиБ"},
   {title:"",render:(_,r)=>operator&&<Button disabled={busy} onClick={()=>Modal.confirm({title:(r.disabled?"Включить ":"Отключить ")+r.name+"?",onOk:()=>toggle(r)})}>{r.disabled?"Включить":"Отключить"}</Button>}]}/>
 </Card></main>;
}
