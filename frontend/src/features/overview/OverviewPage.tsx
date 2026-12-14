import React,{useEffect,useId,useState} from "react";
import {boundedSparkPath,metricMax,metricY} from "./sparkline";
import {Button,Card,Space,Spin,Typography} from "antd";
import {ReloadOutlined,DashboardOutlined,DatabaseOutlined,SwapOutlined,HddOutlined,ArrowUpOutlined,ArrowDownOutlined,GlobalOutlined,ClockCircleOutlined,ApiOutlined} from "@ant-design/icons";
import {$} from "../../shared/api";
import type {SystemMetrics,SystemMetricSample,Status} from "../../shared/models";

type Props={status?:Status;users:string[];connections:unknown[];onRefresh:()=>void};
type MetricKey="cpu_percent"|"rx_bytes_per_second"|"tx_bytes_per_second"|"tcp_connections"|"udp_connections"|"memory_percent"|"swap_percent"|"disk_percent";
const bytes=(value:number)=>{if(!Number.isFinite(value)||value<=0)return "0 B";const units=["B","KB","MB","GB","TB"];let n=value,i=0;while(n>=1024&&i<units.length-1){n/=1024;i++}return n.toFixed(i===0?0:2)+" "+units[i]};
const rate=(value:number)=>bytes(value)+"/s";
const percent=(used:number,total:number)=>total>0?Math.min(100,used/total*100):0;
const duration=(seconds:number)=>{const days=Math.floor(seconds/86400),hours=Math.floor(seconds%86400/3600),minutes=Math.floor(seconds%3600/60);return (days?days+"д ":"")+(hours?hours+"ч ":"")+minutes+"м"};
const formatMetric=(value:number,key:MetricKey)=>key.endsWith("percent")?value.toFixed(1)+"%":key.includes("bytes_per_second")?rate(value):Math.round(value).toLocaleString("ru-RU");
function Spark({points,primary,secondary}:{points:SystemMetricSample[];primary:MetricKey;secondary?:MetricKey}) {
 const [hover,setHover]=useState<{index:number;x:number;y:number}|null>(null);
 const width=600,height=92,pad=3;
 const clipId=useId();
 const all=points.flatMap(p=>secondary?[p[primary],p[secondary]]:[p[primary]]);
 const max=metricMax(all);
 const y=(value:number)=>metricY(value,max,height,pad);
 const path=(key:MetricKey)=>boundedSparkPath(points.map((p,i)=>({
  x:pad+i*(width-2*pad)/Math.max(1,points.length-1),y:y(p[key])
 })));
 const move=(event:React.MouseEvent<SVGSVGElement>)=>{if(!points.length)return;const rect=event.currentTarget.getBoundingClientRect(),x=Math.max(0,Math.min(rect.width,event.clientX-rect.left)),y=Math.max(0,Math.min(rect.height,event.clientY-rect.top));const index=Math.max(0,Math.min(points.length-1,Math.round(x/Math.max(1,rect.width)*(points.length-1))));setHover({index,x:x/Math.max(1,rect.width)*100,y:y/Math.max(1,rect.height)*100})};
 const selected=hover?points[hover.index]:undefined;
 return <div className="overview-chart-wrap"><svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" className="overview-chart" onMouseMove={move} onMouseLeave={()=>setHover(null)}><defs><clipPath id={clipId}><rect x="0" y="0" width={width} height={height-1}/></clipPath></defs><g clipPath={`url(#${clipId})`}><path d={path(primary)} fill="none" stroke="var(--atlas-accent)" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke"/>{secondary&&<path d={path(secondary)} fill="none" stroke="var(--atlas-secondary)" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke"/>}</g><path d={`M0 ${height-1} H${width}`} stroke="var(--atlas-line)" strokeDasharray="3 5"/>{selected&&<><line x1={hover!.x/100*width} x2={hover!.x/100*width} y1="0" y2={height} stroke="var(--atlas-secondary)" strokeDasharray="3 3"/><circle cx={pad+hover!.index*(width-2*pad)/Math.max(1,points.length-1)} cy={y(selected[primary])} r="3.5" fill="var(--atlas-accent)"/></>}</svg>{selected&&hover&&<div className="overview-chart-tooltip" style={{left:`${Math.max(2,Math.min(98,hover.x))}%`,top:`${Math.max(2,Math.min(82,hover.y))}%`}}><b>{new Date(selected.sampled_at).toLocaleTimeString("ru-RU")}</b><span>{formatMetric(selected[primary],primary)}</span>{secondary&&<span>{formatMetric(selected[secondary],secondary)}</span>}</div>}</div>;
}
function MetricCard({title,value,unit,detail,average,peak,icon,points,keyName}:{title:string;value:string;unit:string;detail:string;average:string;peak:string;icon:React.ReactNode;points:SystemMetricSample[];keyName:MetricKey}) {
 return <Card className="monitor-card" bordered><div className="monitor-label">{icon}<span>{title}</span></div><div className="monitor-value">{value}<small>{unit}</small></div><div className="monitor-detail">{detail}</div><div className="atlas-meter" role="meter" aria-label={title} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.max(0,Math.min(100,Number(value)||0))}><span style={{width:Math.max(0,Math.min(100,Number(value)||0))+"%"}}/></div><div className="monitor-meta"><span>СРЕДНЕЕ {average}</span><span>ПИК {peak}</span></div><Spark points={points} primary={keyName}/></Card>;
}
export default function OverviewPage({status,onRefresh}:Props){
 const [metrics,setMetrics]=useState<SystemMetrics>(),[loading,setLoading]=useState(true);
 useEffect(()=>{let alive=true;const load=async()=>{try{const next=await $<SystemMetrics>("api/system/metrics");if(alive)setMetrics(next)}catch{}finally{if(alive)setLoading(false)}};void load();const timer=window.setInterval(()=>void load(),3000);return()=>{alive=false;window.clearInterval(timer)}},[]);
 const points=metrics?.history||[];
 const chartPoints=points.length?points:[{sampled_at:new Date().toISOString(),cpu_percent:0,rx_bytes_per_second:0,tx_bytes_per_second:0,tcp_connections:0,udp_connections:0,memory_percent:0,swap_percent:0,disk_percent:0}];
 const avg=(key:MetricKey)=>points.length?points.reduce((sum,item)=>sum+item[key],0)/points.length:0;
 const peak=(key:MetricKey)=>points.length?Math.max(...points.map(item=>item[key])):0;
 const memoryPct=percent(metrics?.memory_used||0,metrics?.memory_total||0),swapPct=percent(metrics?.swap_used||0,metrics?.swap_total||0),diskPct=percent(metrics?.disk_used||0,metrics?.disk_total||0);
 const totalConnections=(metrics?.tcp_connections||0)+(metrics?.udp_connections||0);
 const ip=metrics?.server_ip||"Не определён";
 return <><div className="page-heading"><div><Typography.Title level={3}>Обзор системы</Typography.Title><Typography.Text type="secondary">Мониторинг ресурсов и сетевой активности сервера в реальном времени</Typography.Text></div><Space><Typography.Text type="secondary" className="monitor-live"><span/> LIVE · 3 СЕК</Typography.Text><Button icon={<ReloadOutlined/>} onClick={()=>{onRefresh();void $<SystemMetrics>("api/system/metrics").then(setMetrics).catch(()=>undefined)}}>Обновить</Button></Space></div>
 {loading&&!metrics?<div className="monitor-loading"><Spin/></div>:<>
 <div className={"atlas-service "+(status?.service==="active"?"is-active":"")}><div><strong>{status?.service==="active"?"Служба прокси работает":status?.service?"Состояние службы: "+status.service:"Состояние службы неизвестно"}</strong><small>NaiveProxy Manager</small></div><span>Последний замер: {metrics?.sampled_at?new Date(metrics.sampled_at).toLocaleTimeString("ru-RU"):"—"}</span><Button onClick={()=>{location.hash="diagnostics"}}>Диагностика →</Button></div>
 <div className="atlas-dashboard"><div className="atlas-metrics">
 <div className="atlas-metric"><MetricCard title="ЦП" value={(metrics?.cpu_percent||0).toFixed(1)} unit="%" detail="Общая загрузка процессора" average={avg("cpu_percent").toFixed(1)+"%"} peak={peak("cpu_percent").toFixed(1)+"%"} icon={<DashboardOutlined/>} points={chartPoints} keyName="cpu_percent"/></div>
 <div className="atlas-metric"><MetricCard title="ПАМЯТЬ" value={memoryPct.toFixed(1)} unit="%" detail={bytes(metrics?.memory_used||0)+" / "+bytes(metrics?.memory_total||0)} average={avg("memory_percent").toFixed(1)+"%"} peak={peak("memory_percent").toFixed(1)+"%"} icon={<DatabaseOutlined/>} points={chartPoints} keyName="memory_percent"/></div>
 <div className="atlas-metric"><MetricCard title="ПОДКАЧКА" value={swapPct.toFixed(1)} unit="%" detail={bytes(metrics?.swap_used||0)+" / "+bytes(metrics?.swap_total||0)} average={avg("swap_percent").toFixed(1)+"%"} peak={peak("swap_percent").toFixed(1)+"%"} icon={<SwapOutlined/>} points={chartPoints} keyName="swap_percent"/></div>
 <div className="atlas-metric"><MetricCard title="ДИСК" value={diskPct.toFixed(1)} unit="%" detail={bytes(metrics?.disk_used||0)+" / "+bytes(metrics?.disk_total||0)} average={avg("disk_percent").toFixed(1)+"%"} peak={peak("disk_percent").toFixed(1)+"%"} icon={<HddOutlined/>} points={chartPoints} keyName="disk_percent"/></div>
 </div>
 <div className="atlas-traffic"><Card className="monitor-panel" bordered><div className="monitor-panel-head"><div><div className="monitor-label">Сетевой трафик</div><div className="monitor-subtitle">Суммарный сетевой трафик всех интерфейсов · история за последние 5 минут</div></div><Space size={18}><span className="monitor-legend"><ArrowUpOutlined/> Входящий <b>{rate(metrics?.rx_bytes_per_second||0)}</b></span><span className="monitor-legend muted"><ArrowDownOutlined/> Исходящий <b>{rate(metrics?.tx_bytes_per_second||0)}</b></span></Space></div><div className="monitor-network-chart"><Spark points={chartPoints} primary="rx_bytes_per_second" secondary="tx_bytes_per_second"/></div><div className="monitor-stats"><div><span>СРЕДНИЙ ВХОДЯЩИЙ</span><b>{rate(avg("rx_bytes_per_second"))}</b></div><div><span>СРЕДНИЙ ИСХОДЯЩИЙ</span><b>{rate(avg("tx_bytes_per_second"))}</b></div><div><span>СРЕДНЯЯ СКОРОСТЬ</span><b>↓ {rate(avg("rx_bytes_per_second"))} / ↑ {rate(avg("tx_bytes_per_second"))}</b></div></div></Card></div>
 <div className="atlas-connections"><Card className="monitor-panel monitor-connections" bordered><div className="monitor-label">Соединения</div><div className="monitor-connection-total">{totalConnections} <small>открытых TCP/UDP сокетов</small></div><div className="monitor-protocols"><span>━ TCP <b>{metrics?.tcp_connections||0}</b></span><span>━ UDP <b>{metrics?.udp_connections||0}</b></span></div><div className="monitor-connection-chart"><Spark points={chartPoints} primary="tcp_connections" secondary="udp_connections"/></div></Card></div>
 </div>
 <Card className="monitor-footer" bordered><div className="monitor-footer-section"><div className="monitor-label"><ClockCircleOutlined/> ВРЕМЯ РАБОТЫ</div><div className="monitor-footer-values"><div><small>СИСТЕМА</small><b>{duration(metrics?.uptime_seconds||0)}</b></div></div></div><div className="monitor-footer-section"><div className="monitor-label"><ApiOutlined/> ПАНЕЛЬ</div><div className="monitor-footer-values"><div><small>ПАМЯТЬ ПРОЦЕССА</small><b>{bytes(metrics?.panel_memory||0)}</b></div><div><small>ПОТОКИ</small><b>{metrics?.panel_goroutines??0}</b></div><div><small>СЛУЖБА</small><b className={status?.service==="active"?"monitor-ok":"monitor-warn"}>{status?.service||"unknown"}</b></div></div></div><div className="monitor-footer-section monitor-ip"><div className="monitor-label"><GlobalOutlined/> IP-АДРЕС СЕРВЕРА</div><b className="monitor-ip-address">{ip}</b></div></Card>
 <div className="monitor-updated">Последний замер: {metrics?.sampled_at?new Date(metrics.sampled_at).toLocaleTimeString("ru-RU"):"—"} · храним последние 5 минут</div>
 </>}
 </>;
}
