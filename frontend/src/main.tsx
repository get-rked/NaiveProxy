import React, { useEffect, useState } from "react";
import QRCode from "qrcode";
import ReactDOM from "react-dom/client";
import {
  Alert, Button, Card, Col, Collapse, ConfigProvider, Descriptions, Divider, Form, Input,
  InputNumber, Layout, Menu, Modal, Popconfirm, Row, Select, Space, Statistic,
  Table, Tag, Typography, message, theme
} from "antd";
import type { TableColumnsType } from "antd";
import {
  AppstoreOutlined, TeamOutlined, GlobalOutlined, SafetyCertificateOutlined,
  CloudServerOutlined, PlusOutlined, ReloadOutlined, LogoutOutlined,
  LockOutlined, DeleteOutlined, EditOutlined, CheckCircleOutlined,
  PauseCircleOutlined, ThunderboltOutlined, FileProtectOutlined, LinkOutlined, CopyOutlined, CalendarOutlined
} from "@ant-design/icons";
import "antd/dist/reset.css";
import "./style.css";

type User = {id:string;username:string;status:string;online:boolean;expires_at?:string;traffic_limit_bytes:number;traffic_used_bytes:number;created_at:string;updated_at:string};
type Domain = {id:string;hostname:string;probe_domain:string;carrier_mode:string;expected_ips:string[];resolved_ips:string[];probe_resolved_ips:string[];status:string;created_at:string};
type Certificate = {id:string;name:string;domains:string[];not_before:string;not_after:string;fingerprint_sha256:string;created_at:string};
type BackupArchive = {name:string;size:number;modified_at:string};
type Upstream = {id:string;hostname:string;port:number;target_url:string;status:string;http_status:number};
type UpstreamCandidate = {port:number;url:string;http_status:number;healthy:boolean;error?:string};
const {Header,Sider,Content}=Layout;
const BASE_PATH = import.meta.env.BASE_URL.replace(/\/$/, "");
const withBasePath = (path:string) => `${BASE_PATH}${path}`;

function App(){
 const [token,setToken]=useState("");
 const [loginToken,setLoginToken]=useState("");
 const [authorized,setAuthorized]=useState(false);
 const [active,setActive]=useState("overview");
 const [loading,setLoading]=useState(false);
 const [users,setUsers]=useState<User[]>([]);
 const [domains,setDomains]=useState<Domain[]>([]);
 const [certificates,setCertificates]=useState<Certificate[]>([]);
 const [backups,setBackups]=useState<BackupArchive[]>([]);
 const [upstreams,setUpstreams]=useState<Upstream[]>([]);
 const [upstreamCandidates,setUpstreamCandidates]=useState<UpstreamCandidate[]>([]);
 const [domainCerts,setDomainCerts]=useState<Record<string,Certificate|null>>({});
 const [userOpen,setUserOpen]=useState(false);
 const [domainOpen,setDomainOpen]=useState(false);
 const [upstreamOpen,setUpstreamOpen]=useState(false);
 const [certOpen,setCertOpen]=useState(false);
 const [assignOpen,setAssignOpen]=useState(false);
 const [passwordOpen,setPasswordOpen]=useState(false);
 const [expiryOpen,setExpiryOpen]=useState(false);
 const [limitOpen,setLimitOpen]=useState(false);
 const [linkOpen,setLinkOpen]=useState(false);
 const [proxyLink,setProxyLink]=useState("");
 const [qrCodeDataURL,setQrCodeDataURL]=useState("");
 const [shadowrocketQrCodeDataURL,setShadowrocketQrCodeDataURL]=useState("");
 const [linkDomainID,setLinkDomainID]=useState("");
 const [linkCarrier,setLinkCarrier]=useState("https");
 const [shadowrocketLink,setShadowrocketLink]=useState("");
 const [selectedUser,setSelectedUser]=useState<User|null>(null);
 const [selectedDomain,setSelectedDomain]=useState<Domain|null>(null);
 const [userForm]=Form.useForm();
 const [domainForm]=Form.useForm();
 const [upstreamForm]=Form.useForm();
 const [certForm]=Form.useForm();
 const [assignForm]=Form.useForm();
 const [passwordForm]=Form.useForm();
 const [expiryForm]=Form.useForm();
 const [limitForm]=Form.useForm();

 async function request<T=unknown>(path:string,method="GET",body?:unknown):Promise<T>{
  const headers:Record<string,string>={Accept:"application/json"};
  if(token)headers.Authorization=`Bearer ${token}`;
  if(body!==undefined)headers["Content-Type"]="application/json";
  const response=await fetch(withBasePath(path),{method,headers,body:body===undefined?undefined:JSON.stringify(body)});
  const data=response.status===204?undefined:await response.json().catch(()=>undefined);
  if(!response.ok){throw new Error((data as {error?:string}|undefined)?.error||`HTTP ${response.status}`);}
  return data as T;
 }

 async function refresh(){
  setLoading(true);
  try{
   const [u,d,c,b,p]=await Promise.all([
    request<User[]>("/api/v1/users"),
    request<Domain[]>("/api/v1/domains"),
    request<Certificate[]>("/api/v1/tls/certificates"),
    request<BackupArchive[]>("/api/v1/backups"),
    request<Upstream[]>("/api/v1/upstreams")
   ]);
   setUsers(u);setDomains(d);setCertificates(c);setBackups(b);setUpstreams(p);
   const assignments:Record<string,Certificate|null>={};
   await Promise.all(d.map(async item=>{
    try{assignments[item.id]=await request<Certificate>(`/api/v1/domains/${item.id}/tls`);}
    catch{assignments[item.id]=null;}
   }));
   setDomainCerts(assignments);
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось загрузить данные");}
  finally{setLoading(false);}
 }

 useEffect(()=>{if(authorized){void refresh();}},[authorized,token]);
 useEffect(()=>{
  if(!authorized)return;
  const timer=window.setInterval(async()=>{
   try{const current=await request<User[]>("/api/v1/users");setUsers(current);}
   catch{/* retain last known status; normal refresh reports connection errors */}
  },3000);
  return ()=>window.clearInterval(timer);
 },[authorized,token]);
useEffect(()=>{let current=true;if(!proxyLink){setQrCodeDataURL("");return ()=>{current=false;};}void QRCode.toDataURL(proxyLink,{width:240,margin:2,errorCorrectionLevel:"M"}).then(value=>{if(current)setQrCodeDataURL(value);}).catch(()=>{if(current)setQrCodeDataURL("");});return ()=>{current=false;};},[proxyLink]);
 useEffect(()=>{let current=true;if(!shadowrocketLink){setShadowrocketQrCodeDataURL("");return ()=>{current=false;};}void QRCode.toDataURL(shadowrocketLink,{width:240,margin:2,errorCorrectionLevel:"M"}).then(value=>{if(current)setShadowrocketQrCodeDataURL(value);}).catch(()=>{if(current)setShadowrocketQrCodeDataURL("");});return ()=>{current=false;};},[shadowrocketLink]);
 function generatePassword(){const alphabet="ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%_-";const bytes=new Uint8Array(20);crypto.getRandomValues(bytes);return Array.from(bytes,value=>alphabet[value%alphabet.length]).join("");}

 async function login(){
  const candidate=loginToken.trim();
  if(candidate.length<32){message.error("Административный токен должен содержать не менее 32 символов");return;}
  try{
   const response=await fetch(withBasePath("/api/v1/users"),{headers:{Authorization:`Bearer ${candidate}`,Accept:"application/json"}});
   const data=await response.json().catch(()=>undefined);
   if(!response.ok)throw new Error((data as {error?:string}|undefined)?.error||"Неверный токен");
   setToken(candidate);setUsers(data as User[]);setAuthorized(true);
  }catch(e){message.error(e instanceof Error?e.message:"Ошибка авторизации");}
 }

 function logout(){setAuthorized(false);setToken("");setLoginToken("");setUsers([]);setDomains([]);setCertificates([]);setBackups([]);setDomainCerts({});setLinkOpen(false);setProxyLink("");setLinkDomainID("");setSelectedUser(null);setExpiryOpen(false);expiryForm.resetFields();}

 async function createUser(values:any){
  try{await request("/api/v1/users","POST",{username:values.username,password:values.password,expires_at:values.expires_at?.trim()||"",traffic_limit_bytes:Number(values.traffic_limit_bytes||0)});message.success("Пользователь создан");setUserOpen(false);userForm.resetFields();await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось создать пользователя");}
 }
 async function changeStatus(user:User){
  try{const status=user.status==="active"?"disabled":"active";await request(`/api/v1/users/${user.id}/status`,"PATCH",{status});message.success(status==="active"?"Пользователь включён":"Пользователь отключён");await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось изменить статус");}
 }
 async function deleteUser(user:User){
  try{await request(`/api/v1/users/${user.id}`,"DELETE");message.success("Пользователь удалён");await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось удалить пользователя");}
 }
 async function savePassword(values:any){
  if(!selectedUser)return;
  try{await request(`/api/v1/users/${selectedUser.id}/password`,"PUT",{password:values.password});message.success("Пароль изменён");setPasswordOpen(false);passwordForm.resetFields();await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось сменить пароль");}
 }

 async function loadProxyLink(userID:string,domainID:string,carrier:string,client="naive"){
  const result=await request<{url:string}>(`/api/v1/users/${userID}/link?domain_id=${encodeURIComponent(domainID)}&carrier=${encodeURIComponent(carrier)}&client=${encodeURIComponent(client)}`);
  if(client==="shadowrocket")setShadowrocketLink(result.url);else setProxyLink(result.url);
 }
 async function showProxyLink(user:User){
  const profile=domains.find(d=>d.status==="ready");
  if(!profile){message.error("Сначала добавьте готовый доменный профиль");return;}
  const carrier=profile.carrier_mode==="quic"?"quic":"https";
  setSelectedUser(user);setLinkDomainID(profile.id);setLinkCarrier(carrier);setProxyLink("");setShadowrocketLink("");setLinkOpen(true);
  const results=await Promise.allSettled([
   loadProxyLink(user.id,profile.id,carrier,"naive"),
   loadProxyLink(user.id,profile.id,"https","shadowrocket")
  ]);
  if(results.every(result=>result.status==="rejected"))message.error("Не удалось сформировать ссылки подключения");
 }
 async function changeLinkDomain(domainID:string){
  setLinkDomainID(domainID);setProxyLink("");setShadowrocketLink("");
  const profile=domains.find(d=>d.id===domainID);const carrier=profile?.carrier_mode==="quic"?"quic":"https";setLinkCarrier(carrier);
  if(!selectedUser||!domainID)return;
  const results=await Promise.allSettled([
   loadProxyLink(selectedUser.id,domainID,carrier,"naive"),
   loadProxyLink(selectedUser.id,domainID,"https","shadowrocket")
  ]);
  if(results.every(result=>result.status==="rejected"))message.error("Не удалось сформировать ссылки подключения");
 }
 async function changeLinkCarrier(carrier:string){
  setLinkCarrier(carrier);setProxyLink("");
  if(!selectedUser||!linkDomainID)return;
  try{await loadProxyLink(selectedUser.id,linkDomainID,carrier,"naive");}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось сформировать ссылку");}
 }

 async function copyProxyLink(value:string){
  if(!value)return;
  try{await navigator.clipboard.writeText(value);message.success("Ссылка скопирована");}
  catch{message.error("Не удалось скопировать ссылку в буфер обмена");}
 }

 function getSingBoxConfigJSON():string{
  if(!proxyLink||!selectedUser||!linkDomainID)return "";
  const connection=new URL(proxyLink);
  const profile=domains.find(item=>item.id===linkDomainID);
  if(!profile)return "";
  const config={
   log:{level:"info"},
   inbounds:[{
    type:"tun",
    tag:"tun-in",
    address:["172.19.0.1/30","fdfe:dcba:9876::1/126"],
    auto_route:true,
    strict_route:true
   }],
   outbounds:[
    {
     type:"naive",
     tag:"naive-out",
     server:connection.hostname,
     server_port:Number(connection.port||443),
     username:decodeURIComponent(connection.username),
     password:decodeURIComponent(connection.password),
     quic:linkCarrier==="quic",
     udp_over_tcp:{enabled:true,version:2},
     tls:{enabled:true,server_name:connection.hostname}
    },
    {type:"direct",tag:"direct"}
   ],
   route:{auto_detect_interface:true,final:"naive-out"}
  };
  return JSON.stringify(config,null,2);
 }

 function downloadSingBoxConfig(){
  if(!proxyLink||!selectedUser||!linkDomainID){message.error("Сначала сформируйте ссылку подключения");return;}
  try{
   const profile=domains.find(item=>item.id===linkDomainID);
   const configJSON=getSingBoxConfigJSON();
   if(!profile||!configJSON){message.error("Не удалось сформировать JSON-конфигурацию");return;}
   const blob=new Blob([configJSON+"\n"],{type:"application/json;charset=utf-8"});
   const objectURL=URL.createObjectURL(blob);
   const anchor=document.createElement("a");
   anchor.href=objectURL;
   anchor.download=`sing-box-${selectedUser.username}-${profile.hostname}.json`.replace(/[^a-zA-Z0-9._-]/g,"_");
   document.body.appendChild(anchor);
   anchor.click();
   anchor.remove();
   window.setTimeout(()=>URL.revokeObjectURL(objectURL),1000);
   message.success("JSON-конфигурация sing-box скачана");
  }catch(e){
   message.error(e instanceof Error?`Не удалось сформировать JSON: ${e.message}`:"Не удалось сформировать JSON");
  }
 }

 async function saveExpiry(values:any){
  if(!selectedUser)return;
  try{await request(`/api/v1/users/${selectedUser.id}/expiry`,"PUT",{expires_at:values.expires_at?.trim()||""});message.success("Срок действия обновлён");setExpiryOpen(false);expiryForm.resetFields();await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось обновить срок действия");}
 }
 async function saveLimit(values:any){
  if(!selectedUser)return;
  try{await request(`/api/v1/users/${selectedUser.id}/traffic-limit`,"PUT",{limit_bytes:Number(values.limit_bytes||0)});message.success("Лимит трафика обновлён");setLimitOpen(false);limitForm.resetFields();await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось изменить лимит");}
 }
 async function createDomain(values:any){
  try{
   const expected_ips=String(values.expected_ips||"").split(/[\n,; ]+/).map((v:string)=>v.trim()).filter(Boolean);
   await request("/api/v1/domains","POST",{hostname:values.hostname,probe_domain:values.probe_domain,carrier_mode:values.carrier_mode||"https",expected_ips});
   message.success("Доменный профиль добавлен");setDomainOpen(false);domainForm.resetFields();await refresh();
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось добавить домен");await refresh();}
 }
 async function scanUpstreams(){
  try{const items=await request<UpstreamCandidate[]>("/api/v1/upstreams/discover");setUpstreamCandidates(items);if(!items.some(x=>x.http_status>0))message.info("HTTP-приложения не обнаружены");}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось просканировать локальные порты");}
 }
 function openUpstreamModal(){upstreamForm.resetFields();setUpstreamOpen(true);void scanUpstreams();}
 async function createUpstream(values:any){
  try{
   const expected_ips=String(values.expected_ips||"").split(/[\n,; ]+/).map((v:string)=>v.trim()).filter(Boolean);
   await request("/api/v1/upstreams","POST",{hostname:values.hostname,port:Number(values.port),expected_ips});
   message.success("Публичный upstream добавлен");setUpstreamOpen(false);upstreamForm.resetFields();await refresh();
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось добавить public_upstream");}
 }
 async function deleteUpstream(item:Upstream){
  try{await request("/api/v1/upstreams/"+item.id,"DELETE");message.success("Публичный upstream удалён");await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось удалить upstream");}
 }
 async function deleteDomain(domain:Domain){
  try{await request(`/api/v1/domains/${domain.id}`,"DELETE");message.success("Доменный профиль удалён");await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось удалить домен");}
 }
 async function importCertificate(values:any){
  try{
   const domainsList=String(values.domains||"").split(/[\n,; ]+/).map((v:string)=>v.trim()).filter(Boolean);
   await request("/api/v1/tls/certificates","POST",{name:values.name,certificate_pem:values.certificate_pem,private_key_pem:values.private_key_pem,domains:domainsList});
   message.success("Сертификат импортирован");setCertOpen(false);certForm.resetFields();await refresh();
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось импортировать сертификат");}
 }
 async function assignCertificate(values:any){
  try{await request(`/api/v1/domains/${values.domain_id}/tls`,"PUT",{certificate_id:values.certificate_id});message.success("Сертификат назначен");setAssignOpen(false);assignForm.resetFields();await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось назначить сертификат");}
 }
 async function unassignCertificate(domain:Domain){
  try{await request(`/api/v1/domains/${domain.id}/tls`,"DELETE");message.success("Назначение снято, будет использоваться ACME");await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось снять назначение");}
 }
 async function deleteCertificate(cert:Certificate){
  try{await request(`/api/v1/tls/certificates/${cert.id}`,"DELETE");message.success("Сертификат удалён");await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось удалить сертификат");}
 }
 async function createBackup(){
  try{const item=await request<BackupArchive>("/api/v1/backups","POST");message.success(`Резервная копия создана: ${item.name}`);await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось создать резервную копию");}
 }
 async function deleteBackup(item:BackupArchive){
  try{await request(`/api/v1/backups/${encodeURIComponent(item.name)}`,"DELETE");message.success("Резервная копия удалена");await refresh();}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось удалить архив");}
 }
 async function runtimeAction(action:"validate"|"apply"){
  try{await request(`/api/v1/runtime/${action}`,"POST");message.success(action==="validate"?"Конфигурация Caddy корректна":"Конфигурация Caddy применена");}
  catch(e){message.error(e instanceof Error?e.message:"Ошибка Caddy runtime");}
 }

 const userColumns:TableColumnsType<User>=[
  {title:"Логин",dataIndex:"username",key:"username",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},
  {title:"Статус",dataIndex:"status",key:"status",render:(v:string)=><Tag color={v==="active"?"green":"default"}>{v==="active"?"Активен":"Отключён"}</Tag>},
  {title:"Подключение",dataIndex:"online",key:"online",render:(v:boolean)=><Tag color={v?"green":"red"}>{v?"Online":"Offline"}</Tag>},
  {title:"Срок действия",dataIndex:"expires_at",key:"expires_at",render:(v:string)=>(v?new Date(v).toLocaleString("ru-RU"):"Без срока")},
  {title:"Трафик",key:"traffic",render:(_:unknown,u:User)=><span>{(u.traffic_used_bytes/1024/1024).toFixed(1)} MB / {u.traffic_limit_bytes?(`${(u.traffic_limit_bytes/1024/1024).toFixed(1)} MB`):"∞"}</span>},
  {title:"Действия",key:"actions",fixed:"right",render:(_:unknown,u:User)=><Space wrap>
   <Button size="small" icon={<LinkOutlined/>} disabled={u.status!=="active"} onClick={()=>void showProxyLink(u)}>Ссылка</Button>
   <Button size="small" icon={u.status==="active"?<PauseCircleOutlined/>:<CheckCircleOutlined/>} onClick={()=>void changeStatus(u)}>{u.status==="active"?"Отключить":"Включить"}</Button>
   <Button size="small" icon={<CalendarOutlined/>} onClick={()=>{setSelectedUser(u);expiryForm.setFieldsValue({expires_at:u.expires_at||""});setExpiryOpen(true);}}>Срок</Button>
   <Button size="small" icon={<LockOutlined/>} onClick={()=>{setSelectedUser(u);setPasswordOpen(true);}}>Пароль</Button>
   <Button size="small" icon={<EditOutlined/>} onClick={()=>{setSelectedUser(u);limitForm.setFieldsValue({limit_bytes:u.traffic_limit_bytes});setLimitOpen(true);}}>Лимит</Button>
   <Popconfirm title="Удалить пользователя?" onConfirm={()=>void deleteUser(u)}><Button danger size="small" icon={<DeleteOutlined/>}/></Popconfirm>
  </Space>}
 ];

 const domainColumns:TableColumnsType<Domain>=[
  {title:"Домен подключения",dataIndex:"hostname",key:"hostname",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},
  {title:"Self-SNI / probe",dataIndex:"probe_domain",key:"probe_domain"},
  {title:"Транспорт",dataIndex:"carrier_mode",key:"carrier_mode",render:(v:string)=><Tag color={v==="both"?"purple":v==="quic"?"blue":"cyan"}>{v==="both"?"HTTPS + QUIC":v==="quic"?"QUIC / HTTP/3":"HTTPS / HTTP/2"}</Tag>},
  {title:"DNS IP",key:"ips",render:(_:unknown,d:Domain)=><Typography.Text>{d.resolved_ips.join(", ")}</Typography.Text>},
  {title:"TLS",key:"tls",render:(_:unknown,d:Domain)=>domainCerts[d.id]?<Tag color="blue">{domainCerts[d.id]?.name}</Tag>:<Tag color="default">ACME / auto</Tag>},
  {title:"Статус",dataIndex:"status",key:"status",render:(v:string)=><Tag color={v==="ready"?"green":"orange"}>{v}</Tag>},
  {title:"Действия",key:"actions",render:(_:unknown,d:Domain)=><Space wrap>
   <Button size="small" icon={<SafetyCertificateOutlined/>} onClick={()=>{setSelectedDomain(d);assignForm.setFieldsValue({domain_id:d.id});setAssignOpen(true);}}>TLS</Button>
   {domainCerts[d.id]&&<Button size="small" onClick={()=>void unassignCertificate(d)}>Снять TLS</Button>}
   <Popconfirm title="Удалить доменный профиль?" onConfirm={()=>void deleteDomain(d)}><Button danger size="small" icon={<DeleteOutlined/>}/></Popconfirm>
  </Space>}
 ];

 const certColumns:TableColumnsType<Certificate>=[
  {title:"Название",dataIndex:"name",key:"name",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},
  {title:"Домены SAN",dataIndex:"domains",key:"domains",render:(v:string[])=><Space wrap>{v.map(d=><Tag key={d}>{d}</Tag>)}</Space>},
  {title:"Действует до",dataIndex:"not_after",key:"not_after",render:(v:string)=>new Date(v).toLocaleString("ru-RU")},
  {title:"SHA-256",dataIndex:"fingerprint_sha256",key:"fingerprint",render:(v:string)=><Typography.Text code>{v.slice(0,16)}…</Typography.Text>},
  {title:"Действия",key:"actions",render:(_:unknown,c:Certificate)=>{
   const assigned=Object.values(domainCerts).some(x=>x?.id===c.id);
   return <Popconfirm title={assigned?"Сначала снимите назначение сертификата с доменов":"Удалить сертификат?"} disabled={assigned} onConfirm={()=>void deleteCertificate(c)}><Button danger size="small" disabled={assigned} icon={<DeleteOutlined/>}/></Popconfirm>;
  }}
 ];

 if(!authorized){
  return <ConfigProvider theme={{algorithm:theme.defaultAlgorithm}}><div className="login-shell"><Card className="login-card" bordered={false}>
   <div className="login-mark"><SafetyCertificateOutlined/></div>
   <Typography.Title level={3}>NaiveProxy Manager</Typography.Title>
   <Typography.Paragraph type="secondary">Введите административный токен для подключения к панели управления.</Typography.Paragraph>
   <Form layout="vertical" onFinish={()=>void login()}>
    <Form.Item label="Административный токен" required><Input.Password size="large" value={loginToken} onChange={e=>setLoginToken(e.target.value)} placeholder="Токен из manager.env" autoComplete="off"/></Form.Item>
    <Button type="primary" htmlType="submit" size="large" block icon={<LockOutlined/>}>Войти</Button>
   </Form>
   <Typography.Text type="secondary" className="login-hint">Панель не сохраняет токен в браузере. После обновления страницы потребуется повторный вход.</Typography.Text>
  </Card></div></ConfigProvider>;
 }

 const menuItems=[
  {key:"overview",icon:<AppstoreOutlined/>,label:"Обзор"},
  {key:"users",icon:<TeamOutlined/>,label:"Пользователи"},
  {key:"domains",icon:<GlobalOutlined/>,label:"Домены и Self-SNI"},
  {key:"upstreams",icon:<LinkOutlined/>,label:"Публичные приложения"},
  {key:"tls",icon:<SafetyCertificateOutlined/>,label:"TLS и сертификаты"},
  {key:"backups",icon:<FileProtectOutlined/>,label:"Резервные копии"}
 ];
 const title=menuItems.find(x=>x.key===active)?.label||"Обзор";

 return <ConfigProvider theme={{algorithm:theme.defaultAlgorithm}}>
  <Layout className="shell">
   <Sider breakpoint="lg" collapsedWidth="0" theme="light">
    <div className="brand"><span className="brand-icon"><CloudServerOutlined/></span><span>NaiveProxy<br/><small>MANAGER</small></span></div>
    <Menu mode="inline" selectedKeys={[active]} items={menuItems} onClick={({key})=>setActive(key)}/>
    <div className="sider-bottom"><Tag color="green">API подключено</Tag><Typography.Text type="secondary">Администрирование</Typography.Text></div>
   </Sider>
   <Layout>
    <Header className="topbar">
     <Typography.Text strong>{title}</Typography.Text>
     <Space><Button icon={<ReloadOutlined/>} onClick={()=>void refresh()} loading={loading}>Обновить</Button><Button icon={<LogoutOutlined/>} onClick={logout}>Выйти</Button></Space>
    </Header>
    <Content className="content">
     {active==="overview"&&<div>
      <div className="page-heading"><div><Typography.Title level={3}>Обзор системы</Typography.Title><Typography.Text type="secondary">Состояние NaiveProxy и быстрые действия</Typography.Text></div><Space><Button icon={<CheckCircleOutlined/>} onClick={()=>void runtimeAction("validate")}>Проверить конфигурацию</Button><Button type="primary" icon={<ThunderboltOutlined/>} onClick={()=>void runtimeAction("apply")}>Применить</Button></Space></div>
      <Row gutter={[16,16]}>
       <Col xs={24} sm={12} xl={6}><Card><Statistic title="Пользователи" value={users.length}/><Typography.Text type="secondary">{users.filter(u=>u.status==="active").length} активных</Typography.Text></Card></Col>
       <Col xs={24} sm={12} xl={6}><Card><Statistic title="Доменов / SNI" value={domains.length}/><Typography.Text type="secondary">Профили Self-SNI</Typography.Text></Card></Col>
       <Col xs={24} sm={12} xl={6}><Card><Statistic title="TLS сертификаты" value={certificates.length}/><Typography.Text type="secondary">Импортированные</Typography.Text></Card></Col>
       <Col xs={24} sm={12} xl={6}><Card><Statistic title="Активные пользователи" value={users.filter(u=>u.status==="active").length}/><Typography.Text type="secondary">Доступ к прокси</Typography.Text></Card></Col>
      </Row>
      <Row gutter={[16,16]} className="overview-row">
       <Col xs={24} xl={12}><Card title="Последние пользователи" extra={<Button type="link" onClick={()=>setActive("users")}>Все пользователи</Button>}><Table rowKey="id" columns={userColumns.slice(0,3)} dataSource={users.slice(0,5)} pagination={false} size="small" loading={loading}/></Card></Col>
       <Col xs={24} xl={12}><Card title="Доменные профили" extra={<Button type="link" onClick={()=>setActive("domains")}>Все домены</Button>}><Table rowKey="id" columns={domainColumns.slice(0,4)} dataSource={domains.slice(0,5)} pagination={false} size="small" loading={loading}/></Card></Col>
      </Row>
      <Alert type="info" showIcon message="TLS и Self-SNI" description="Для автоматического ACME домены должны указывать на сервер, а входящие порты 80 и 443 должны быть доступны. При импорте собственного сертификата проверьте SAN для обоих доменов профиля."/>
     </div>}
     {active==="users"&&<div>
      <div className="page-heading"><div><Typography.Title level={3}>Пользователи</Typography.Title><Typography.Text type="secondary">Учётные записи, срок действия и лимиты трафика</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>setUserOpen(true)}>Добавить пользователя</Button></div>
      <Card><Table rowKey="id" columns={userColumns} dataSource={users} loading={loading} scroll={{x:1000}} pagination={{pageSize:10,showSizeChanger:false}}/></Card>
     </div>}
     {active==="domains"&&<div>
      <div className="page-heading"><div><Typography.Title level={3}>Домены и Self-SNI</Typography.Title><Typography.Text type="secondary">Проверка DNS и настройка SNI-профилей</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>setDomainOpen(true)}>Добавить домен</Button></div>
      <Alert type="info" showIcon className="section-alert" message="Оба DNS-имени должны разрешаться в IP этого сервера." description="Укажите домен подключения и отдельный probe-домен. Проверка A/AAAA выполняется при сохранении профиля."/>
      <Card><Table rowKey="id" columns={domainColumns} dataSource={domains} loading={loading} scroll={{x:1000}} pagination={{pageSize:10,showSizeChanger:false}}/></Card>
     </div>}
     {active==="upstreams"&&<div>
      <div className="page-heading"><div><Typography.Title level={3}>Публичные приложения</Typography.Title><Typography.Text type="secondary">Публикация локальных HTTP-приложений через отдельный домен</Typography.Text></div><Space><Button icon={<ReloadOutlined/>} onClick={()=>void scanUpstreams()}>Пересканировать порты</Button><Button type="primary" icon={<PlusOutlined/>} onClick={openUpstreamModal}>Добавить приложение</Button></Space></div>
      <Alert type="info" showIcon className="section-alert" message="Сканируются только локальные TCP-порты с HTTP-ответом." description="Домен должен указывать на IP этого сервера. Внешний запрос будет проксироваться Caddy на 127.0.0.1 выбранного порта; протокол NaiveProxy не меняется."/>
      <Card><Table rowKey="id" dataSource={upstreams} loading={loading} pagination={{pageSize:10,showSizeChanger:false}} columns={[
       {title:"Публичный домен",dataIndex:"hostname",key:"hostname"},
       {title:"Локальное приложение",dataIndex:"target_url",key:"target_url"},
       {title:"HTTP",dataIndex:"http_status",key:"http_status",render:(v:number)=>v||"нет ответа"},
       {title:"Состояние",dataIndex:"status",key:"status",render:(v:string)=><Tag color={v==="healthy"?"green":"red"}>{v==="healthy"?"Доступно":"Проблема"}</Tag>},
       {title:"Действия",key:"actions",render:(_:unknown,item:Upstream)=><Popconfirm title="Удалить публикацию?" onConfirm={()=>void deleteUpstream(item)}><Button danger size="small" icon={<DeleteOutlined/>}/></Popconfirm>}
      ]}/></Card>
     </div>}
     {active==="backups"&&<div>
      <div className="page-heading"><div><Typography.Title level={3}>Резервные копии</Typography.Title><Typography.Text type="secondary">Снимок базы, ключа, сертификатов, Caddy и журнала трафика</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>void createBackup()}>Создать копию</Button></div>
      <Alert type="warning" showIcon className="section-alert" message="Архив содержит приватный ключ и конфигурацию прокси." description="Архив защищён правами 0600 в каталоге 0700. Перед переносом на другой сервер используйте дополнительное шифрование."/>
      <Card><Table rowKey="name" dataSource={backups} loading={loading} pagination={{pageSize:10,showSizeChanger:false}} columns={[
       {title:"Архив",dataIndex:"name",key:"name"},
       {title:"Размер",dataIndex:"size",key:"size",render:(v:number)=>`${(v/1024/1024).toFixed(2)} MB`},
       {title:"Создан",dataIndex:"modified_at",key:"date",render:(v:string)=>new Date(v).toLocaleString("ru-RU")},
       {title:"Действия",key:"actions",render:(_:unknown,item:BackupArchive)=><Popconfirm title="Удалить архив?" onConfirm={()=>void deleteBackup(item)}><Button danger size="small" icon={<DeleteOutlined/>}/></Popconfirm>}
      ]}/></Card>
      <Card className="cert-note" title="Восстановление">
       <Typography.Paragraph>Остановите сервисы, восстановите архив и запустите сервисы снова.</Typography.Paragraph>
       <Typography.Paragraph><Typography.Text code>sudo systemctl stop naiveproxy-manager naiveproxy-caddy</Typography.Text></Typography.Paragraph>
       <Typography.Paragraph><Typography.Text code>sudo -u naiveproxy /opt/naiveproxy/bin/npmgr -db /opt/naiveproxy/data/manager.db restore -file /opt/naiveproxy/data/backups/ИМЯ_АРХИВА.tar.gz</Typography.Text></Typography.Paragraph>
       <Typography.Paragraph><Typography.Text code>sudo systemctl start naiveproxy-caddy naiveproxy-manager</Typography.Text></Typography.Paragraph>
      </Card>
     </div>}
     {active==="tls"&&<div>
      <div className="page-heading"><div><Typography.Title level={3}>TLS и сертификаты</Typography.Title><Typography.Text type="secondary">Централизованное хранилище собственных сертификатов</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>setCertOpen(true)}>Импортировать сертификат</Button></div>
      <Alert type="info" showIcon className="section-alert" message="ACME / Let's Encrypt работает автоматически, если сертификат не назначен вручную."/>
      <Card><Table rowKey="id" columns={certColumns} dataSource={certificates} loading={loading} scroll={{x:900}} pagination={{pageSize:10,showSizeChanger:false}}/></Card>
      <Card className="cert-note" title="Безопасность ключей"><Typography.Paragraph>Приватные ключи хранятся в закрытом каталоге с правами 0600. В API и списке сертификатов содержимое приватного ключа не возвращается.</Typography.Paragraph></Card>
     </div>}
    </Content>
   </Layout>
  </Layout>

  <Modal title="Новый пользователь" open={userOpen} onCancel={()=>setUserOpen(false)} onOk={()=>userForm.submit()} okText="Создать" cancelText="Отмена" destroyOnClose>
   <Form form={userForm} layout="vertical" onFinish={createUser} initialValues={{traffic_limit_bytes:0}}>
    <Form.Item name="username" label="Логин" rules={[{required:true,message:"Введите логин"},{min:3,max:64,message:"От 3 до 64 символов"}]}><Input autoComplete="off" placeholder="например, user01"/></Form.Item>
    <Form.Item name="password" label="Пароль" rules={[{required:true,message:"Введите пароль"},{min:12,message:"Минимум 12 символов"}]}><Input autoComplete="new-password" addonAfter={<Button type="text" size="small" aria-label="Сгенерировать пароль" icon={<ReloadOutlined/>} onClick={()=>userForm.setFieldsValue({password:generatePassword()})}/>} /></Form.Item>
    <Form.Item name="expires_at" label="Действует до (необязательно)" extra="Формат RFC3339, например 2027-01-01T00:00:00Z"><Input placeholder="2027-01-01T00:00:00Z"/></Form.Item>
    <Form.Item name="traffic_limit_bytes" label="Лимит трафика, байт" extra="0 — без ограничения"><InputNumber min={0} style={{width:"100%"}}/></Form.Item>
   </Form>
  </Modal>


  <Modal title={`Ссылки подключения — ${selectedUser?.username||""}`} open={linkOpen} onCancel={()=>{setLinkOpen(false);setProxyLink("");setShadowrocketLink("");setQrCodeDataURL("");setShadowrocketQrCodeDataURL("");setSelectedUser(null);}} footer={null} destroyOnClose>
   <Form layout="vertical">
    <Form.Item label="Домен подключения">
     <Select value={linkDomainID||undefined} options={domains.filter(d=>d.status==="ready").map(d=>({value:d.id,label:d.hostname}))} onChange={value=>void changeLinkDomain(value)} placeholder="Выберите домен"/>
    </Form.Item>
    <Form.Item label="Транспорт NaiveProxy">
     <Select value={linkCarrier} options={(domains.find(d=>d.id===linkDomainID)?.carrier_mode==="both"?[{value:"https",label:"HTTPS / HTTP/2"},{value:"quic",label:"QUIC / HTTP/3"}]:[{value:domains.find(d=>d.id===linkDomainID)?.carrier_mode==="quic"?"quic":"https",label:domains.find(d=>d.id===linkDomainID)?.carrier_mode==="quic"?"QUIC / HTTP/3":"HTTPS / HTTP/2"}])} onChange={value=>void changeLinkCarrier(value)}/>
    </Form.Item>
    <Form.Item label="Ссылка для NaiveProxy" extra="Ссылка содержит данные доступа. Не передавайте её посторонним.">
     <Input value={proxyLink} readOnly placeholder="Формирование ссылки…"/>
    </Form.Item>
    <Button icon={<CopyOutlined/>} block disabled={!proxyLink} onClick={()=>void copyProxyLink(proxyLink)}>Скопировать ссылку NaiveProxy</Button>
    <Divider/>
    <Form.Item label="Ссылка для Shadowrocket" extra="Для Shadowrocket используется HTTPS / HTTP/2.">
     <Input value={shadowrocketLink} readOnly placeholder="Формирование ссылки…"/>
    </Form.Item>
    <Button type="primary" icon={<CopyOutlined/>} block disabled={!shadowrocketLink} onClick={()=>void copyProxyLink(shadowrocketLink)}>Скопировать ссылку Shadowrocket</Button>
    {(proxyLink||shadowrocketLink)&&<Collapse style={{marginTop:16}} items={[
     {key:"link-qr",label:"QR-код NaiveProxy",children:<div style={{display:"flex",justifyContent:"center",padding:"4px 0 8px"}}>{qrCodeDataURL?<img src={qrCodeDataURL} alt="QR-код NaiveProxy" width={240} height={240}/>:<Typography.Text type="secondary">Создание QR-кода…</Typography.Text>}</div>},
     {key:"shadowrocket-qr",label:"QR-код Shadowrocket",children:<div style={{display:"flex",justifyContent:"center",padding:"4px 0 8px"}}>{shadowrocketQrCodeDataURL?<img src={shadowrocketQrCodeDataURL} alt="QR-код Shadowrocket" width={240} height={240}/>:<Typography.Text type="secondary">Создание QR-кода…</Typography.Text>}</div>},
    ]}/>}
   </Form>
  </Modal>


  <Modal title={`Срок действия — ${selectedUser?.username||""}`} open={expiryOpen} onCancel={()=>setExpiryOpen(false)} onOk={()=>expiryForm.submit()} okText="Сохранить" cancelText="Отмена" destroyOnClose>
   <Form form={expiryForm} layout="vertical" onFinish={saveExpiry}>
    <Form.Item name="expires_at" label="Действует до" extra="RFC3339, например 2027-01-01T00:00:00Z. Пустое значение снимает ограничение по сроку.">
     <Input placeholder="2027-01-01T00:00:00Z"/>
    </Form.Item>
   </Form>
  </Modal>

  <Modal title="Подключить локальное приложение" open={upstreamOpen} onCancel={()=>setUpstreamOpen(false)} onOk={()=>upstreamForm.submit()} okText="Опубликовать" cancelText="Отмена" destroyOnClose>
   <Form form={upstreamForm} layout="vertical" onFinish={createUpstream}>
    <Form.Item name="hostname" label="Публичный домен" rules={[{required:true,message:"Введите домен"}]}><Input placeholder="app.example.com"/></Form.Item>
    <Form.Item name="port" label="Локальное HTTP-приложение" rules={[{required:true,message:"Выберите порт"}]}>
     <Select showSearch optionFilterProp="label" placeholder="Выберите обнаруженный порт" options={upstreamCandidates.filter(x=>x.http_status>0).map(x=>({value:x.port,label:x.url+" — HTTP "+x.http_status}))}/>
    </Form.Item>
    <Button icon={<ReloadOutlined/>} onClick={()=>void scanUpstreams()}>Пересканировать локальные порты</Button>
    <Form.Item name="expected_ips" label="Публичные IP сервера" rules={[{required:true,message:"Укажите IP сервера"}]} extra="A/AAAA записи домена должны совпадать с IP сервера. Несовпадение остановит публикацию."><Input.TextArea rows={2} placeholder="203.0.113.10"/></Form.Item>
   </Form>
  </Modal>

  <Modal title="Добавить Self-SNI профиль" open={domainOpen} onCancel={()=>setDomainOpen(false)} onOk={()=>domainForm.submit()} okText="Проверить и добавить" cancelText="Отмена" destroyOnClose>
   <Form form={domainForm} layout="vertical" onFinish={createDomain}>
    <Form.Item name="hostname" label="Домен подключения" rules={[{required:true,message:"Введите домен"}]}><Input placeholder="proxy.example.com"/></Form.Item>
    <Form.Item name="probe_domain" label="Probe / Self-SNI домен" rules={[{required:true,message:"Введите probe-домен"}]}><Input placeholder="gate.example.com"/></Form.Item>
    <Form.Item name="carrier_mode" label="Транспорт подключения" initialValue="https" rules={[{required:true}]} extra="HTTPS использует TCP/443, QUIC — UDP/443. Режим «Оба транспорта» позволяет выбрать протокол при создании ссылки пользователя."><Select options={[{value:"https",label:"HTTPS / HTTP/2 (TCP)"},{value:"quic",label:"QUIC / HTTP/3 (UDP)"},{value:"both",label:"Оба транспорта (HTTPS + QUIC)"}]}/></Form.Item>
    <Form.Item name="expected_ips" label="IP-адреса сервера" rules={[{required:true,message:"Укажите хотя бы один IP"}]} extra="IPv4/IPv6. Можно указать несколько, через запятую или с новой строки."><Input.TextArea rows={3} placeholder="203.0.113.10"/></Form.Item>
   </Form>
  </Modal>

  <Modal title="Импорт TLS сертификата" open={certOpen} onCancel={()=>setCertOpen(false)} onOk={()=>certForm.submit()} okText="Импортировать" cancelText="Отмена" width={680} destroyOnClose>
   <Form form={certForm} layout="vertical" onFinish={importCertificate}>
    <Form.Item name="name" label="Имя сертификата" rules={[{required:true,message:"Введите имя"}]}><Input placeholder="main-certificate"/></Form.Item>
    <Form.Item name="domains" label="Домены SAN" rules={[{required:true,message:"Укажите домены"}]} extra="Список доменов через запятую. Сертификат должен покрывать оба имени профиля."><Input placeholder="proxy.example.com, gate.example.com"/></Form.Item>
    <Form.Item name="certificate_pem" label="Сертификат PEM" rules={[{required:true,message:"Вставьте сертификат"}]}><Input.TextArea rows={5} placeholder="-----BEGIN CERTIFICATE-----"/></Form.Item>
    <Form.Item name="private_key_pem" label="Приватный ключ PEM" rules={[{required:true,message:"Вставьте приватный ключ"}]}><Input.TextArea rows={5} placeholder="-----BEGIN PRIVATE KEY-----"/></Form.Item>
   </Form>
  </Modal>

  <Modal title={`TLS для ${selectedDomain?.hostname||"домена"}`} open={assignOpen} onCancel={()=>setAssignOpen(false)} onOk={()=>assignForm.submit()} okText="Назначить" cancelText="Отмена" destroyOnClose>
   <Form form={assignForm} layout="vertical" onFinish={assignCertificate}>
    <Form.Item name="domain_id" hidden><Input/></Form.Item>
    <Form.Item name="certificate_id" label="Сертификат" rules={[{required:true,message:"Выберите сертификат"}]}><Select options={certificates.map(c=>({value:c.id,label:`${c.name} — ${c.domains.join(", ")}`}))} placeholder="Выберите сертификат" showSearch optionFilterProp="label"/></Form.Item>
   </Form>
  </Modal>

  <Modal title={`Сменить пароль: ${selectedUser?.username||""}`} open={passwordOpen} onCancel={()=>setPasswordOpen(false)} onOk={()=>passwordForm.submit()} okText="Сохранить" cancelText="Отмена" destroyOnClose>
   <Form form={passwordForm} layout="vertical" onFinish={savePassword}><Form.Item name="password" label="Новый пароль" rules={[{required:true},{min:12,message:"Минимум 12 символов"}]}><Input autoComplete="new-password" addonAfter={<Button type="text" size="small" aria-label="Сгенерировать пароль" icon={<ReloadOutlined/>} onClick={()=>passwordForm.setFieldsValue({password:generatePassword()})}/>} /></Form.Item></Form>
  </Modal>

  <Modal title={`Лимит трафика: ${selectedUser?.username||""}`} open={limitOpen} onCancel={()=>setLimitOpen(false)} onOk={()=>limitForm.submit()} okText="Сохранить" cancelText="Отмена" destroyOnClose>
   <Form form={limitForm} layout="vertical" onFinish={saveLimit}><Form.Item name="limit_bytes" label="Лимит в байтах" extra="0 — без ограничения" rules={[{required:true}]}><InputNumber min={0} style={{width:"100%"}}/></Form.Item></Form>
  </Modal>
 </ConfigProvider>;
}
ReactDOM.createRoot(document.getElementById("root")!).render(<React.StrictMode><App/></React.StrictMode>);