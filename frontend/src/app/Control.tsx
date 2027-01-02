import {AutomationSection,useAutomation} from "./AutomationSettings";
import Telegram from "./Telegram";
import FleetActions from "./FleetActions";
import Series from "./Series";
import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,Input,Select,Space,Table,Tabs,Typography,message} from "antd";
import { $, post } from "../shared/api";
import type {PanelUser} from "../shared/models";

type Sample=[number,number,number,number,number];

type NodeInfo={Managed:boolean;Name:string;Version:string;Latency:number;Reachable:boolean;Users:number;Online:number};
const options=(names:string[])=>names.map(value=>({value,label:value}));
const failure=(err:unknown)=>message.error(err instanceof Error?err.message:"Операция не выполнена");
const fmt=(n:number)=>(n/1024**3).toFixed(2)+" ГиБ";

export default function Control({users,refresh}:{users:PanelUser[];refresh:()=>void}){
 const {settings,busy,error,save}=useAutomation();
 const [tab,selectTab]=useState("telegram");
 useEffect(()=>{
  const sync=()=>{if(location.hash==="#telegram")selectTab("telegram")};
  window.addEventListener("hashchange",sync);
  return ()=>window.removeEventListener("hashchange",sync);
 },[]);
 function changeTab(key:string){
  if(key==="usage"&&tab!=="usage"&&!loading)void samples(span);
  selectTab(key);
  if(key==="telegram"||location.hash==="#telegram"){
   history.replaceState(history.state,"",key==="telegram"?"#telegram":"#control");
  }
 }

 const [fleet,nodes]=useState<NodeInfo[]>([]),[exits,targets]=useState<string[]>([]);
 const [result,show]=useState("");
 const [rows,setRows]=useState<Sample[]>([]),[loading,lock]=useState(false);
 const [span,period]=useState("minute");
 async function samples(next:string){
  lock(true);
  try{
   const data=await $<{samples:Sample[]}>("api/automation?span="+next);
   setRows(data.samples);
   period(next);
  }catch(e){failure(e)}finally{lock(false)}
 }
 async function fleetLoad(){nodes(await $<NodeInfo[]>("api/fleet"))}
 useEffect(()=>{
  void fleetLoad().catch(failure);
  void $<{names:string[]}>("api/users/targets").then(d=>targets(d.names||[])).catch(failure);
 },[]);
 if(error)return <Alert type="error" message="База автоматизации недоступна. Проверьте журнал панели."/>;
 if(!settings)return <Card loading/>;
 const names=options(users.map(u=>u.username));
 const route=<Form layout="vertical" onFinish={async v=>{
  show("");
  try{const x=await post<{Target:string;Rule:number;Personal:boolean}>("api/outbounds/explain",v);
  show(x.Target+" · "+(x.Rule<0?"Нет данных GeoIP":x.Rule?"Правило №"+x.Rule:x.Personal?"Персональный маршрут":"По умолчанию"))}
  catch(e){failure(e)}
 }}>
  <p>Проверка действующих правил без сетевого запроса. Для CIDR и GeoIP укажите конечный IP.</p>
  <Form.Item name="User" label="Пользователь"><Select allowClear options={names}/></Form.Item>
  <Form.Item name="Host" label="Домен"><Input maxLength={253}/></Form.Item>
  <Form.Item name="IP" label="IP назначения" rules={[{required:true}]}><Input/></Form.Item>
  <Button htmlType="submit">Проверить маршрут</Button> {result}
 </Form>;
 return <>
  <Typography.Title level={3}>Автоматизация</Typography.Title>
  <Card className="automation-panel"><Tabs activeKey={tab} onChange={changeTab} items={[
   {key:"telegram",label:"Telegram",children:<Telegram settings={settings} busy={busy} onSave={save}/>},
   {key:"route",label:"Проверка маршрута",children:route},
   {key:"fleet",label:"Серверы",children:<div className="automation-stack"><section className="atlas-form-section"><h3>Состояние серверов</h3><Button style={{marginBottom:16}} onClick={()=>void fleetLoad().catch(failure)}>Обновить</Button><Table rowKey="Name" scroll={{x:640}} dataSource={fleet} columns={[
    {title:"Сервер",dataIndex:"Name"},{title:"Состояние",render:(_,n)=>n.Reachable?"В сети":"Недоступен"},
    {title:"Версия",render:(_,n)=>n.Version?.slice(0,8)||"—"},
    {title:"Онлайн / всего",render:(_,n)=>n.Reachable?n.Online+" / "+n.Users:"—"},
    {title:"Отклик",render:(_,n)=>n.Latency?n.Latency+" мс":"—"}]}/></section><section className="atlas-form-section"><h3>Управление сервером</h3><FleetActions peers={fleet.filter(n=>n.Managed&&n.Reachable).map(n=>n.Name)} users={names} refresh={()=>{refresh();void fleetLoad().catch(failure)}}/></section></div>},
   {key:"graphs",label:"Трафик",children:<><AutomationSection kind="traffic" settings={settings} busy={busy} onSave={save}/><Series exits={exits} users={users.map(u=>u.username)}/></>},
   {key:"usage",label:"Статистика",children:<><AutomationSection kind="statistics" settings={settings} busy={busy} onSave={save}/><Space wrap><Select value={span} disabled={loading} onChange={samples} style={{width:240}} options={[{value:"minute",label:"По минутам за сутки"},{value:"hour",label:"По часам за неделю"},{value:"day",label:"По дням за 90 дней"}]}/><Button loading={loading} onClick={()=>void samples(span)}>Обновить</Button></Space>
    <p>Время начала интервала. Счётчики на конец интервала с учётом сбросов. Онлайн за час и день показывает пик.</p>
    <Table<Sample> rowKey={v=>String(v[0])} loading={loading} dataSource={rows} scroll={{x:620}} columns={[
     {title:"Время",render:(_,v)=>new Date(v[0]*1000).toLocaleString()},
     {title:"В сети",render:(_,v)=>v[2]+" / "+v[1]},
     {title:"Отправлено",render:(_,v)=>fmt(v[3])},{title:"Получено",render:(_,v)=>fmt(v[4])}]}/></>},
  ]}/></Card>
 </>;
}
