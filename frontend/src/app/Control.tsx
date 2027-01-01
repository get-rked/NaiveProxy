import AutomationSettings from "./AutomationSettings";
import Telegram from "./Telegram";
import FleetActions from "./FleetActions";
import Devices from "./Devices";
import TeamAdmin from "./Team";
import Series from "./Series";
import Constraints from "./Constraints";
import Transfer from "./Transfer";
import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,Input,Modal,Select,Space,Table,Tabs,Typography,message} from "antd";
import { $, post } from "../shared/api";
import {waitForOperation} from "../shared/operations";
import type {PanelUser} from "../shared/models";
import {generatePassword} from "../shared/password";

export type Preset={Name:string;Days:number;GiB:number;Exit:string};
export type Config={Control:boolean;Owner:string;AdminPassword?:string;AdminCode?:string;Revision:number;Hours:number;Keep:number;Backup:boolean;Metrics:boolean;Cycle:string;Token:string;Templates:Preset[]};
export type SaveSettings=(patch:Partial<Config>,success?:string)=>Promise<Config|undefined>;
type Sample=[number,number,number,number,number];
type State={settings:Config;samples:Sample[]};
type NodeInfo={Managed:boolean;Name:string;Version:string;Latency:number;Reachable:boolean;Users:number;Online:number};
const options=(names:string[])=>names.map(value=>({value,label:value}));
const failure=(err:unknown)=>message.error(err instanceof Error?err.message:"Операция не выполнена");
const fmt=(n:number)=>(n/1024**3).toFixed(2)+" ГиБ";

export default function Control({users,refresh}:{users:PanelUser[];refresh:()=>void}){
 const [state,set]=useState<State>(),[error,fail]=useState(false),[busy,lock]=useState(false);
 const [batchOpen,openBatch]=useState(false);
 const [tab,selectTab]=useState(location.hash==="#telegram"?"telegram":"settings");
 useEffect(()=>{
  const sync=()=>selectTab(location.hash==="#telegram"?"telegram":"settings");
  window.addEventListener("hashchange",sync);
  return ()=>window.removeEventListener("hashchange",sync);
 },[]);
 function changeTab(key:string){
  selectTab(key);
  if(key==="telegram"||location.hash==="#telegram"){
   history.replaceState(history.state,"",key==="telegram"?"#telegram":"#control");
  }
 }

 const [fleet,nodes]=useState<NodeInfo[]>([]),[exits,targets]=useState<string[]>([]);
 const [result,show]=useState(""),[progress,report]=useState("");
 const [action,choose]=useState("create");
 const [span,period]=useState("minute");
 async function samples(next:string){
  lock(true);
  try{
   const data=await $<State>("api/automation?span="+next);
   set(prev=>prev?{...prev,samples:data.samples}:prev);
   period(next);
  }catch(e){failure(e)}finally{lock(false)}
 }
 const [batch]=Form.useForm();
 const [codesForm]=Form.useForm();
 async function load(){
  const data=await $<State>("api/automation");
  set(data);
 }
 async function fleetLoad(){nodes(await $<NodeInfo[]>("api/fleet"))}
 useEffect(()=>{
  void load().catch(()=>fail(true));
  void fleetLoad().catch(failure);
  void $<{names:string[]}>("api/users/targets").then(d=>targets(d.names||[])).catch(failure);
 },[]);
 if(error)return <Alert type="error" message="База автоматизации недоступна. Проверьте журнал панели."/>;
 if(!state)return <Card loading/>;
 const current={...state.settings,Templates:state.settings.Templates||[]};
 const names=options(users.map(u=>u.username));
 async function save(values:Partial<Config>,success="Настройки сохранены"){
  if(busy)return;
  lock(true);
  try{
   const data=await post<State>("api/automation",{...current,...values});
   period("minute");set(data);
   message.success(success);
   return data.settings;
  }catch(e){failure(e)}finally{lock(false)}
 }
 async function run(v:{selected?:string[];names?:string;preset?:string;days?:number}){
  const cloning=action==="clone";
  const creating=action==="create"||cloning;
  const list=creating?(v.names||"").trim().split(/[\s,]+/).filter(Boolean):v.selected||[];
  const original=cloning?users.find(u=>u.username===v.preset):undefined;
  const p=cloning?(original?{Name:original.username,GiB:0,Days:0,Exit:""}:undefined):current.Templates.find(x=>x.Name===v.preset);
  if(!list.length||list.length>50||new Set(list).size!==list.length||creating&&(!p||users.length+list.length>500||list.some(n=>users.some(u=>u.username===n)||!/^[a-zA-Z0-9._-]{1,64}$/.test(n)))){
   message.error("Проверьте профиль и имена. Допускается от 1 до 50 разных учётных записей.");return;
  }
  const task=action;
  Modal.confirm({title:"Применить изменения для "+list.length+" пользователей?",content:"Операции выполняются по очереди. При ошибке уже сохранённые изменения останутся в силе.",okText:"Применить",cancelText:"Отмена",async onOk(){
   lock(true);let count=0;
   try{
    for(const username of list){
     report(username+" · "+count+" / "+list.length);
     if(creating&&p){
      const op=await post<{operation_id:string}>("api/users/create",{username,password:generatePassword(),disabled:original?.disabled??false,traffic_limit_bytes:original?.traffic_limit_bytes??p.GiB*1024**3,expires_at:original?.expires_at||(p.Days?new Date(Date.now()+p.Days*86400000).toISOString():""),outbound:p.Exit||""});
      await waitForOperation(op.operation_id);
     }else{
      const u=users.find(x=>x.username===username);
      if(!u)throw Error("Пользователь не найден");
      if(task==="extend"&&!u.expires_at)throw Error("Бессрочная учётная запись");
      const patch=task==="extend"?{expires_at:new Date(Math.max(Date.now(),Date.parse(u.expires_at!))+(v.days||30)*86400000).toISOString()}:{disabled:task==="disable"};
      await post("api/users/update",{username,policy_revision:u.policy_revision,...patch});
     }
     count++;
    }
    batch.resetFields();openBatch(false);report("Выполнено · "+count);
   }catch(e){failure(e);report("Завершено "+count+" из "+list.length+". Проверьте "+list[count]);}
   finally{lock(false);refresh()}
  }});
 }
 const settings=<AutomationSettings settings={current} busy={busy} exits={exits} onSave={save}/>;
 const creating=action==="create"||action==="clone";
 const bulk=<>
  <section className="atlas-form-section">
  <h3>Массовые операции</h3>
  <p>За один раз можно обработать до 50 учётных записей.</p>
  <Form layout="vertical" disabled={busy}>
  <Form.Item label="Операция"><Select value={action} onChange={next=>{choose(next);report("");if(!creating)batch.resetFields()}} options={[{value:"create",label:"Создать по профилю"},{value:"clone",label:"Копировать лимит, срок и статус"},{value:"disable",label:"Отключить"},{value:"enable",label:"Включить"},{value:"extend",label:"Продлить"}]}/></Form.Item>
  </Form>
  {creating?<><Button type="primary" disabled={busy||action==="create"&&!current.Templates.length} onClick={()=>{report("");openBatch(true)}}>Создать пользователей</Button>
   {action==="create"&&!current.Templates.length&&<p>Сначала создайте профиль на вкладке «Настройки».</p>}
   <Modal centered title={action==="clone"?"Копировать параметры пользователя":"Создать пользователей по профилю"}
    open={batchOpen} onCancel={()=>{openBatch(false);batch.resetFields()}} okText="Продолжить" cancelText="Отмена"
    onOk={()=>batch.submit()} maskClosable={false} keyboard={!busy} closable={!busy} cancelButtonProps={{disabled:busy}} confirmLoading={busy}>
   <Form form={batch} layout="vertical" disabled={busy} onFinish={run}>
   <Form.Item name="preset" label={action==="clone"?"Исходная запись. Пароль, трафик и маршрут не копируются":"Профиль"} rules={[{required:true}]}><Select options={action==="clone"?names:options(current.Templates.map(p=>p.Name))}/></Form.Item>
   <Form.Item name="names" label="Имена через запятую или с новой строки" extra="Пароли генерируются отдельно. Данные доступны в разделе «Пользователи»."><Input.TextArea rows={4}/></Form.Item>
   </Form>
   {progress&&<p role="status">{progress}</p>}
   </Modal>
  </>:<Form form={batch} layout="vertical" disabled={busy} onFinish={run}>
  <Form.Item name="selected" label="Пользователи"><Select mode="multiple" options={names}/></Form.Item>
  {action==="extend"&&<Form.Item name="days" label="Продлить на" initialValue={30}><Select options={[7,30,90].map(value=>({value,label:value+" дней"}))}/></Form.Item>}
  <Button type="primary" htmlType="submit">Продолжить</Button>
  </Form>}
  {!batchOpen&&progress&&<p role="status">{progress}</p>}
  </section>
 </>;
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
   {key:"settings",label:"Настройки",children:settings},
   {key:"telegram",label:"Telegram",children:<Telegram settings={current} busy={busy} onSave={save}/>},
   {key:"recovery",label:"Восстановление входа",children:<Form form={codesForm} layout="vertical" disabled={busy} onFinish={async values=>{
    lock(true);
    try{
     const data=await post<{codes:string[]}>("api/security/recovery",values);
     Modal.info({title:"Сохраните одноразовые коды",width:550,content:<><p>Они отображаются один раз. Вводите вместо кода TOTP вместе с паролем. Для отключения TOTP потребуется ещё один код.</p><pre style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{data.codes.join("\n")}</pre></>});
    }catch{message.error("Не удалось выпустить коды. Проверьте пароль и введите новый код TOTP.")}finally{codesForm.resetFields();lock(false)}
   }}>
    <p>Сначала включите TOTP в разделе безопасности. Выпуск заменяет все старые коды и завершает остальные сеансы.</p>
    <Form.Item name="Password" label="Текущий пароль" rules={[{required:true}]}><Input.Password autoComplete="current-password"/></Form.Item>
    <Form.Item name="Code" label="Новый код из приложения TOTP" rules={[{pattern:/^[0-9]{6}$/,required:true}]}><Input maxLength={6}/></Form.Item>
    <Button htmlType="submit" loading={busy}>Выпустить 8 резервных кодов</Button>
   </Form>},
   {key:"batch",label:"Массовые операции",children:bulk},
   {key:"devices",label:"Ключи и Push",children:<Devices/>},
   {key:"staff",label:"Администраторы",children:<TeamAdmin/>},
   {key:"constraints",label:"Ограничения",children:<Constraints users={users} refresh={refresh}/>},
   {key:"transfer",label:"Перенос пользователей",children:<Transfer users={users} refresh={refresh} exits={exits}/>},
   {key:"route",label:"Проверка маршрута",children:route},
   {key:"fleet",label:"Серверы",children:<div className="automation-stack"><section className="atlas-form-section"><h3>Состояние серверов</h3><Button style={{marginBottom:16}} onClick={()=>void fleetLoad().catch(failure)}>Обновить</Button><Table rowKey="Name" scroll={{x:640}} dataSource={fleet} columns={[
    {title:"Сервер",dataIndex:"Name"},{title:"Состояние",render:(_,n)=>n.Reachable?"В сети":"Недоступен"},
    {title:"Версия",render:(_,n)=>n.Version?.slice(0,8)||"—"},
    {title:"Онлайн / всего",render:(_,n)=>n.Reachable?n.Online+" / "+n.Users:"—"},
    {title:"Отклик",render:(_,n)=>n.Latency?n.Latency+" мс":"—"}]}/></section><section className="atlas-form-section"><h3>Управление сервером</h3><FleetActions peers={fleet.filter(n=>n.Managed&&n.Reachable).map(n=>n.Name)} users={names} refresh={()=>{refresh();void fleetLoad().catch(failure)}}/></section></div>},
   {key:"graphs",label:"Трафик",children:<Series exits={exits} users={users.map(u=>u.username)}/>},
   {key:"usage",label:"Статистика",children:<><Space wrap><Select value={span} disabled={busy} onChange={samples} style={{width:240}} options={[{value:"minute",label:"По минутам за сутки"},{value:"hour",label:"По часам за неделю"},{value:"day",label:"По дням за 90 дней"}]}/><Button loading={busy} onClick={()=>void samples(span)}>Обновить</Button></Space>
    <p>Время начала интервала. Счётчики на конец интервала с учётом сбросов. Онлайн за час и день показывает пик.</p>
    <Table<Sample> rowKey={v=>String(v[0])} dataSource={state.samples} scroll={{x:620}} columns={[
     {title:"Время",render:(_,v)=>new Date(v[0]*1000).toLocaleString()},
     {title:"В сети",render:(_,v)=>v[2]+" / "+v[1]},
     {title:"Отправлено",render:(_,v)=>fmt(v[3])},{title:"Получено",render:(_,v)=>fmt(v[4])}]}/></>},
  ]}/></Card>
 </>;
}
