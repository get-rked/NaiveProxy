import React,{useEffect,useRef,useState} from "react";
import {Alert,Button,Card,Empty,Popconfirm,Space,Tag,Typography,message} from "antd";
import {DeleteOutlined} from "@ant-design/icons";
import {$,post} from "../../shared/api";
type Notice={key:string;title:string;detail:string;level:string;at:number;read:boolean;active:boolean};
export default function NotificationsPage({onRead}:{onRead:()=>void}){
 const [items,setItems]=useState<Notice[]>([]),[busy,setBusy]=useState<"read"|"clear"|null>(null),[error,setError]=useState("");
 const [loading,setLoading]=useState(true);
 const generation=useRef(0),mutation=useRef(false);
 const load=async()=>{
  if(mutation.current)return;
  const id=++generation.current;setLoading(true);
  try{const v=await $<{items:Notice[]}>("api/notifications");if(id===generation.current){setItems(v.items);setError("")}}
  catch(e){if(id===generation.current)setError(e instanceof Error?e.message:"Ошибка загрузки")}
  finally{if(id===generation.current)setLoading(false)}
 };
 useEffect(()=>{void load();const t=window.setInterval(()=>void load(),30000);return()=>{window.clearInterval(t);generation.current++}},[]);
 const mutate=async(action:"read"|"clear",key?:string)=>{
  if(mutation.current)return;
  mutation.current=true;generation.current++;setLoading(false);setBusy(action);
  try{
   if(action==="clear"){await post("api/notifications/clear",{});setItems([]);message.success("Уведомления очищены")}
   else{await post("api/notifications/read",{key});setItems(previous=>previous.map(n=>key==="all"||n.key===key?{...n,read:true}:n))}
   setError("");onRead();
  }catch(e){message.error(e instanceof Error?e.message:"Ошибка")}
  finally{mutation.current=false;setBusy(null);await load()}
 };
 const read=(key:string)=>mutate("read",key);
 return <><div className="page-heading"><div><Typography.Title level={3}>Уведомления</Typography.Title><Typography.Text type="secondary">События сервера, лимиты пользователей и обновления. Только внутри панели.</Typography.Text></div><Space wrap><Button loading={loading} disabled={!!busy} onClick={()=>void load()}>Обновить</Button><Button loading={busy==="read"} disabled={!!busy||loading||!items.some(n=>!n.read)} onClick={()=>void read("all")}>Прочитать все</Button><Popconfirm title="Очистить все уведомления?" description="Уведомления будут удалены. Новые события продолжат появляться." okText="Очистить" cancelText="Отмена" okButtonProps={{danger:true}} disabled={!!busy||loading||!items.length} onConfirm={()=>mutate("clear")}><Button danger icon={<DeleteOutlined/>} loading={busy==="clear"} disabled={!!busy||loading||!items.length}>Очистить</Button></Popconfirm></Space></div>
 {error&&<Alert type="warning" showIcon message={error} style={{marginBottom:16}}/>}
 {!items.length?<Card><Empty description="Нет уведомлений"/></Card>:<div className="notice-list">{items.map(n=><Card key={n.key} size="small"><div className="notice-row"><div><Space wrap><Typography.Text strong>{n.title}</Typography.Text><Tag color={n.level==="error"?"red":n.level==="warning"?"orange":"blue"}>{n.level==="error"?"Ошибка":n.level==="warning"?"Внимание":"Информация"}</Tag>{!n.active&&<Tag>Завершено</Tag>}{!n.read&&<Tag color="blue">Новое</Tag>}</Space><Typography.Paragraph style={{marginTop:8,marginBottom:4}}>{n.detail}</Typography.Paragraph><Typography.Text type="secondary">{new Date(n.at*1000).toLocaleString("ru-RU")}</Typography.Text></div>{!n.read&&<Button size="small" disabled={!!busy} onClick={()=>void read(n.key)}>Прочитано</Button>}</div></Card>)}</div>}</>;
}