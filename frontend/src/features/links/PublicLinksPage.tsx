import React,{useEffect,useState} from "react";
import {Button,Card,Space,Table,Typography,message} from "antd";
import {CopyOutlined} from "@ant-design/icons";
import type {Bundle} from "../../shared/models";
type Props={users:string[];onLoadLinks:(username:string)=>Promise<Bundle>};
export default function PublicLinksPage({users,onLoadLinks}:Props){
 const [links,setLinks]=useState<Record<string,Bundle>>({});
 useEffect(()=>{let alive=true;Promise.all(users.map(async u=>{try{const b=await onLoadLinks(u);if(alive)setLinks(p=>({...p,[u]:b}))}catch{}}));return()=>{alive=false}},[users,onLoadLinks]);
 const copy=async(v:string)=>{try{await navigator.clipboard.writeText(v);message.success("Скопировано")}catch{message.error("Не удалось скопировать")}};
 return <><div className="page-heading"><div><Typography.Title level={3}>Публичные приложения</Typography.Title><Typography.Text type="secondary">Ссылки подключения пользователей</Typography.Text></div></div><Card><Table rowKey="username" dataSource={users.map(username=>({username,...links[username]}))} columns={[{title:"Пользователь",dataIndex:"username"},{title:"NaiveProxy",render:(_,r:any)=><Space><Typography.Text ellipsis style={{maxWidth:360}}>{r.naive_link||"Загрузка…"}</Typography.Text>{r.naive_link&&<Button size="small" icon={<CopyOutlined/>} onClick={()=>void copy(r.naive_link)}/>}</Space>},{title:"Shadowrocket",render:(_,r:any)=><Space><Typography.Text ellipsis style={{maxWidth:360}}>{r.shadowrocket_link||"Загрузка…"}</Typography.Text>{r.shadowrocket_link&&<Button size="small" icon={<CopyOutlined/>} onClick={()=>void copy(r.shadowrocket_link)}/>}</Space>}]} locale={{emptyText:"Публичных ссылок пока нет"}}/></Card></>;
}
