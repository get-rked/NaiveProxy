import React,{useEffect,useRef,useState} from "react";
import {singBoxProfileLinks,subscriptionPayload,type SubscriptionFormat} from "./subscriptionLinks";
import QRCode from "qrcode";
import {Button,Card,Collapse,DatePicker,Divider,Form,Input,InputNumber,Modal,Popconfirm,Select,Space,Table,Tag,Typography,message,Tooltip,Popover,Progress,Switch} from "antd";
import {CopyOutlined,PlusOutlined,LinkOutlined,EditOutlined,DeleteOutlined,ReloadOutlined,InfoCircleOutlined} from "@ant-design/icons";
import dayjs,{Dayjs} from "dayjs";
import type {Bundle,PanelUser,UserMutation,UserPolicy} from "../../shared/models";

type Props={users:PanelUser[];loading:boolean;onMutate:(mutation:UserMutation)=>Promise<void>;onLoadLinks:(username:string)=>Promise<Bundle>;onLoadSubscription:(username:string)=>Promise<string>};
type UserFormValues={username:string;password:string;expires?:Dayjs|null;limit?:number};
const GIGABYTE=1024**3;
const generatePassword=()=>{
 const alphabet="ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!$%_-";
 const limit=256-(256%alphabet.length);
 let password="";
 while(password.length<24){
  const bytes=new Uint8Array(32);
  crypto.getRandomValues(bytes);
  for(const byte of bytes){
   if(byte<limit)password+=alphabet[byte%alphabet.length];
   if(password.length===24)break;
  }
 }
 return password;
};
const gigabytesToBytes=(value?:number)=>Number.isFinite(value)&&value&&value>0?Math.round(value*GIGABYTE):0;
const bytesToGigabytes=(value:number)=>value>0?Number((value/GIGABYTE).toFixed(2)):0;
const formatBytes=(value:number)=>{
 if(!Number.isFinite(value)||value<=0)return "0 B";
 const units=["B","KB","MB","GB","TB"];let amount=value,index=0;
 while(amount>=1024&&index<units.length-1){amount/=1024;index++;}
 return amount.toFixed(index===0?0:1)+" "+units[index];
};
const policyFor=(user:PanelUser,patch:Partial<UserPolicy>):UserPolicy=>({
 expires_at:patch.expires_at??user.expires_at??"",
 traffic_limit_bytes:patch.traffic_limit_bytes??user.traffic_limit_bytes??0,
 disabled:patch.disabled??user.disabled??false
});
const lastConnectionFor=(user:PanelUser)=>{
 const devices=[...(user.active_device_details||[])].sort((a,b)=>Date.parse(b.last_seen||"")-Date.parse(a.last_seen||""));
 const device=devices[0];
 return {
  last_seen:device?.last_seen||user.last_seen||"",
  remote_ip:device?.remote_ip||user.last_remote_ip||"",
  user_agent:device?.user_agent||user.last_user_agent||"",
  country:device?.country||user.last_country||"",
  region:device?.region||user.last_region||"",
  city:device?.city||user.last_city||"",
  asn:device?.asn||user.last_asn||0,
  as_organization:device?.as_organization||user.last_as_organization||""
 };
};
export default function UsersPage({users,loading,onMutate,onLoadLinks,onLoadSubscription}:Props){
 const [createOpen,setCreateOpen]=useState(false),[linkUser,setLinkUser]=useState(""),[editUser,setEditUser]=useState<PanelUser>(),[deviceUser,setDeviceUser]=useState<PanelUser>();
 const [bundle,setBundle]=useState<Bundle>(),[subscriptionURL,setSubscriptionURL]=useState("");
 const [subscriptionQR,setSubscriptionQR]=useState(""),[singBoxQR,setSingBoxQR]=useState("");
 const [singBoxJSON,setSingBoxJSON]=useState("");
 const [subscriptionFormat,setSubscriptionFormat]=useState<SubscriptionFormat>("sing-box");
 const linkRequest=useRef(0);
 const [userForm]=Form.useForm(),[editForm]=Form.useForm();
 async function createUser(v:UserFormValues){
  try{
   await onMutate({action:"create",payload:{username:v.username,password:v.password,expires_at:v.expires?.toISOString()||"",traffic_limit_bytes:gigabytesToBytes(v.limit),disabled:false}});
   setCreateOpen(false);userForm.resetFields();
  }catch{}
 }
 async function updatePolicy(user:PanelUser,patch:Partial<UserPolicy>,username=user.username){
  await onMutate({action:"update",payload:{username,...policyFor(user,patch)}});
 }
 async function editUserSubmit(v:{username:string;password?:string;expires?:Dayjs|null;limit?:number}){
  if(!editUser)return;
  const oldUsername=editUser.username,newUsername=v.username.trim();
  if(newUsername!==oldUsername){await onMutate({action:"rename",payload:{username:oldUsername,new_username:newUsername,...(v.password?{password:v.password}:{})}});}
  else if(v.password){await onMutate({action:"rotate",payload:{username:oldUsername,password:v.password}});}
  await updatePolicy(editUser,{expires_at:v.expires?.toISOString()||"",traffic_limit_bytes:gigabytesToBytes(v.limit)},newUsername);
  setEditUser(undefined);editForm.resetFields();
 }
 async function showLinks(username:string){
  const request=++linkRequest.current;
  setLinkUser(username);setBundle(undefined);setSubscriptionURL("");setSubscriptionQR("");setSingBoxQR("");setSingBoxJSON("");setSubscriptionFormat("sing-box");
  try{
   const [nextBundle,nextSubscription]=await Promise.all([onLoadLinks(username),onLoadSubscription(username)]);
   if(request!==linkRequest.current)return;
   const {profileURL}=singBoxProfileLinks(nextSubscription,username);
   setBundle(nextBundle);setSubscriptionURL(nextSubscription);
   const response=await fetch(profileURL,{headers:{Accept:"application/json"},credentials:"same-origin",cache:"no-store"});
   if(!response.ok)throw new Error("Не удалось загрузить JSON sing-box");
   const config=await response.json();
   if(request===linkRequest.current)setSingBoxJSON(JSON.stringify(config,null,2));
  }
  catch(e){if(request===linkRequest.current)message.error(e instanceof Error?e.message:"Ссылки недоступны")}
 }
 async function copy(value:string){
  try{await navigator.clipboard.writeText(value);message.success("Ссылка скопирована")}
  catch{message.error("Не удалось скопировать ссылку")}
 }
 const {profileURL:singBoxSubscriptionURL,importURL:singBoxImportURL}=singBoxProfileLinks(subscriptionURL,linkUser);
 const selectedSubscription=subscriptionPayload(subscriptionFormat,subscriptionURL,linkUser,bundle);
 useEffect(()=>{
  let active=true;setSubscriptionQR("");
  if(selectedSubscription&&subscriptionFormat!=="sing-box"){
   QRCode.toDataURL(selectedSubscription,{width:320,margin:4,errorCorrectionLevel:"M"}).then(value=>{if(active)setSubscriptionQR(value)}).catch(()=>{if(active)setSubscriptionQR("")});
  }
  return()=>{active=false};
 },[selectedSubscription,subscriptionFormat]);
 useEffect(()=>{
  let active=true;setSingBoxQR("");
  if(singBoxImportURL){
   QRCode.toDataURL(singBoxImportURL,{width:320,margin:4,errorCorrectionLevel:"M"}).then(value=>{if(active)setSingBoxQR(value)}).catch(()=>{if(active)setSingBoxQR("")});
  }
  return()=>{active=false};
 },[singBoxImportURL]);
 const selectedQR=subscriptionFormat==="sing-box"?singBoxQR:subscriptionQR;
 const domain=bundle?.naive_link.match(/@([^:/?]+)/)?.[1]||"—";
 const transport=bundle?.naive_link.startsWith("naive+https://")?"HTTPS / HTTP/2":"—";
 const linkFields=bundle?[{key:"naive",title:"NaiveProxy",value:bundle.naive_link,qr:bundle.naive_qr,hint:"Подключение NaiveProxy по HTTPS / HTTP/2."},{key:"shadowrocket",title:"Shadowrocket",value:bundle.shadowrocket_link,qr:bundle.shadowrocket_qr,hint:"Для Shadowrocket используется HTTPS / HTTP/2."}]:[];
 const columns=[
  {title:"Действия",key:"actions",width:200,render:(_:unknown,r:PanelUser)=><Space size={12} className="user-row-actions">
   <Tooltip title="Ссылка и QR-код"><Button type="text" size="small" icon={<LinkOutlined/>} onClick={()=>void showLinks(r.username)}/></Tooltip>
   <Popover trigger="click" placement="bottomLeft" content={<div className="user-info-popover">
    <Typography.Text strong>{r.username}</Typography.Text>
    <div><span>Статус</span><b>{r.disabled?"Отключён":r.online?"В сети":"Не в сети"}</b></div>
    <div><span>Активные сессии</span><b>{r.active_sessions}</b></div>
    <div><span>Последнее подключение</span><b>{r.last_seen?new Date(r.last_seen).toLocaleString("ru-RU"):"Нет данных"}</b></div>
    <div><span>IP клиента</span><b>{r.last_remote_ip||"Не определён"}</b></div>
    <div><span>Клиентское приложение</span><b>{r.last_user_agent||"Нет данных"}</b></div>
   </div>}><Tooltip title="Информация о пользователе"><Button type="text" size="small" icon={<InfoCircleOutlined/>}/></Tooltip></Popover>
   <Popconfirm title={"Сбросить счётчик трафика пользователя "+r.username+"?"} description="Отправленный и полученный трафик будут обнулены." onConfirm={()=>void onMutate({action:"reset-traffic",payload:{username:r.username}})}><Tooltip title="Сбросить трафик"><Button type="text" size="small" icon={<ReloadOutlined/>}/></Tooltip></Popconfirm>
   <Tooltip title="Изменить"><Button type="text" size="small" icon={<EditOutlined/>} onClick={()=>{setEditUser(r);editForm.setFieldsValue({username:r.username,password:"",expires:r.expires_at?dayjs(r.expires_at):null,limit:bytesToGigabytes(r.traffic_limit_bytes||0)})}}/></Tooltip>
   <Popconfirm title={"Удалить пользователя "+r.username+"?"} onConfirm={()=>void onMutate({action:"delete",payload:{username:r.username}})}><Tooltip title="Удалить"><Button type="text" danger size="small" icon={<DeleteOutlined/>}/></Tooltip></Popconfirm>
  </Space>},
  {title:"Включён",key:"enabled",width:84,align:"center" as const,render:(_:unknown,r:PanelUser)=><Switch size="small" checked={!r.disabled} onChange={checked=>void updatePolicy(r,{disabled:!checked})}/>},
  {title:"В сети",key:"online",width:92,align:"center" as const,render:(_:unknown,r:PanelUser)=><Tag className={r.online?"user-online-tag":"user-offline-tag"}>{r.online?"В сети":"Не в сети"}</Tag>},
  {title:"Клиент",dataIndex:"username",key:"username",width:180,render:(v:string)=><Typography.Text strong className="user-client-name">{v}</Typography.Text>},
  {title:"Трафик",key:"traffic",width:270,render:(_:unknown,r:PanelUser)=>{
   const unlimited=!r.traffic_limit_bytes;
   const percent=unlimited?0:Math.min(100,r.used_bytes/r.traffic_limit_bytes*100);
   return <Tooltip placement="top" title={<div className="user-traffic-tooltip"><div>↑ Отправлено: {formatBytes(r.uploaded_bytes||0)}</div><div>↓ Получено: {formatBytes(r.downloaded_bytes||0)}</div></div>}><div className="user-traffic-cell"><div className="user-traffic-total">{formatBytes(r.used_bytes)} <span>/ {unlimited?"∞":formatBytes(r.traffic_limit_bytes)}</span></div><Progress percent={unlimited?100:percent} showInfo={false} size="small" strokeColor="#722ed1" trailColor="#f1edf7"/></div></Tooltip>;
  }},
  {title:"Устройство",key:"device",width:140,align:"center" as const,render:(_:unknown,r:PanelUser)=><Button type="link" onClick={()=>setDeviceUser(r)}>Показать</Button>},
  {title:"Остаток",key:"remaining",width:110,align:"center" as const,render:(_:unknown,r:PanelUser)=><span className="user-metric-pill">{r.traffic_limit_bytes?formatBytes(Math.max(0,r.traffic_limit_bytes-r.used_bytes)):"∞"}</span>},
  {title:"Длительность",key:"duration",width:130,align:"center" as const,render:(_:unknown,r:PanelUser)=><span className="user-metric-pill">{r.expires_at?(()=>{const ms=new Date(r.expires_at).getTime()-Date.now();if(ms<=0)return "Истёк";const days=Math.ceil(ms/86400000);return days+" дн."})():"∞"}</span>}
 ];
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>Пользователи</Typography.Title><Typography.Text type="secondary">Учётные записи, активные сессии, срок действия и лимиты трафика</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>setCreateOpen(true)}>Добавить пользователя</Button></div>
  <Card className="users-table-card"><Table className="users-table" rowKey="username" loading={loading} dataSource={users} pagination={{pageSize:10}} columns={columns} scroll={{x:1280}} locale={{emptyText:"Пользователей пока нет"}}/></Card>
  <Modal title="Новый пользователь" open={createOpen} onCancel={()=>setCreateOpen(false)} onOk={()=>userForm.submit()} okText="Создать">
   <Form form={userForm} layout="vertical" onFinish={createUser}>
    <Form.Item name="username" label="Логин" rules={[{required:true,pattern:/^[A-Za-z0-9._-]{1,64}$/}]}><Input/></Form.Item>
    <Form.Item name="password" label="Пароль" rules={[{required:true,min:12,max:128}]}><Space.Compact style={{width:"100%"}}><Input autoComplete="new-password"/><Button aria-label="Сгенерировать пароль" title="Сгенерировать случайный пароль" icon={<ReloadOutlined/>} onClick={()=>userForm.setFieldsValue({password:generatePassword()})}/></Space.Compact></Form.Item>
    <Form.Item name="expires" label="Действует до (необязательно)"><DatePicker showTime style={{width:"100%"}}/></Form.Item>
    <Form.Item name="limit" label="Лимит трафика, ГБ" initialValue={0} extra="0 — без ограничения; 1 ГБ = 1024 МБ"><InputNumber min={0} step={0.1} precision={2} style={{width:"100%"}}/></Form.Item>
   </Form>
  </Modal>
  <Modal title={"Изменить пользователя — "+(editUser?.username||"")} open={!!editUser} onCancel={()=>{setEditUser(undefined);editForm.resetFields()}} onOk={()=>editForm.submit()} okText="Сохранить">
   <Form form={editForm} layout="vertical" onFinish={editUserSubmit}>
    <Form.Item name="username" label="Логин" rules={[{required:true,pattern:/^[A-Za-z0-9._-]{1,64}$/}]}><Input/></Form.Item>
    <Form.Item name="password" label="Новый пароль (пусто — без изменений)" rules={[{min:12,max:128}]}><Input.Password autoComplete="new-password"/></Form.Item>
    <Form.Item name="expires" label="Действует до (пусто — без срока)"><DatePicker showTime allowClear style={{width:"100%"}}/></Form.Item>
    <Form.Item name="limit" label="Лимит трафика, ГБ" extra="0 — без ограничения"><InputNumber min={0} step={0.1} precision={2} style={{width:"100%"}}/></Form.Item>
   </Form>
  </Modal>
  <Modal title={"Последнее подключение — "+(deviceUser?.username||"")} open={!!deviceUser} onCancel={()=>setDeviceUser(undefined)} footer={<Button onClick={()=>setDeviceUser(undefined)}>Закрыть</Button>} width={560}>
   {deviceUser?(()=>{const connection=lastConnectionFor(deviceUser);return <div className="user-info-popover">
    <div><span>Дата и время</span><b>{connection.last_seen?new Date(connection.last_seen).toLocaleString("ru-RU"):"Нет данных"}</b></div>
    <div><span>IP-адрес</span><b>{connection.remote_ip||"Нет данных"}</b></div>
    <div><span>Местоположение</span><b>{[connection.city,connection.region,connection.country].filter(Boolean).join(", ")||"Нет данных"}</b></div>
    <div><span>ASN</span><b>{connection.asn?"AS"+connection.asn:"Нет данных"}</b></div>
    <div><span>Провайдер</span><b>{connection.as_organization||"Нет данных"}</b></div>
    <div><span>User-Agent</span><b>{connection.user_agent||"Нет данных"}</b></div>
   </div>})():null}
  </Modal>
  <Modal className="connection-links-modal" title={"Ссылки подключения — "+linkUser} open={!!linkUser} onCancel={()=>{linkRequest.current++;setLinkUser("");setBundle(undefined);setSubscriptionURL("");setSubscriptionQR("");setSingBoxQR("");setSingBoxJSON("")}} footer={null} width={500} destroyOnClose>
   {!bundle?<Typography.Text type="secondary">Загружаем ссылки и QR-коды…</Typography.Text>:<div className="connection-links-content">
    <div className="connection-link-field"><Typography.Text>Домен подключения</Typography.Text><Select disabled value={domain} options={[{value:domain,label:domain}]}/></div>
    <div className="connection-link-field"><Typography.Text>Транспорт NaiveProxy</Typography.Text><Select disabled value={transport} options={[{value:transport,label:transport}]}/></div>
    <Divider/>
    <div className="connection-link-field"><Typography.Text strong>Единая подписка</Typography.Text><Select<SubscriptionFormat> value={subscriptionFormat} onChange={value=>{setSubscriptionQR("");setSubscriptionFormat(value)}} options={[{value:"sing-box",label:"sing-box 1.14 (удалённый профиль)"},{value:"naive",label:"NaiveProxy"},{value:"shadowrocket",label:"Shadowrocket"},{value:"uri",label:"URL списка ссылок"}]}/><Input readOnly value={selectedSubscription}/><Typography.Text type="secondary" className="connection-link-hint">{subscriptionFormat==="sing-box"?"QR содержит одну ссылку импорта удалённого JSON-профиля sing-box 1.14. Сканируйте в приложении sing-box.":subscriptionFormat==="uri"?"URL возвращает текстовый список NaiveProxy и Shadowrocket для приложений, поддерживающих этот формат. Для sing-box выберите удалённый профиль.":"QR содержит одну ссылку подключения для выбранного приложения."}</Typography.Text>{selectedQR?<img className="qr-image subscription-qr" src={selectedQR} alt="QR-код выбранного формата подписки"/>:<Typography.Text type="secondary">QR-код пока недоступен. Можно скопировать ссылку.</Typography.Text>}<Button type="primary" block icon={<CopyOutlined/>} disabled={!selectedSubscription} onClick={()=>void copy(selectedSubscription)}>Скопировать ссылку подписки</Button></div>
    <Divider/>
    <Collapse className="connection-link-qr" items={[
     ...linkFields.map(c=>({key:c.key,label:"Подключение "+c.title,children:<div className="connection-link-field"><Input readOnly value={c.value}/><Typography.Text type="secondary" className="connection-link-hint">{c.hint}</Typography.Text><img className="qr-image" src={"data:image/png;base64,"+c.qr} alt={"QR "+c.title}/><Button block icon={<CopyOutlined/>} onClick={()=>void copy(c.value)}>Скопировать ссылку {c.title}</Button></div>})),
     {key:"sing-box",label:"Подключение sing-box (JSON / HTTP/2)",children:<div className="connection-link-field"><Input readOnly value={singBoxImportURL}/><Typography.Text type="secondary" className="connection-link-hint">QR и ссылка открывают импорт удалённого профиля sing-box. Приложение загрузит JSON-конфигурацию по защищённому адресу подписки. Naive outbound поверх TLS и HTTP/2; QUIC / HTTP/3 отключён. Профиль рассчитан на sing-box 1.14.</Typography.Text>{singBoxQR?<img className="qr-image subscription-qr" src={singBoxQR} alt="QR-код импорта sing-box"/>:<Typography.Text type="secondary">Формируем QR-код импорта…</Typography.Text>}<Button block icon={<CopyOutlined/>} onClick={()=>void copy(singBoxImportURL)}>Скопировать ссылку импорта sing-box</Button><Button block icon={<CopyOutlined/>} onClick={()=>void copy(singBoxSubscriptionURL)}>Скопировать URL JSON sing-box</Button><Button block icon={<CopyOutlined/>} disabled={!singBoxJSON} onClick={()=>void copy(singBoxJSON)}>Скопировать JSON sing-box</Button></div>}
    ]}/>
   </div>}
  </Modal>
 </>;
}
