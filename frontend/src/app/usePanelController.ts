import {useCallback,useEffect,useState} from "react";
import {message,Modal} from "antd";
import {$,post} from "../shared/api";
import {waitForOperation} from "../shared/operations";
import type {AccountUpdate,AcceptedOperation,Bundle,Conn,ConnectionDiagnostics,ConnectionUpdate,Status,UserMutation,UsersResponse,ConnectionsResponse,PanelUser} from "../shared/models";

export function usePanelController(){
 const [status,setStatus]=useState<Status>();
 const [users,setUsers]=useState<PanelUser[]>([]);
 const [connections,setConnections]=useState<Conn[]>([]);
 const [loading,setLoading]=useState(false);
 const [diagnostic,setDiagnostic]=useState<ConnectionDiagnostics>();
 const [toast,holder]=message.useMessage();

 const refresh=useCallback(async()=>{
  setLoading(true);
  try{
   const [nextStatus,userResult,connectionResult]=await Promise.all([
    $<Status>("api/status"),$<UsersResponse>("api/users"),$<ConnectionsResponse>("api/connections")
   ]);
   setStatus(nextStatus);
   setUsers(userResult.users||[]);
   setConnections(connectionResult.connections||[]);
  }catch(error){
   toast.error(error instanceof Error?error.message:"Не удалось обновить данные");
  }finally{setLoading(false)}
 },[toast]);

 useEffect(()=>{void refresh()},[refresh]);
 useEffect(()=>{
  const timer=window.setInterval(()=>{
   $<UsersResponse>("api/users").then(result=>setUsers(result.users||[])).catch(()=>undefined);
  },5000);
  return ()=>window.clearInterval(timer);
 },[]);

 const mutateUser=useCallback(async({action,payload}:UserMutation)=>{
  try{
   if(action==="update"){
    await post("api/users/update",payload);
    toast.success("Настройки пользователя сохранены");
    await refresh();
    return;
   }
   const accepted=await post<AcceptedOperation,UserMutation["payload"]>("api/users/"+action,payload);
   await waitForOperation(accepted.operation_id);
   toast.success("Изменения применены");
   await refresh();
  }catch(error){toast.error(error instanceof Error?error.message:"Операция не выполнена");throw error}
 },[refresh,toast]);

 const loadUserLinks=useCallback(async(username:string):Promise<Bundle>=>{
  return await $("api/users/"+encodeURIComponent(username)+"/clients");
 },[]);

 const loadUserSubscription=useCallback(async(username:string):Promise<string>=>{
  const result=await $<{url:string}>("api/users/"+encodeURIComponent(username)+"/subscription");
  return window.location.origin+result.url;
 },[]);

 const checkTLS=useCallback(async()=>{
  try{setDiagnostic(await $("api/connection/diagnostics"))}
  catch(error){toast.error(error instanceof Error?error.message:"Проверка не выполнена")}
 },[toast]);

 const updateConnection=useCallback(async(values:ConnectionUpdate)=>{
  try{
   const accepted=await post<AcceptedOperation,ConnectionUpdate>("api/connection/update",values);
   if (values.listen_port !== (status?.listen_port || connections[0]?.port || 443)) {
    const next = new URL(window.location.href);
    next.port = String(values.listen_port);
    let disconnected = false;
    await waitForOperation(accepted.operation_id, () => { disconnected = true; });
    Modal.info({
     title: disconnected ? "Старый порт перестал отвечать" : "Порт изменён",
     content: "Новый адрес панели — " + next.origin + ". После перехода проверьте подключение и замените ссылки подписок. Если новый адрес недоступен, проверьте прежний адрес и журнал Manager Bridge.",
     okText: "Открыть панель",
     closable: true,
     onOk: () => window.location.assign(next.href),
    });
    return;
   }
   await waitForOperation(accepted.operation_id);
   toast.success("Подключение обновлено");
   await refresh();
   await checkTLS();
  }catch(error){toast.error(error instanceof Error?error.message:"Ошибка изменения подключения")}
 },[refresh,checkTLS,toast,status,connections]);

 const saveAccount=useCallback(async(values:AccountUpdate)=>{
  try{
   const {kind,...payload}=values;
   await post("api/account/"+kind,payload);
   sessionStorage.removeItem("np-csrf-token");
   message.success(values.kind==="username"?"Логин изменён. Войдите заново.":"Пароль изменён. Войдите заново.");
   location.replace("login");
  }catch(error){message.error(error instanceof Error?error.message:"Не удалось обновить учётные данные")}
 },[]);

 const logout=useCallback(async()=>{
  try{await post("api/logout",{})}catch{}
  sessionStorage.removeItem("np-csrf-token");
  location.replace("login");
 },[]);

 return {status,users,connections,loading,diagnostic,holder,refresh,mutateUser,loadUserLinks,loadUserSubscription,checkTLS,updateConnection,saveAccount,logout};
}
