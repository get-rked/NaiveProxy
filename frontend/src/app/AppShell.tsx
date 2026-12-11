import React,{useEffect,useState} from "react";
import {Button,ConfigProvider,Layout,Menu,Space,Tag,Typography,theme} from "antd";
import {ApiOutlined,AppstoreOutlined,TeamOutlined,GlobalOutlined,DatabaseOutlined,LogoutOutlined,ToolOutlined,LockOutlined} from "@ant-design/icons";
import type {Bundle,Conn,Status,UserMutation,ConnectionUpdate,AccountUpdate,ConnectionDiagnostics,PanelUser} from "../shared/models";
import OverviewPage from "../features/overview/OverviewPage";
import ConnectionsPage from "../features/connections/ConnectionsPage";
import SettingsPage from "../features/settings/SettingsPage";
import UsersPage from "../features/users/UsersPage";
import BackupsPage from "../features/backups/BackupsPage";
import DiagnosticsPage from "../features/diagnostics/DiagnosticsPage";
import DecoySitesPage from "../features/connections/DecoySitesPage";
import ACLPage from "../features/connections/ACLPage";
import RoutingPage from "../features/routing/RoutingPage";
const {Header,Sider,Content}=Layout;
type Props={status?:Status;users:PanelUser[];connections:Conn[];loading:boolean;diagnostic?:ConnectionDiagnostics;holder:React.ReactNode;onRefresh:()=>void;onMutateUser:(mutation:UserMutation)=>Promise<void>;onLoadUserLinks:(username:string)=>Promise<Bundle>;onLoadUserSubscription:(username:string)=>Promise<string>;onCheckTLS:()=>void;onUpdateConnection:(values:ConnectionUpdate)=>void;onSaveAccount:(values:AccountUpdate)=>void;onLogout:()=>void};
const navigation=[
 {key:"overview",icon:<AppstoreOutlined/>,label:"Обзор"},
 {key:"users",icon:<TeamOutlined/>,label:"Пользователи"},
 {key:"domain-group",icon:<GlobalOutlined/>,label:"Домены и Self-SNI",children:[{key:"connections",label:"Подключения"},{key:"decoys",label:"Decoy-сайты"},{key:"acl",icon:<LockOutlined/>,label:"ACL"}]},
 {key:"routing",icon:<GlobalOutlined/>,label:"Маршрутизация"},
 {key:"backups",icon:<DatabaseOutlined/>,label:"Резервные копии"},
 {key:"diagnostics",icon:<ToolOutlined/>,label:"Диагностика и аудит"}
];
export default function AppShell(props:Props){
 const [active,setActive]=useState(location.hash.slice(1)||"overview");
 useEffect(()=>{const onHashChange=()=>setActive(location.hash.slice(1)||"overview");window.addEventListener("hashchange",onHashChange);return()=>window.removeEventListener("hashchange",onHashChange)},[]);
 const current=navigation.flatMap((item:any)=>[item,...(item.children||[])]).find(item=>item.key===active)?.label||"Обзор";
 return <ConfigProvider csp={{nonce:document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content||""}} theme={{algorithm:theme.defaultAlgorithm}}>
 {props.holder}<Layout className="shell"><Sider theme="light" breakpoint="lg" collapsedWidth="0"><div className="brand"><span className="brand-icon"><ApiOutlined/></span><span>NaiveProxy<br/><small>MANAGER</small></span></div><Menu mode="inline" selectedKeys={[active]} defaultOpenKeys={["domain-group"]} items={navigation} onClick={({key})=>{setActive(key);location.hash=key}}/><div className="sider-bottom"><Tag color="success">API подключено</Tag><span>Администрирование</span></div></Sider><Layout><Header className="topbar"><Typography.Text strong>{current}</Typography.Text><Space><Button icon={<LogoutOutlined/>} onClick={props.onLogout}>Выйти</Button></Space></Header><Content className="content">
 {active==="overview"&&<OverviewPage status={props.status} users={props.users.map(user=>user.username)} connections={props.connections} onRefresh={props.onRefresh}/>}
 {active==="users"&&<UsersPage users={props.users} loading={props.loading} onMutate={props.onMutateUser} onLoadLinks={props.onLoadUserLinks} onLoadSubscription={props.onLoadUserSubscription}/>}
 {active==="connections"&&<ConnectionsPage status={props.status} connections={props.connections} diagnostic={props.diagnostic} onCheckTLS={props.onCheckTLS} onUpdateConnection={props.onUpdateConnection}/>}
 {active==="decoys"&&<DecoySitesPage connections={props.connections}/>}
 {active==="acl"&&<ACLPage/>}
 {active==="routing"&&<RoutingPage/>}
 {active==="backups"&&<BackupsPage/>}
 {active==="diagnostics"&&<DiagnosticsPage diagnostic={props.diagnostic} onCheckTLS={props.onCheckTLS}/> }
 {active==="settings"&&<SettingsPage onSave={props.onSaveAccount}/>}
 </Content></Layout></Layout></ConfigProvider>;
}
