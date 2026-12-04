import React,{useEffect,useState} from "react";
import {Button,ConfigProvider,Layout,Menu,Space,Tag,Typography} from "antd";
import {AppstoreOutlined,TeamOutlined,GlobalOutlined,LinkOutlined,SafetyCertificateOutlined,DatabaseOutlined,ReloadOutlined,LogoutOutlined,ApiOutlined} from "@ant-design/icons";
import type {Bundle,Conn,Status,UserMutation,ConnectionUpdate,AccountUpdate,ConnectionDiagnostics} from "../shared/models";
import OverviewPage from "../features/overview/OverviewPage";
import ConnectionsPage from "../features/connections/ConnectionsPage";
import SettingsPage from "../features/settings/SettingsPage";
import UsersPage from "../features/users/UsersPage";
import PublicLinksPage from "../features/links/PublicLinksPage";
import TLSPage from "../features/tls/TLSPage";
import BackupsPage from "../features/backups/BackupsPage";
const {Header,Sider,Content}=Layout;
type Props={status?:Status;users:string[];connections:Conn[];loading:boolean;diagnostic?:ConnectionDiagnostics;holder:React.ReactNode;onRefresh:()=>void;onMutateUser:(mutation:UserMutation)=>Promise<void>;onLoadUserLinks:(username:string)=>Promise<Bundle>;onCheckTLS:()=>void;onUpdateConnection:(values:ConnectionUpdate)=>void;onSaveAccount:(values:AccountUpdate)=>void;onLogout:()=>void};
const navigation=[
 {key:"overview",icon:<AppstoreOutlined/>,label:"Обзор"},
 {key:"users",icon:<TeamOutlined/>,label:"Пользователи"},
 {key:"connections",icon:<GlobalOutlined/>,label:"Домены и Self-SNI"},
 {key:"links",icon:<LinkOutlined/>,label:"Публичные приложения"},
 {key:"tls",icon:<SafetyCertificateOutlined/>,label:"TLS и сертификаты"},
 {key:"backups",icon:<DatabaseOutlined/>,label:"Резервные копии"}
];
export default function AppShell(props:Props){
 const [active,setActive]=useState(location.hash.slice(1)||"overview");
 useEffect(()=>{const onHashChange=()=>setActive(location.hash.slice(1)||"overview");window.addEventListener("hashchange",onHashChange);return()=>window.removeEventListener("hashchange",onHashChange)},[]);
 const current=navigation.find(item=>item.key===active)?.label||"Обзор";
 return <ConfigProvider csp={{nonce:document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content||""}} theme={{token:{colorPrimary:"#1677ff",borderRadius:7,fontSize:13,colorBgLayout:"#f5f7fa"},components:{Layout:{bodyBg:"#f5f7fa",siderBg:"#fff",headerBg:"#fff"},Menu:{itemSelectedBg:"#e6f4ff",itemSelectedColor:"#1677ff",itemHeight:40}}}}>
 {props.holder}<Layout className="shell"><Sider width={200} theme="light" breakpoint="lg" collapsedWidth="0"><div className="brand"><span className="brand-icon"><ApiOutlined/></span><span>NaiveProxy<small>MANAGER</small></span></div><Menu mode="inline" selectedKeys={[active]} items={navigation} onClick={({key})=>{setActive(key);location.hash=key}}/><div className="sider-bottom"><Tag color="success">API подключено</Tag><span>Администрирование</span></div></Sider><Layout><Header className="topbar"><Typography.Text strong>{current}</Typography.Text><Space><Button icon={<ReloadOutlined/>} onClick={props.onRefresh} loading={props.loading}>Обновить</Button><Button icon={<LogoutOutlined/>} onClick={props.onLogout}>Выйти</Button></Space></Header><Content className="content">
 {active==="overview"&&<OverviewPage status={props.status} users={props.users} connections={props.connections} diagnostic={props.diagnostic} onCheckTLS={props.onCheckTLS} onRefresh={props.onRefresh}/>}
 {active==="users"&&<UsersPage users={props.users} loading={props.loading} onMutate={props.onMutateUser} onLoadLinks={props.onLoadUserLinks}/>}
 {active==="connections"&&<ConnectionsPage status={props.status} connections={props.connections} diagnostic={props.diagnostic} onCheckTLS={props.onCheckTLS} onUpdateConnection={props.onUpdateConnection}/>}
 {active==="links"&&<PublicLinksPage users={props.users} onLoadLinks={props.onLoadUserLinks}/>}
 {active==="tls"&&<TLSPage diagnostic={props.diagnostic} onCheckTLS={props.onCheckTLS}/>}
 {active==="backups"&&<BackupsPage/>}
 {active==="settings"&&<SettingsPage onSave={props.onSaveAccount}/>}
 </Content></Layout></Layout></ConfigProvider>;
}
