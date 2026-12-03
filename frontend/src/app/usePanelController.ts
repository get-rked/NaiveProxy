import {useCallback,useEffect,useState} from "react";
import {message} from "antd";
import {$,del,post,put} from "../shared/api";
import {waitForOperation} from "../shared/operations";
import type {AccountUpdate,AcceptedOperation,Bundle,Conn,ConnectionDiagnostics,ConnectionUpdate,Status,UserMutation,UsersResponse,ConnectionsResponse} from "../shared/models";

export function usePanelController(){
 const [status,setStatus]=useState<Status>();
 const [users,setUsers]=useState<string[]>([]);
 const [connections,setConnections]=useState<Conn[]>([]);
 const [loading,setLoading]=useState(false);
 const [diagnostic,setDiagnostic]=useState<ConnectionDiagnostics>();
 const [toast,holder]=message.useMessage();

 const refresh=useCallback(async()=>{
  setLoading(true);
  try{
   const [nextStatus,userResult,connectionResult]=await Promise.all([
    $<Status>("api/v1/status"),$<UsersResponse>("api/v1/users"),$<ConnectionsResponse>("api/v1/connections")
   ]);
   setStatus(nextStatus);
   setUsers(userResult.users||[]);
   setConnections(connectionResult.connections||[]);
  }catch(error){
   toast.error(error instanceof Error?error.message:"Не удалось обновить данные");
  }finally{setLoading(false)}
 },[toast]);

 useEffect(()=>{void refresh()},[refresh]);

 const mutateUser=useCallback(async({action,payload}:UserMutation)=>{
  try{
   let accepted:AcceptedOperation;
   if(action==="create"){
    accepted=await post<AcceptedOperation,UserMutation["payload"]>("api/v1/users",payload);
   }else if(action==="rotate"){
    accepted=await put<AcceptedOperation,{password:string}>("api/v1/users/"+encodeURIComponent(payload.username)+"/password",{password:payload.password});
   }else{
    accepted=await del<AcceptedOperation>("api/v1/users/"+encodeURIComponent(payload.username));
   }
   await waitForOperation(accepted.operation_id);
   toast.success("Изменения применены");
   await refresh();
  }catch(error){toast.error(error instanceof Error?error.message:"Операция не выполнена");throw error}
 },[refresh,toast]);

 const loadUserLinks=useCallback(async(username:string):Promise<Bundle>=>{
  return await $("api/v1/users/"+encodeURIComponent(username)+"/clients");
 },[]);

 const checkTLS=useCallback(async()=>{
  try{setDiagnostic(await $("api/v1/connections/primary/tls"))}
  catch(error){toast.error(error instanceof Error?error.message:"Проверка не выполнена")}
 },[toast]);

 const updateConnection=useCallback(async(values:ConnectionUpdate)=>{
  try{
   const accepted=await put<AcceptedOperation,ConnectionUpdate>("api/v1/connections/primary",values);
   await waitForOperation(accepted.operation_id);
   toast.success("Подключение обновлено");
   await refresh();
   await checkTLS();
  }catch(error){toast.error(error instanceof Error?error.message:"Ошибка изменения подключения")}
 },[refresh,checkTLS,toast]);

 const saveAccount=useCallback(async(values:AccountUpdate)=>{
  try{
   await post("api/v1/account",values);
   sessionStorage.removeItem("np-csrf-token");
   message.success("Данные обновлены. Войдите заново.");
   location.replace("login");
  }catch(error){message.error(error instanceof Error?error.message:"Не удалось обновить учётные данные")}
 },[]);

 const logout=useCallback(async()=>{
  try{await post("api/v1/session/logout",{})}catch{}
  sessionStorage.removeItem("np-csrf-token");
  location.replace("login");
 },[]);

 return {status,users,connections,loading,diagnostic,holder,refresh,mutateUser,loadUserLinks,checkTLS,updateConnection,saveAccount,logout};
}
