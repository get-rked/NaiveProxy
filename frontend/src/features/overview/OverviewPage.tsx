import React,{useEffect,useState} from "react";
import {Button,Card,Col,Row,Space,Spin,Typography} from "antd";
import {ReloadOutlined,DashboardOutlined,DatabaseOutlined,SwapOutlined,HddOutlined,ArrowUpOutlined,ArrowDownOutlined,EyeInvisibleOutlined,EyeOutlined,GlobalOutlined,ClockCircleOutlined,ApiOutlined} from "@ant-design/icons";
import {$} from "../../shared/api";
import type {SystemMetrics,Status} from "../../shared/models";

type Props={status?:Status;users:string[];connections:unknown[];onRefresh:()=>void};
type Sample={cpu:number;rx:number;tx:number;tcp:number;udp:number;memory:number;swap:number;disk:number};
const empty:Sample={cpu:0,rx:0,tx:0,tcp:0,udp:0,memory:0,swap:0,disk:0};
const bytes=(value:number)=>{if(!Number.isFinite(value)||value<=0)return "0 B";const units=["B","KB","MB","GB","TB"];let n=value,i=0;while(n>=1024&&i<units.length-1){n/=1024;i++}return n.toFixed(i===0?0:2)+" "+units[i]};
const rate=(value:number)=>bytes(value)+"/s";
const percent=(used:number,total:number)=>total>0?Math.min(100,used/total*100):0;
const duration=(seconds:number)=>{const days=Math.floor(seconds/86400),hours=Math.floor(seconds%86400/3600),minutes=Math.floor(seconds%3600/60);return (days?days+"д ":"")+(hours?hours+"ч ":"")+minutes+"м"};
function Spark({values,secondary}:{values:number[];secondary?:number[]}) {
 const width=600,height=92,pad=3,all=[...values,...(secondary||[])],max=Math.max(1,...all),min=Math.min(0,...all);
 const path=(data:number[])=>data.map((v,i)=>{const x=pad+i*(width-2*pad)/Math.max(1,data.length-1),y=height-pad-(v-min)/(max-min||1)*(height-2*pad);return (i?"L":"M")+x.toFixed(1)+" "+y.toFixed(1)}).join(" ");
 return <svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" className="overview-chart"><path d={path(values)} fill="none" stroke="#8b7654" strokeWidth="2.1" vectorEffect="non-scaling-stroke"/>{secondary&&<path d={path(secondary)} fill="none" stroke="#aaa79d" strokeWidth="2.1" vectorEffect="non-scaling-stroke"/>}<path d={`M0 ${height-1} H${width}`} stroke="#dedbd2" strokeDasharray="3 5"/></svg>;
}
function MetricCard({title,value,unit,detail,average,peak,icon,history}:{title:string;value:string;unit:string;detail:string;average:string;peak:string;icon:React.ReactNode;history:number[]}) {
 return <Card className="monitor-card" bordered><div className="monitor-label">{icon}<span>{title}</span></div><div className="monitor-value">{value}<small>{unit}</small></div><div className="monitor-detail">{detail}</div><div className="monitor-meta"><span>СРЕДНЕЕ {average}</span><span>ПИК {peak}</span></div><Spark values={history}/></Card>;
}
export default function OverviewPage({status,onRefresh}:Props){
 const [metrics,setMetrics]=useState<SystemMetrics>(),[history,setHistory]=useState<Sample[]>([]),[loading,setLoading]=useState(true),[showIP,setShowIP]=useState(false);
 useEffect(()=>{let alive=true;const load=async()=>{try{const next=await $<SystemMetrics>("api/system/metrics");if(!alive)return;setMetrics(next);setHistory(prev=>[...prev,{cpu:next.cpu_percent,rx:next.rx_bytes_per_second,tx:next.tx_bytes_per_second,tcp:next.tcp_connections,udp:next.udp_connections,memory:percent(next.memory_used,next.memory_total),swap:percent(next.swap_used,next.swap_total),disk:percent(next.disk_used,next.disk_total)}].slice(-48))}catch{}finally{if(alive)setLoading(false)}};void load();const timer=window.setInterval(()=>void load(),3000);return()=>{alive=false;window.clearInterval(timer)}},[]);
 const samples=history.length?history:[empty];
 const avg=(key:"cpu"|"rx"|"tx"|"tcp"|"udp"|"memory"|"swap"|"disk")=>samples.reduce((sum,item)=>sum+item[key],0)/samples.length;
 const peak=(key:"cpu"|"rx"|"tx"|"tcp"|"udp")=>Math.max(...samples.map(item=>item[key]));
 const cpu=samples.map(x=>x.cpu),memoryHistory=samples.map(x=>x.memory),swapHistory=samples.map(x=>x.swap),diskHistory=samples.map(x=>x.disk),rx=samples.map(x=>x.rx),tx=samples.map(x=>x.tx),tcp=samples.map(x=>x.tcp),udp=samples.map(x=>x.udp);
 const totalConnections=(metrics?.tcp_connections||0)+(metrics?.udp_connections||0);
 const memoryPct=percent(metrics?.memory_used||0,metrics?.memory_total||0),swapPct=percent(metrics?.swap_used||0,metrics?.swap_total||0),diskPct=percent(metrics?.disk_used||0,metrics?.disk_total||0);
 const ip=metrics?.server_ip||"Не определён";
 return <><div className="page-heading"><div><Typography.Title level={3}>Обзор системы</Typography.Title><Typography.Text type="secondary">Мониторинг ресурсов и сетевой активности сервера в реальном времени</Typography.Text></div><Space><Typography.Text type="secondary" className="monitor-live"><span/> LIVE · 3 СЕК</Typography.Text><Button icon={<ReloadOutlined/>} onClick={()=>{onRefresh();void $<SystemMetrics>("api/system/metrics").then(setMetrics).catch(()=>undefined)}}>Обновить</Button></Space></div>
 {loading&&!metrics?<div className="monitor-loading"><Spin/></div>:<>
 <Row gutter={[12,12]}>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ЦП" value={(metrics?.cpu_percent||0).toFixed(1)} unit="%" detail="Общая загрузка процессора" average={avg("cpu").toFixed(1)+"%"} peak={peak("cpu").toFixed(1)+"%"} icon={<DashboardOutlined/>} history={cpu}/></Col>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ПАМЯТЬ" value={memoryPct.toFixed(1)} unit="%" detail={bytes(metrics?.memory_used||0)+" / "+bytes(metrics?.memory_total||0)} average={avg("memory").toFixed(1)+"%"} peak={Math.max(...memoryHistory).toFixed(1)+"%"} icon={<DatabaseOutlined/>} history={memoryHistory}/></Col>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ПОДКАЧКА" value={swapPct.toFixed(1)} unit="%" detail={bytes(metrics?.swap_used||0)+" / "+bytes(metrics?.swap_total||0)} average={avg("swap").toFixed(1)+"%"} peak={Math.max(...swapHistory).toFixed(1)+"%"} icon={<SwapOutlined/>} history={swapHistory}/></Col>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ДИСК" value={diskPct.toFixed(1)} unit="%" detail={bytes(metrics?.disk_used||0)+" / "+bytes(metrics?.disk_total||0)} average={avg("disk").toFixed(1)+"%"} peak={Math.max(...diskHistory).toFixed(1)+"%"} icon={<HddOutlined/>} history={diskHistory}/></Col>
 </Row>
 <Row gutter={[12,12]} className="overview-row">
 <Col xs={24} xl={16}><Card className="monitor-panel" bordered><div className="monitor-panel-head"><div><div className="monitor-label">ОБЩАЯ СКОРОСТЬ ПЕРЕДАЧИ ТРАФИКА</div><div className="monitor-subtitle">Суммарный сетевой трафик всех интерфейсов · обновление каждые 3 секунды</div></div><Space size={18}><span className="monitor-legend"><ArrowUpOutlined/> Загрузка <b>{rate(metrics?.rx_bytes_per_second||0)}</b></span><span className="monitor-legend muted"><ArrowDownOutlined/> Скачивание <b>{rate(metrics?.tx_bytes_per_second||0)}</b></span></Space></div><div className="monitor-network-chart"><Spark values={rx} secondary={tx}/></div><div className="monitor-stats"><div><span>ВХОДЯЩИЙ ТРАФИК · СКОРОСТЬ</span><b>{rate(avg("rx"))}</b></div><div><span>ИСХОДЯЩИЙ ТРАФИК · СКОРОСТЬ</span><b>{rate(avg("tx"))}</b></div><div><span>СРЕДНЯЯ СКОРОСТЬ</span><b>↓ {rate(avg("rx"))} / ↑ {rate(avg("tx"))}</b></div></div></Card></Col>
 <Col xs={24} xl={8}><Card className="monitor-panel monitor-connections" bordered><div className="monitor-label">КОЛИЧЕСТВО СОЕДИНЕНИЙ</div><div className="monitor-connection-total">{totalConnections} <small>открытых TCP/UDP сокетов</small></div><div className="monitor-protocols"><span>━ TCP <b>{metrics?.tcp_connections||0}</b></span><span>━ UDP <b>{metrics?.udp_connections||0}</b></span></div><div className="monitor-connection-chart"><Spark values={tcp} secondary={udp}/></div></Card></Col>
 </Row>
 <Card className="monitor-footer" bordered><div className="monitor-footer-section"><div className="monitor-label"><ClockCircleOutlined/> ВРЕМЯ РАБОТЫ</div><div className="monitor-footer-values"><div><small>СИСТЕМА</small><b>{duration(metrics?.uptime_seconds||0)}</b></div></div></div><div className="monitor-footer-section"><div className="monitor-label"><ApiOutlined/> ПАНЕЛЬ</div><div className="monitor-footer-values"><div><small>ПАМЯТЬ ПРОЦЕССА</small><b>{bytes(metrics?.panel_memory||0)}</b></div><div><small>ПОТОКИ</small><b>{metrics?.panel_goroutines??0}</b></div><div><small>СЛУЖБА</small><b className={status?.service==="active"?"monitor-ok":"monitor-warn"}>{status?.service||"unknown"}</b></div></div></div><div className="monitor-footer-section monitor-ip"><div className="monitor-label"><GlobalOutlined/> IP-АДРЕС СЕРВЕРА <Button type="text" size="small" icon={showIP?<EyeInvisibleOutlined/>:<EyeOutlined/>} onClick={()=>setShowIP(v=>!v)}/></div><b>{showIP?ip:"••• ••• ••• •••"}</b></div></Card>
 <div className="monitor-updated">Последний замер: {metrics?.sampled_at?new Date(metrics.sampled_at).toLocaleTimeString("ru-RU"):"—"}</div>
 </>}
 </>;
}
