import React,{useEffect,useMemo,useState} from "react";
import {Alert,Button,Card,Col,DatePicker,Empty,Row,Select,Space,Statistic,Table,Typography} from "antd";
import {DownloadOutlined,ReloadOutlined} from "@ant-design/icons";
import {$} from "../../shared/api";
import type {PanelUser} from "../../shared/models";
type Point={at:number;up:number;down:number;cpu:number;memory:number;disk:number;rx:number;tx:number;peak:number};
type Summary={username:string;up:number;down:number;peak:number};
type Data={points:Point[];users:Summary[];from:number;to:number;enabled:boolean;retention_days:number};
const bytes=(v:number)=>v>=1073741824?(v/1073741824).toFixed(2)+" ГиБ":v>=1048576?(v/1048576).toFixed(1)+" МиБ":(v/1024).toFixed(1)+" КиБ";
const date=(v:number)=>new Date(v*1000).toLocaleString("ru-RU",{day:"2-digit",month:"2-digit",hour:"2-digit",minute:"2-digit"});
function Graph({points,series,unit,maxValue}:{points:Point[];series:{key:keyof Point;label:string;color:string}[];unit:string;maxValue?:number}){
 const max=maxValue||Math.max(1,...points.flatMap(p=>series.map(s=>p[s.key])));
 if(!points.length)return <Empty description="Данные пока не накоплены"/>;
 const w=760,h=210,pad=40,x=(i:number)=>pad+(w-2*pad)*(points.length===1?.5:i/(points.length-1)),y=(v:number)=>h-pad-Math.max(0,v)/max*(h-2*pad);
 return <><svg className="history-graph" viewBox="0 0 760 210" role="img" aria-label={series.map(s=>s.label).join(", ")}>
 {[0,.25,.5,.75,1].map(t=><g key={t}><line x1={pad} x2={w-pad} y1={y(max*t)} y2={y(max*t)} stroke="#e9edf3"/><text x={pad-6} y={y(max*t)+4} textAnchor="end" fill="#758195" fontSize="10">{(max*t).toFixed(max>10?0:1)}</text></g>)}
 {series.map(s=><g key={s.key}><polyline points={points.map((p,i)=>x(i)+","+y(p[s.key])).join(" ")} fill="none" stroke={s.color} strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round"/>{points.map((p,i)=><circle key={p.at} cx={x(i)} cy={y(p[s.key])} r={points.length>40?2:3} fill={s.color}><title>{date(p.at)}: {p[s.key].toFixed(2)} {unit}</title></circle>)}</g>)}
 <text x={pad} y={h-12} fontSize="11" fill="#758195">{date(points[0].at)}</text><text x={w-pad} y={h-12} textAnchor="end" fontSize="11" fill="#758195">{date(points[points.length-1].at)}</text>
 </svg><Space wrap>{series.map(s=><Typography.Text key={s.key} style={{color:s.color}}>● {s.label}</Typography.Text>)}<Typography.Text type="secondary">{unit}</Typography.Text></Space></>;
}
export default function HistoryPage({users}:{users:PanelUser[]}){
 const [days,setDays]=useState("7"),[user,setUser]=useState(""),[from,setFrom]=useState(""),[to,setTo]=useState(""),[data,setData]=useState<Data>(),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const query=useMemo(()=>{const q=new URLSearchParams({days:days==="custom"?"7":days});if(user)q.set("user",user);if(days==="custom"){if(from)q.set("from",from);if(to)q.set("to",to)}return q.toString()},[days,user,from,to]);
 useEffect(()=>{let alive=true;setBusy(true);setError("");$<Data>("api/history?"+query).then(v=>{if(alive)setData(v)}).catch(e=>{if(alive)setError(e.message)}).finally(()=>{if(alive)setBusy(false)});return()=>{alive=false}},[query]);
 const load=()=>{setBusy(true);$<Data>("api/history?"+query).then(setData).catch(e=>setError(e.message)).finally(()=>setBusy(false))};
 const totals=(data?.points||[]).reduce((a,u)=>({up:a.up+u.up,down:a.down+u.down}),{up:0,down:0});
 const points=data?.points||[],traffic=points.map(p=>({...p,up:p.up/1073741824,down:p.down/1073741824})),network=points.map(p=>({...p,rx:p.rx/1048576,tx:p.tx/1048576}));
 return <><div className="page-heading"><div><Typography.Title level={3}>Расширенная статистика</Typography.Title><Typography.Text type="secondary">История трафика и ресурсов сервера{data? " · хранение "+data.retention_days+" дн.":""}</Typography.Text></div><Space wrap><Button icon={<ReloadOutlined/>} loading={busy} onClick={load}>Обновить</Button><Button icon={<DownloadOutlined/>} href={"api/history?"+query+"&format=csv"}>CSV</Button></Space></div>
 <Card style={{marginBottom:16}}><Space wrap><Select value={days} onChange={setDays} style={{width:190}} options={[{value:"1",label:"24 часа"},{value:"7",label:"7 дней"},{value:"14",label:"14 дней"},{value:"30",label:"30 дней"},{value:"90",label:"90 дней"},{value:"custom",label:"Свой период (UTC)"}]}/>{days==="custom"&&<><DatePicker placeholder="Начало" onChange={v=>setFrom(v?.format("YYYY-MM-DD")||"")}/><DatePicker placeholder="Конец" onChange={v=>setTo(v?.format("YYYY-MM-DD")||"")}/></>}<Select showSearch value={user} onChange={setUser} style={{minWidth:200}} options={[{value:"",label:"Все пользователи"},...Array.from(new Set([...users.map(u=>u.username),...(data?.users||[]).map(u=>u.username)])).map(u=>({value:u,label:u}))]}/></Space></Card>
 {error&&<Alert type="error" showIcon message={error} style={{marginBottom:16}}/>}
 {data&&<Alert type="info" showIcon message={data.enabled?"Сбор включён. Трафик учитывается по приросту счётчиков.":"Сбор истории выключен. Ранее накопленные данные доступны до истечения срока хранения."} description={<Button type="link" href="#settings" style={{padding:0}}>Настройки статистики</Button>} style={{marginBottom:16}}/>}
 <Row gutter={[16,16]}><Col xs={24} md={8}><Card loading={busy}><Statistic title="Получено" value={bytes(totals.down)}/></Card></Col><Col xs={24} md={8}><Card loading={busy}><Statistic title="Отправлено" value={bytes(totals.up)}/></Card></Col><Col xs={24} md={8}><Card loading={busy}><Statistic title="Всего" value={bytes(totals.up+totals.down)}/></Card></Col>
 <Col xs={24} xl={12}><Card title="Трафик прокси" loading={busy}><Graph points={traffic} unit="ГиБ" series={[{key:"down",label:"Получено",color:"#1677ff"},{key:"up",label:"Отправлено",color:"#722ed1"}]}/></Card></Col>
 <Col xs={24} xl={12}><Card title="Загрузка ресурсов сервера" loading={busy}><Graph points={points} unit="%" maxValue={100} series={[{key:"cpu",label:"ЦП",color:"#1677ff"},{key:"memory",label:"Память",color:"#722ed1"},{key:"disk",label:"Диск",color:"#13a8a8"}]}/></Card></Col>
 <Col xs={24} xl={12}><Card title="Сетевая активность сервера" loading={busy}><Graph points={network} unit="МиБ/с" series={[{key:"rx",label:"Входящий",color:"#1677ff"},{key:"tx",label:"Исходящий",color:"#722ed1"}]}/></Card></Col>
 <Col xs={24} xl={12}><Card title="Пиковое количество TCP-соединений сервера" loading={busy}><Graph points={points} unit="соединений" series={[{key:"peak",label:"TCP",color:"#1677ff"}]}/></Card></Col></Row>
 <Card title="Потребление по пользователям" style={{marginTop:16}}><Table rowKey="username" loading={busy} dataSource={data?.users||[]} columns={[{title:"Пользователь",dataIndex:"username"},{title:"Получено",dataIndex:"down",render:(v:number)=>bytes(v),sorter:(a,b)=>a.down-b.down},{title:"Отправлено",dataIndex:"up",render:(v:number)=>bytes(v),sorter:(a,b)=>a.up-b.up},{title:"Всего",render:(_,u)=>bytes(u.up+u.down),sorter:(a,b)=>a.up+a.down-b.up-b.down},{title:"Пик сессий",dataIndex:"peak"}]} scroll={{x:650}}/></Card></>;
}