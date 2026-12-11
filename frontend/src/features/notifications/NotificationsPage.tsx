import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Empty,Space,Tag,Typography,message} from "antd";
import {$,post} from "../../shared/api";
type Notice={key:string;title:string;detail:string;level:string;at:number;read:boolean;active:boolean};
export default function NotificationsPage({onRead}:{onRead:()=>void}){
 const [items,setItems]=useState<Notice[]>([]),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const load=async()=>{try{const v=await $<{items:Notice[]}>("api/notifications");setItems(v.items);setError("")}catch(e){setError(e instanceof Error?e.message:"Ошибка загрузки")}};
 useEffect(()=>{void load();const t=window.setInterval(()=>void load(),30000);return()=>window.clearInterval(t)},[]);
 const read=async(key:string)=>{setBusy(true);try{await post("api/notifications/read",{key});await load();onRead()}catch(e){message.error(e instanceof Error?e.message:"Ошибка")}finally{setBusy(false)}};
 return <><div className="page-heading"><div><Typography.Title level={3}>Уведомления</Typography.Title><Typography.Text type="secondary">События сервера, лимиты пользователей и обновления. Только внутри панели.</Typography.Text></div><Space><Button onClick={()=>void load()}>Обновить</Button><Button loading={busy} onClick={()=>void read("all")}>Прочитать все</Button></Space></div>
 {error&&<Alert type="warning" showIcon message={error} style={{marginBottom:16}}/>}
 {!items.length?<Card><Empty description="Нет уведомлений"/></Card>:<div className="notice-list">{items.map(n=><Card key={n.key} size="small"><div className="notice-row"><div><Space wrap><Typography.Text strong>{n.title}</Typography.Text><Tag color={n.level==="error"?"red":n.level==="warning"?"orange":"blue"}>{n.level==="error"?"Ошибка":n.level==="warning"?"Внимание":"Информация"}</Tag>{!n.active&&<Tag>Завершено</Tag>}{!n.read&&<Tag color="blue">Новое</Tag>}</Space><Typography.Paragraph style={{marginTop:8,marginBottom:4}}>{n.detail}</Typography.Paragraph><Typography.Text type="secondary">{new Date(n.at*1000).toLocaleString("ru-RU")}</Typography.Text></div>{!n.read&&<Button size="small" disabled={busy} onClick={()=>void read(n.key)}>Прочитано</Button>}</div></Card>)}</div>}</>;
}