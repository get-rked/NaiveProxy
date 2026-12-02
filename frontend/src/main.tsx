import React,{useEffect,useState} from "react";
import ReactDOM from "react-dom/client";
import {Button,ConfigProvider,Layout,Menu,Space,Tag,Typography,message} from "antd";
import {AppstoreOutlined,TeamOutlined,CloudServerOutlined,SettingOutlined,ReloadOutlined,LogoutOutlined,ApiOutlined} from "@ant-design/icons";
import "antd/dist/reset.css";import "./style.css";
import {$,post} from "./shared/api";
import {waitForOperation} from "./shared/operations";
import type {Status,Conn,Bundle} from "./shared/models";
import Login from "./features/auth/Login";
import OverviewPage from "./features/overview/OverviewPage";
import ConnectionsPage from "./features/connections/ConnectionsPage";
import SettingsPage from "./features/settings/SettingsPage";
import UsersPage from "./features/users/UsersPage";
const {Header,Sider,Content}=Layout;
function App(){
 const [authorized,setAuthorized]=useState(false),[active,setActive]=useState(location.hash.slice(1)||"overview"),[status,setStatus]=useState<Status>(),[users,setUsers]=useState<string[]>([]),[connections,setConnections]=useState<Conn[]>([]),[loading,setLoading]=useState(false),[diagnostic,setDiagnostic]=useState<any>();
 const [toast,holder]=message.useMessage();
 async function refresh(){setLoading(true);try{const [s,u,c]=await Promise.all([$("api/status"),$("api/users"),$("api/connections")]);setStatus(s);setUsers(u.users||[]);setConnections(c.connections||[])}catch(error){toast.error(error instanceof Error?error.message:"Не удалось обновить данные")}finally{setLoading(false)}}
 useEffect(()=>{setAuthorized(true);void refresh()},[]);
 useEffect(()=>{const onHashChange=()=>setActive(location.hash.slice(1)||"overview");window.addEventListener("hashchange",onHashChange);return()=>window.removeEventListener("hashchange",onHashChange)},[]);
 async function mutateUser(action:string,payload:unknown){try{const accepted=await post("api/users/"+action,payload);await waitForOperation(accepted.operation_id);toast.success("Изменения применены");await refresh()}catch(error){toast.error(error instanceof Error?error.message:"Операция не выполнена");throw error}}
 async function loadUserLinks(username:string):Promise<Bundle>{return await $("api/users/"+encodeURIComponent(username)+"/clients")}
 async function checkTLS(){try{setDiagnostic(await $("api/connection/diagnostics"))}catch(error){toast.error(error instanceof Error?error.message:"Проверка не выполнена")}}
 async function updateConnection(values:unknown){try{const accepted=await post("api/connection/update",values);await waitForOperation(accepted.operation_id);toast.success("Подключение обновлено");await refresh();await checkTLS()}catch(error){toast.error(error instanceof Error?error.message:"Ошибка изменения подключения")}}
 async function saveAccount(values:unknown){try{await post("api/account",values);sessionStorage.removeItem("np-csrf-token");message.success("Данные обновлены. Войдите заново.");location.replace("login")}catch(error){message.error(error instanceof Error?error.message:"Не удалось обновить учётные данные")}}
 async function logout(){try{await post("api/logout",{})}catch{}sessionStorage.removeItem("np-csrf-token");location.replace("login")}
 const navigation=[{key:"overview",icon:<AppstoreOutlined/>,label:"Обзор"},{key:"users",icon:<TeamOutlined/>,label:"Пользователи"},{key:"connections",icon:<CloudServerOutlined/>,label:"Домены и соединения"},{key:"settings",icon:<SettingOutlined/>,label:"Настройки"}];
 if(!authorized)return <Login/>;const current=navigation.find(item=>item.key===active)?.label||"Обзор";
 return <ConfigProvider theme={{token:{colorPrimary:"#1677ff",borderRadius:7,fontSize:13,colorBgLayout:"#f5f7fa"},components:{Layout:{bodyBg:"#f5f7fa",siderBg:"#fff",headerBg:"#fff"},Menu:{itemSelectedBg:"#e6f4ff",itemSelectedColor:"#1677ff",itemHeight:40}}}}>{holder}<Layout className="shell"><Sider width={208} theme="light" breakpoint="lg" collapsedWidth="0"><div className="brand"><span className="brand-icon"><ApiOutlined/></span><span>NaiveProxy<small style={{display:"block"}}>MANAGER</small></span></div><Menu mode="inline" selectedKeys={[active]} items={navigation} onClick={({key})=>{setActive(key);location.hash=key}}/><div className="sider-bottom"><Tag color="success">API подключено</Tag><span>Администрирование</span></div></Sider><Layout><Header className="topbar"><Typography.Text strong>{current}</Typography.Text><Space><Button icon={<ReloadOutlined/>} onClick={()=>void refresh()} loading={loading}>Обновить</Button><Button icon={<LogoutOutlined/>} onClick={()=>void logout()}>Выйти</Button></Space></Header><Content className="content">{active==="overview"&&<OverviewPage status={status} users={users} diagnostic={diagnostic} onCheckTLS={()=>void checkTLS()} onRefresh={()=>void refresh()}/ >}{active==="users"&&<UsersPage users={users} loading={loading} onMutate={mutateUser} onLoadLinks={loadUserLinks}/ >}{active==="connections"&&<ConnectionsPage status={status} connections={connections} diagnostic={diagnostic} onCheckTLS={()=>void checkTLS()} onUpdateConnection={updateConnection}/ >}{active==="settings"&&<SettingsPage onSave={saveAccount}/>}</Content></Layout></Layout></ConfigProvider>;
}
ReactDOM.createRoot(document.getElementById("root")!).render(location.pathname.endsWith("/login")?<Login/>:<App/>);
