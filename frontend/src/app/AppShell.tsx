import React,{useEffect,useState} from "react";
import {Button,ConfigProvider,Layout,Menu,Space,Tag,Typography} from "antd";
import {AppstoreOutlined,TeamOutlined,CloudServerOutlined,SettingOutlined,ReloadOutlined,LogoutOutlined,ApiOutlined} from "@ant-design/icons";
import type {Bundle,Conn,Status,UserMutation,ConnectionUpdate,AccountUpdate,ConnectionDiagnostics} from "../shared/models";
import OverviewPage from "../features/overview/OverviewPage";
import ConnectionsPage from "../features/connections/ConnectionsPage";
import SettingsPage from "../features/settings/SettingsPage";
import UsersPage from "../features/users/UsersPage";

const {Header,Sider,Content}=Layout;
type Props={
 status?:Status;users:string[];connections:Conn[];loading:boolean;diagnostic?:ConnectionDiagnostics;holder:React.ReactNode;
 onRefresh:()=>void;onMutateUser:(mutation:UserMutation)=>Promise<void>;
 onLoadUserLinks:(username:string)=>Promise<Bundle>;onCheckTLS:()=>Promise<void>;
 onUpdateConnection:(values:ConnectionUpdate)=>Promise<void>;onSaveAccount:(values:AccountUpdate)=>void;onLogout:()=>void;
};
const navigation=[
 {key:"overview",icon:<AppstoreOutlined/>,label:"Обзор"},
 {key:"users",icon:<TeamOutlined/>,label:"Пользователи"},
 {key:"connections",icon:<CloudServerOutlined/>,label:"Подключения"},
 {key:"settings",icon:<SettingOutlined/>,label:"Настройки"}
];
export default function AppShell(props:Props){
 const [active,setActive]=useState(location.hash.slice(1)||"overview");
 useEffect(()=>{
  const onHashChange=()=>setActive(location.hash.slice(1)||"overview");
  window.addEventListener("hashchange",onHashChange);
  return()=>window.removeEventListener("hashchange",onHashChange);
 },[]);
 const current=navigation.find(item=>item.key===active)?.label||"Обзор";
 const domain=props.status?.domain||"Домен не настроен";
 return <ConfigProvider theme={{token:{colorPrimary:"#4169e1",colorInfo:"#4169e1",colorSuccess:"#16866b",colorWarning:"#c28a31",colorError:"#c45252",borderRadius:12,fontSize:14,colorText:"#182230",colorTextSecondary:"#748094",colorBgLayout:"#f3f6fa",controlHeight:40},components:{Layout:{bodyBg:"#f3f6fa",siderBg:"#111d31",headerBg:"#ffffff"},Menu:{darkItemBg:"#111d31",darkSubMenuItemBg:"#111d31",darkItemSelectedBg:"#243956",darkItemSelectedColor:"#ffffff",darkItemColor:"#aab6c8",itemHeight:46,itemBorderRadius:10},Card:{borderRadiusLG:16},Button:{borderRadius:10}}}}>
  {props.holder}
  <Layout className="shell">
   <Sider className="app-sider" width={238} theme="dark" breakpoint="lg" collapsedWidth="0">
    <div className="brand"><span className="brand-icon"><ApiOutlined/></span><span className="brand-copy">NaiveProxy<small>CONTROL CENTER</small></span></div>
    <div className="sider-caption">УПРАВЛЕНИЕ</div>
    <Menu className="main-menu" theme="dark" mode="inline" selectedKeys={[active]} items={navigation} onClick={({key})=>{setActive(key);location.hash=key}}/>
    <div className="sider-bottom"><span className="status-pulse"/><div><b>Панель активна</b><small>Защищённое соединение</small></div></div>
   </Sider>
   <Layout className="workspace">
    <Header className="topbar">
     <div className="topbar-context"><span className="eyebrow">NAIVEPROXY / MANAGER</span><Typography.Text strong>{current}</Typography.Text></div>
     <Space size={12} className="topbar-actions"><Tag className="domain-chip" bordered={false}>{domain}</Tag><Button aria-label="Обновить данные" icon={<ReloadOutlined/>} onClick={props.onRefresh} loading={props.loading}>Обновить</Button><Button aria-label="Выйти из панели" icon={<LogoutOutlined/>} onClick={props.onLogout}>Выйти</Button></Space>
    </Header>
    <Content className="content">
     <div className="content-inner">
      {active==="overview"&&<OverviewPage status={props.status} users={props.users} diagnostic={props.diagnostic} onCheckTLS={props.onCheckTLS} onRefresh={props.onRefresh}/>}
      {active==="users"&&<UsersPage users={props.users} loading={props.loading} onMutate={props.onMutateUser} onLoadLinks={props.onLoadUserLinks}/>}
      {active==="connections"&&<ConnectionsPage status={props.status} connections={props.connections} diagnostic={props.diagnostic} onCheckTLS={props.onCheckTLS} onUpdateConnection={props.onUpdateConnection}/>}
      {active==="settings"&&<SettingsPage onSave={props.onSaveAccount}/>}
     </div>
    </Content>
   </Layout>
  </Layout>
 </ConfigProvider>;
}
