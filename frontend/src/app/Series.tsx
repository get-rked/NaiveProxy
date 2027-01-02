import React,{useState,useRef} from "react";
import {Button,Select,Space,Table,message} from "antd";
import {$} from "../shared/api";
type Sample=[number,number,number];
const fmt=(n:number)=>(n/1024**3).toFixed(3)+" ГиБ";
export default function Series({users,exits}:{users:string[];exits:string[]}){
 const [rows,set]=useState<Sample[]>([]),[query,choose]=useState(""),[busy,lock]=useState(false);
 const seq=useRef(0);
 async function load(value:string){
  const n=++seq.current;
  choose(value);lock(true);set([]);
  try{
   const data=await $<Sample[]>("api/automation/series?"+value);
   if(seq.current===n)set(data);
  }catch{message.error("Не удалось загрузить статистику")}finally{if(seq.current===n)lock(false)}
 }
 const peak=Math.max(1,...rows.flatMap(r=>r.slice(1)));
 const points=(column:number)=>rows.map((r,i)=>(6+688*i/Math.max(1,rows.length-1))+","+(170-160*r[column]/peak)).join(" ");
 return <>
  <p>Почасовые значения счётчиков за неделю. Падение графика возможно при сбросе квоты или перезапуске прокси. Включите сбор данных в разделе «Система → Статистика».</p>
  <Space wrap>
   <Select showSearch optionFilterProp="label" placeholder="Пользователь или выход" value={query||undefined} style={{width:270}} onChange={load}
    options={[...users.map(v=>({label:"Пользователь · "+v,value:"kind=user&name="+encodeURIComponent(v)})),...exits.filter(n=>n!=="block").map(v=>({label:"Выход · "+v,value:"kind=exit&name="+encodeURIComponent(v)}))]}/>
   <Button loading={busy} disabled={!query} onClick={()=>void load(query)}>Обновить</Button>
  </Space>
  {rows.length>1&&<div>
   <p><span style={{color:"#478cf6"}}>Отправлено</span> · <span style={{color:"#24ae83"}}>Получено</span> · максимум {fmt(peak)}</p>
   <svg role="img" aria-label="Счётчики по часам" viewBox="0 0 700 180" style={{width:"100%",maxHeight:280}}>
    {[10,50,90,130,170].map(y=><path key={y} stroke="currentColor" opacity={0.14} d={"M6 "+y+" H694"}/>)}
    {[1,2].map(n=><polyline key={n} points={points(n)} stroke={n===1?"#478cf6":"#24ae83"} strokeWidth={3} fill="none" strokeLinejoin="round"/>)}
   </svg>
  </div>}
  {query&&<Table<Sample> loading={busy} rowKey={v=>String(v[0])} dataSource={[...rows].reverse()} columns={[
   {title:"Час",render:(_,v)=>new Date(v[0]*1000).toLocaleString()},
   {title:"Отправлено",render:(_,v)=>fmt(v[1])},{title:"Получено",render:(_,v)=>fmt(v[2])}]}/>}
 </>;
}
