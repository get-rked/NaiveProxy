import FleetActions from "./FleetActions";
import Devices from "./Devices";
import TeamAdmin from "./Team";
import Series from "./Series";
import Constraints from "./Constraints";
import Transfer from "./Transfer";
import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,Input,InputNumber,Modal,Select,Space,Switch,Table,Tabs,Typography,message} from "antd";
import { $, post } from "../shared/api";
import {waitForOperation} from "../shared/operations";
import type {PanelUser} from "../shared/models";
import {generatePassword} from "../shared/password";

type Preset={Name:string;Days:number;GiB:number;Exit:string};
type Config={Control:boolean;Owner:string;Categories?:string[];AdminPassword?:string;AdminCode?:string;Revision:number;Hours:number;Keep:number;Backup:boolean;Metrics:boolean;Cycle:string;Chat:string;Token:string;Telegram:boolean;Templates:Preset[]};
type Sample=[number,number,number,number,number];
type State={settings:Config;samples:Sample[]};
type NodeInfo={Managed:boolean;Name:string;Version:string;Latency:number;Reachable:boolean;Users:number;Online:number};
const options=(names:string[])=>names.map(value=>({value,label:value}));
const failure=(err:unknown)=>message.error(err instanceof Error?err.message:"Операция не выполнена");
const fmt=(n:number)=>(n/1024**3).toFixed(2)+" ГиБ";

export default function Control({users,refresh}:{users:PanelUser[];refresh:()=>void}){
 const [state,set]=useState<State>(),[error,fail]=useState(false),[busy,lock]=useState(false);
 const [form]=Form.useForm<Config>();
 const control=Form.useWatch("Control",form);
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
  set(data);form.setFieldsValue(data.settings);
 }
 async function fleetLoad(){nodes(await $<NodeInfo[]>("api/fleet"))}
 useEffect(()=>{
  void load().catch(()=>fail(true));
  void fleetLoad().catch(failure);
  void $<{names:string[]}>("api/users/targets").then(d=>targets(d.names||[])).catch(failure);
 },[]);
 if(error)return <Alert type="error" message="База автоматизации недоступна. Проверьте журнал панели."/>;
 if(!state)return <Card loading/>;
 const current=state.settings;
 const names=options(users.map(u=>u.username));
 async function save(values:Config){
  lock(true);
  try{
   const data=await post<State>("api/automation",{...current,...values,Templates:values.Templates||[],Token:values.Token?.trim()||"",Chat:values.Chat?.trim()||"",Owner:values.Owner?.trim()||""});
   form.setFieldsValue({AdminPassword:"",AdminCode:""});period("minute");set(data);form.setFieldsValue(data.settings);message.success("Настройки сохранены");
  }catch(e){failure(e)}finally{lock(false)}
 }
 async function run(v:{selected?:string[];names?:string;preset?:string;days?:number}){
  const cloning=action==="clone";
  const creating=action==="create"||cloning;
  const list=creating?(v.names||"").trim().split(/[\s,]+/).filter(Boolean):v.selected||[];
  const original=cloning?users.find(u=>u.username===v.preset):undefined;
  const p=cloning?(original?{Name:original.username,GiB:0,Days:0,Exit:""}:undefined):current.Templates.find(x=>x.Name===v.preset);
  if(!list.length||list.length>50||new Set(list).size!==list.length||creating&&(!p||users.length+list.length>500||list.some(n=>users.some(u=>u.username===n)||!/^[a-zA-Z0-9._-]{1,64}$/.test(n)))){
   message.error("Проверьте шаблон и имена. Допускается от 1 до 50 разных учётных записей.");return;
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
    batch.resetFields();report("Выполнено · "+count);
   }catch(e){failure(e);report("Завершено "+count+" из "+list.length+". Проверьте "+list[count]);}
   finally{lock(false);refresh()}
  }});
 }
 const settings=<Form form={form} layout="vertical" disabled={busy} onFinish={save}>
  <Button onClick={()=>{
   const layout=localStorage.getItem("np-layout")==="mobile"?"desktop":"mobile";
   localStorage.setItem("np-layout",layout);location.reload();
  }}>{localStorage.getItem("np-layout")==="mobile"?"Полная версия":"Адаптивная версия"}</Button>
  <Typography.Title level={5}>Шаблоны пользователей</Typography.Title>
  <Form.List name="Templates">{(fields,{add,remove})=><>
   {fields.map(f=><Space key={f.key} wrap align="start">
    <Form.Item name={[f.name,"Name"]} label="Название" rules={[{required:true}]}><Input maxLength={50}/></Form.Item>
    <Form.Item name={[f.name,"Days"]} label="Дней"><InputNumber min={0} max={3650} precision={0}/></Form.Item>
    <Form.Item name={[f.name,"GiB"]} label="ГиБ"><InputNumber min={0} max={100000} precision={0}/></Form.Item>
    <Form.Item name={[f.name,"Exit"]} label="Маршрут"><Select style={{minWidth:180}} options={[{value:"",label:"По правилам"},...options(exits)]}/></Form.Item>
    <Button danger onClick={()=>remove(f.name)}>Убрать</Button>
   </Space>)}
   <div><Button onClick={()=>add({Name:"",GiB:0,Days:0,Exit:""})} disabled={busy||fields.length>=30}>Добавить шаблон</Button> · 0 означает отсутствие ограничения</div>
  </>}</Form.List>
  <Typography.Title level={5}>Расписание и безопасность</Typography.Title>
  <Form.Item label="Сброс трафика всех пользователей с лимитом по UTC, начиная со следующего периода" name="Cycle"><Select options={[{value:"",label:"Выключен"},{value:"daily",label:"Каждый день"},{value:"weekly",label:"Каждый понедельник"},{value:"monthly",label:"Первого числа месяца"}]}/></Form.Item>
  <Space wrap>
   <Form.Item label="Ежедневная копия, первая в течение минуты" name="Backup" valuePropName="checked"><Switch/></Form.Item>
   <Form.Item label="Хранить автоматических копий" name="Keep" rules={[{required:true}]}><InputNumber min={1} max={30} precision={0}/></Form.Item>
   <Form.Item label="Новые сессии, часов" name="Hours" rules={[{required:true}]}><InputNumber min={1} max={24} precision={0}/></Form.Item>
   <Form.Item label="Собирать статистику" name="Metrics" valuePropName="checked"><Switch/></Form.Item>
  </Space>
  <Form.Item label="Отправлять в Telegram заголовки активных уведомлений за последние сутки" name="Telegram" valuePropName="checked"><Switch/></Form.Item>
  <Space wrap>
   <Form.Item name="Chat" label="ID чата для уведомлений" extra="Для личных уведомлений укажите свой Telegram ID."><Input/></Form.Item>
   <Form.Item name="Token" label="Токен бота" extra="Пустое поле сохраняет токен. Отключение удаляет его."><Input.Password autoComplete="new-password"/></Form.Item>
  </Space>
  <Form.Item name="Categories" label="Темы Telegram" extra="Пустой список включает все темы."><Select mode="multiple" allowClear options={[
   {value:"accounts",label:"Лимиты и сроки"},{value:"network",label:"Сеть и TLS"},{value:"security",label:"Вход и блокировки"},
   {value:"updates",label:"Обновления"},{value:"tasks",label:"Операции"},{value:"system",label:"Система"}
  ]}/></Form.Item>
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
  <div><Button type="primary" loading={busy} htmlType="submit">Сохранить</Button></div>
 </Form>;
 const bulk=<Form form={batch} disabled={busy} layout="vertical" onFinish={run}>
  <Form.Item label="Операция"><Select value={action} onChange={next=>{choose(next);batch.resetFields()}} options={[{value:"create",label:"Создать по шаблону"},{value:"clone",label:"Копировать лимит, срок и статус"},{value:"disable",label:"Отключить"},{value:"enable",label:"Включить"},{value:"extend",label:"Продлить"}]}/></Form.Item>
  {action==="create"||action==="clone"?<>
   <Form.Item name="preset" label={action==="clone"?"Исходная запись. Пароль, трафик и маршрут не копируются":"Сохранённый шаблон"} rules={[{required:true}]}><Select options={action==="clone"?names:options(current.Templates.map(p=>p.Name))}/></Form.Item>
   <Form.Item name="names" label="Имена через запятую или с новой строки" extra="Пароли генерируются отдельно. Данные доступны в разделе «Пользователи»."><Input.TextArea rows={4}/></Form.Item>
  </>:<Form.Item name="selected" label="Пользователи"><Select mode="multiple" options={names}/></Form.Item>}
  {action==="extend"&&<Form.Item name="days" label="Продлить на" initialValue={30}><Select options={[7,30,90].map(value=>({value,label:value+" дней"}))}/></Form.Item>}
  <Button type="primary" htmlType="submit">Продолжить</Button> {progress}
 </Form>;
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
  <Card><Tabs items={[
   {key:"settings",label:"Настройки",children:settings},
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
   {key:"fleet",label:"Серверы",children:<><Button onClick={()=>void fleetLoad().catch(failure)}>Обновить</Button><Table rowKey="Name" scroll={{x:640}} dataSource={fleet} columns={[
    {title:"Сервер",dataIndex:"Name"},{title:"Состояние",render:(_,n)=>n.Reachable?"В сети":"Недоступен"},
    {title:"Версия",render:(_,n)=>n.Version?.slice(0,8)||"—"},
    {title:"Онлайн / всего",render:(_,n)=>n.Reachable?n.Online+" / "+n.Users:"—"},
    {title:"Отклик",render:(_,n)=>n.Latency?n.Latency+" мс":"—"}]}/><FleetActions peers={fleet.filter(n=>n.Managed&&n.Reachable).map(n=>n.Name)} users={names} refresh={()=>{refresh();void fleetLoad().catch(failure)}}/></>},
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
