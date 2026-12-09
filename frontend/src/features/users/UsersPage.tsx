import React,{useState} from "react";
import {Button,Card,Collapse,DatePicker,Divider,Form,Input,InputNumber,Modal,Popconfirm,Select,Space,Table,Tag,Typography,message,Tooltip} from "antd";
import {CopyOutlined,PlusOutlined,LinkOutlined,PauseCircleOutlined,CalendarOutlined,LockOutlined,EditOutlined,DeleteOutlined,ReloadOutlined} from "@ant-design/icons";
import dayjs,{Dayjs} from "dayjs";
import type {Bundle,PanelUser,UserMutation,UserPolicy} from "../../shared/models";

type Props={users:PanelUser[];loading:boolean;onMutate:(mutation:UserMutation)=>Promise<void>;onLoadLinks:(username:string)=>Promise<Bundle>};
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
export default function UsersPage({users,loading,onMutate,onLoadLinks}:Props){
 const [createOpen,setCreateOpen]=useState(false),[passwordOpen,setPasswordOpen]=useState(false),[linkUser,setLinkUser]=useState(""),[expiryUser,setExpiryUser]=useState<PanelUser>(),[limitUser,setLimitUser]=useState<PanelUser>();
 const [bundle,setBundle]=useState<Bundle>();
 const [userForm]=Form.useForm(),[passwordForm]=Form.useForm(),[expiryForm]=Form.useForm(),[limitForm]=Form.useForm();
 async function createUser(v:UserFormValues){
  try{
   await onMutate({action:"create",payload:{username:v.username,password:v.password,expires_at:v.expires?.toISOString()||"",traffic_limit_bytes:gigabytesToBytes(v.limit),disabled:false}});
   setCreateOpen(false);userForm.resetFields();
  }catch{}
 }
 async function rotatePassword(v:{username:string;password:string}){
  try{await onMutate({action:"rotate",payload:v});setPasswordOpen(false);passwordForm.resetFields()}catch{}
 }
 async function updatePolicy(user:PanelUser,patch:Partial<UserPolicy>){
  await onMutate({action:"update",payload:{username:user.username,...policyFor(user,patch)}});
 }
 async function showLinks(username:string){
  setLinkUser(username);setBundle(undefined);
  try{setBundle(await onLoadLinks(username))}
  catch(e){message.error(e instanceof Error?e.message:"Ссылки недоступны")}
 }
 async function copy(value:string){
  try{await navigator.clipboard.writeText(value);message.success("Ссылка скопирована")}
  catch{message.error("Не удалось скопировать ссылку")}
 }
 const domain=bundle?.naive_link.match(/@([^:/?]+)/)?.[1]||"—";
 const transport=bundle?.naive_link.startsWith("naive+https://")?"HTTPS / HTTP/2":"—";
 const linkFields=bundle?[{key:"naive",title:"NaiveProxy",value:bundle.naive_link,qr:bundle.naive_qr},{key:"shadowrocket",title:"Shadowrocket",value:bundle.shadowrocket_link,qr:bundle.shadowrocket_qr}]:[];
 const columns=[
  {title:"Логин",dataIndex:"username",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},
  {title:"Статус",render:(_:unknown,r:PanelUser)=>{
   const expired=!!r.expires_at&&Date.now()>=new Date(r.expires_at).getTime();
   const quota=r.traffic_limit_bytes>0&&r.used_bytes>=r.traffic_limit_bytes;
   const label=r.disabled?"Отключён":expired?"Истёк":quota?"Лимит исчерпан":"Активен";
   return <Tag color={r.disabled||expired||quota?"default":"success"}>{label}</Tag>;
  }},
  {title:"Подключение",render:(_:unknown,r:PanelUser)=><Tooltip title={r.active_sessions?"Активных сессий: "+r.active_sessions:"Нет активных сессий"}><Tag color={r.online?"success":"default"}>{r.online?"Online":"Offline"}</Tag></Tooltip>},
  {title:"Срок действия",render:(_:unknown,r:PanelUser)=>r.expires_at?new Date(r.expires_at).toLocaleString("ru-RU"):"Без срока"},
  {title:"Трафик",render:(_:unknown,r:PanelUser)=><Space direction="vertical" size={0}><Typography.Text>{formatBytes(r.used_bytes)} / {r.traffic_limit_bytes?formatBytes(r.traffic_limit_bytes):"∞"}</Typography.Text>{r.traffic_limit_bytes>0&&<Typography.Text type="secondary">{Math.min(100,r.used_bytes/r.traffic_limit_bytes*100).toFixed(1)}%</Typography.Text>}</Space>},
  {title:"Действия",width:310,render:(_:unknown,r:PanelUser)=><Space wrap size={[6,6]}>
   <Button size="small" icon={<LinkOutlined/>} onClick={()=>void showLinks(r.username)}>Ссылка</Button>
   <Button size="small" icon={<PauseCircleOutlined/>} onClick={()=>void updatePolicy(r,{disabled:!r.disabled})}>{r.disabled?"Включить":"Отключить"}</Button>
   <Button size="small" icon={<CalendarOutlined/>} onClick={()=>{setExpiryUser(r);expiryForm.setFieldsValue({expires:r.expires_at?dayjs(r.expires_at):null})}}>Срок</Button>
   <Button size="small" icon={<LockOutlined/>} onClick={()=>{passwordForm.setFieldsValue({username:r.username});setPasswordOpen(true)}}>Пароль</Button>
   <Button size="small" icon={<EditOutlined/>} onClick={()=>{setLimitUser(r);limitForm.setFieldsValue({limit:bytesToGigabytes(r.traffic_limit_bytes||0)})}}>Лимит</Button>
   <Popconfirm title={"Удалить пользователя "+r.username+"?"} onConfirm={()=>void onMutate({action:"delete",payload:{username:r.username}})}><Button size="small" danger icon={<DeleteOutlined/>}/></Popconfirm>
  </Space>}
 ];
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>Пользователи</Typography.Title><Typography.Text type="secondary">Учётные записи, активные сессии, срок действия и лимиты трафика</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>setCreateOpen(true)}>Добавить пользователя</Button></div>
  <Card><Table rowKey="username" loading={loading} dataSource={users} pagination={{pageSize:10}} columns={columns} locale={{emptyText:"Пользователей пока нет"}}/></Card>
  <Modal title="Новый пользователь" open={createOpen} onCancel={()=>setCreateOpen(false)} onOk={()=>userForm.submit()} okText="Создать">
   <Form form={userForm} layout="vertical" onFinish={createUser}>
    <Form.Item name="username" label="Логин" rules={[{required:true,pattern:/^[A-Za-z0-9._-]{1,64}$/}]}><Input/></Form.Item>
    <Form.Item name="password" label="Пароль" rules={[{required:true,min:12,max:128}]}><Space.Compact style={{width:"100%"}}><Input autoComplete="new-password"/><Button aria-label="Сгенерировать пароль" title="Сгенерировать случайный пароль" icon={<ReloadOutlined/>} onClick={()=>userForm.setFieldsValue({password:generatePassword()})}/></Space.Compact></Form.Item>
    <Form.Item name="expires" label="Действует до (необязательно)"><DatePicker showTime style={{width:"100%"}}/></Form.Item>
    <Form.Item name="limit" label="Лимит трафика, ГБ" initialValue={0} extra="0 — без ограничения; 1 ГБ = 1024 МБ"><InputNumber min={0} step={0.1} precision={2} style={{width:"100%"}}/></Form.Item>
   </Form>
  </Modal>
  <Modal title="Сменить пароль" open={passwordOpen} onCancel={()=>setPasswordOpen(false)} onOk={()=>passwordForm.submit()} okText="Сохранить">
   <Form form={passwordForm} layout="vertical" onFinish={rotatePassword}>
    <Form.Item name="username" label="Пользователь"><Input disabled/></Form.Item>
    <Form.Item name="password" label="Новый пароль" rules={[{required:true,min:12,max:128}]}><Input.Password/></Form.Item>
   </Form>
  </Modal>
  <Modal title={"Срок действия — "+(expiryUser?.username||"")} open={!!expiryUser} onCancel={()=>setExpiryUser(undefined)} onOk={()=>expiryForm.submit()} okText="Сохранить">
   <Form form={expiryForm} layout="vertical" onFinish={async v=>{if(expiryUser){await updatePolicy(expiryUser,{expires_at:v.expires?.toISOString()||""});setExpiryUser(undefined)}}}>
    <Form.Item name="expires" label="Действует до (пусто — без срока)"><DatePicker showTime allowClear style={{width:"100%"}}/></Form.Item>
   </Form>
  </Modal>
  <Modal title={"Лимит трафика — "+(limitUser?.username||"")} open={!!limitUser} onCancel={()=>setLimitUser(undefined)} onOk={()=>limitForm.submit()} okText="Сохранить">
   <Form form={limitForm} layout="vertical" onFinish={async v=>{if(limitUser){await updatePolicy(limitUser,{traffic_limit_bytes:gigabytesToBytes(v.limit)});setLimitUser(undefined)}}}>
    <Form.Item name="limit" label="Лимит трафика, ГБ" extra="0 — без ограничения; 1 ГБ = 1024 МБ"><InputNumber min={0} step={0.1} precision={2} style={{width:"100%"}}/></Form.Item>
   </Form>
  </Modal>
  <Modal className="connection-links-modal" title={"Ссылки подключения — "+linkUser} open={!!linkUser} onCancel={()=>{setLinkUser("");setBundle(undefined)}} footer={null} width={500} destroyOnClose>
   {!bundle?<Typography.Text type="secondary">Загружаем ссылки и QR-коды…</Typography.Text>:<div className="connection-links-content">
    <div className="connection-link-field"><Typography.Text>Домен подключения</Typography.Text><Select disabled value={domain} options={[{value:domain,label:domain}]}/></div>
    <div className="connection-link-field"><Typography.Text>Транспорт NaiveProxy</Typography.Text><Select disabled value={transport} options={[{value:transport,label:transport}]}/></div>
    <div className="connection-link-field"><Typography.Text>Ссылка для NaiveProxy</Typography.Text><Input readOnly value={bundle.naive_link}/><Typography.Text type="secondary" className="connection-link-hint">Ссылка содержит данные доступа. Не передавайте её посторонним.</Typography.Text><Button block icon={<CopyOutlined/>} onClick={()=>void copy(bundle.naive_link)}>Скопировать ссылку NaiveProxy</Button></div>
    <Divider/>
    <div className="connection-link-field"><Typography.Text>Ссылка для Shadowrocket</Typography.Text><Input readOnly value={bundle.shadowrocket_link}/><Typography.Text type="secondary" className="connection-link-hint">Для Shadowrocket используется HTTPS / HTTP/2.</Typography.Text><Button type="primary" block icon={<CopyOutlined/>} onClick={()=>void copy(bundle.shadowrocket_link)}>Скопировать ссылку Shadowrocket</Button></div>
    <Collapse className="connection-link-qr" items={linkFields.map(c=>({key:c.key,label:"QR-код "+c.title,children:<img className="qr-image" src={"data:image/png;base64,"+c.qr} alt={"QR "+c.title}/> }))}/>
   </div>}
  </Modal>
 </>;
}
