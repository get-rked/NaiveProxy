import React,{useEffect,useState} from "react";
import {Button,Card,Col,Row,Space,Spin,Typography} from "antd";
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
 const all=points.flatMap(p=>secondary?[p[primary],p[secondary]]:[p[primary]]);
 const max=Math.max(1,...all),min=Math.min(0,...all);
 const path=(key:MetricKey)=>{
  const coords=points.map((p,i)=>({x:pad+i*(width-2*pad)/Math.max(1,points.length-1),y:height-pad-(p[key]-min)/(max-min||1)*(height-2*pad)}));
  if(coords.length<3)return coords.map((point,i)=>(i?"L":"M")+point.x.toFixed(1)+" "+point.y.toFixed(1)).join(" ");
  let d="M"+coords[0].x.toFixed(1)+" "+coords[0].y.toFixed(1);
  for(let i=0;i<coords.length-1;i++){
   const p0=coords[Math.max(0,i-1)],p1=coords[i],p2=coords[i+1],p3=coords[Math.min(coords.length-1,i+2)];
   const c1x=p1.x+(p2.x-p0.x)/6,c1y=p1.y+(p2.y-p0.y)/6;
   const c2x=p2.x-(p3.x-p1.x)/6,c2y=p2.y-(p3.y-p1.y)/6;
   d+=" C"+c1x.toFixed(1)+" "+c1y.toFixed(1)+" "+c2x.toFixed(1)+" "+c2y.toFixed(1)+" "+p2.x.toFixed(1)+" "+p2.y.toFixed(1);
  }
  return d;
 };
 const move=(event:React.MouseEvent<SVGSVGElement>)=>{if(!points.length)return;const rect=event.currentTarget.getBoundingClientRect(),x=Math.max(0,Math.min(rect.width,event.clientX-rect.left)),y=Math.max(0,Math.min(rect.height,event.clientY-rect.top));const index=Math.max(0,Math.min(points.length-1,Math.round(x/Math.max(1,rect.width)*(points.length-1))));setHover({index,x:x/Math.max(1,rect.width)*100,y:y/Math.max(1,rect.height)*100})};
 const selected=hover?points[hover.index]:undefined;
 return <div className="overview-chart-wrap"><svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" className="overview-chart" onMouseMove={move} onMouseLeave={()=>setHover(null)}><path d={path(primary)} fill="none" stroke="#1677ff" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke"/>{secondary&&<path d={path(secondary)} fill="none" stroke="#98a2b3" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke"/>}<path d={`M0 ${height-1} H${width}`} stroke="#e8edf3" strokeDasharray="3 5"/>{selected&&<><line x1={hover!.x/100*width} x2={hover!.x/100*width} y1="0" y2={height} stroke="#98a2b3" strokeDasharray="3 3"/><circle cx={hover!.x/100*width} cy={height-pad-(selected[primary]-min)/(max-min||1)*(height-2*pad)} r="3.5" fill="#1677ff"/></>}</svg>{selected&&hover&&<div className="overview-chart-tooltip" style={{left:`${Math.max(2,Math.min(98,hover.x))}%`,top:`${Math.max(2,Math.min(82,hover.y))}%`}}><b>{new Date(selected.sampled_at).toLocaleTimeString("ru-RU")}</b><span>{formatMetric(selected[primary],primary)}</span>{secondary&&<span>{formatMetric(selected[secondary],secondary)}</span>}</div>}</div>;
}
function MetricCard({title,value,unit,detail,average,peak,icon,points,keyName}:{title:string;value:string;unit:string;detail:string;average:string;peak:string;icon:React.ReactNode;points:SystemMetricSample[];keyName:MetricKey}) {
 return <Card className="monitor-card" bordered><div className="monitor-label">{icon}<span>{title}</span></div><div className="monitor-value">{value}<small>{unit}</small></div><div className="monitor-detail">{detail}</div><div className="monitor-meta"><span>СРЕДНЕЕ {average}</span><span>ПИК {peak}</span></div><Spark points={points} primary={keyName}/></Card>;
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
 <Row gutter={[12,12]}>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ЦП" value={(metrics?.cpu_percent||0).toFixed(1)} unit="%" detail="Общая загрузка процессора" average={avg("cpu_percent").toFixed(1)+"%"} peak={peak("cpu_percent").toFixed(1)+"%"} icon={<DashboardOutlined/>} points={chartPoints} keyName="cpu_percent"/></Col>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ПАМЯТЬ" value={memoryPct.toFixed(1)} unit="%" detail={bytes(metrics?.memory_used||0)+" / "+bytes(metrics?.memory_total||0)} average={avg("memory_percent").toFixed(1)+"%"} peak={peak("memory_percent").toFixed(1)+"%"} icon={<DatabaseOutlined/>} points={chartPoints} keyName="memory_percent"/></Col>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ПОДКАЧКА" value={swapPct.toFixed(1)} unit="%" detail={bytes(metrics?.swap_used||0)+" / "+bytes(metrics?.swap_total||0)} average={avg("swap_percent").toFixed(1)+"%"} peak={peak("swap_percent").toFixed(1)+"%"} icon={<SwapOutlined/>} points={chartPoints} keyName="swap_percent"/></Col>
 <Col xs={24} sm={12} xl={6}><MetricCard title="ДИСК" value={diskPct.toFixed(1)} unit="%" detail={bytes(metrics?.disk_used||0)+" / "+bytes(metrics?.disk_total||0)} average={avg("disk_percent").toFixed(1)+"%"} peak={peak("disk_percent").toFixed(1)+"%"} icon={<HddOutlined/>} points={chartPoints} keyName="disk_percent"/></Col>
 </Row>
 <Row gutter={[12,12]} className="overview-row">
 <Col xs={24} xl={16}><Card className="monitor-panel" bordered><div className="monitor-panel-head"><div><div className="monitor-label">ОБЩАЯ СКОРОСТЬ ПЕРЕДАЧИ ТРАФИКА</div><div className="monitor-subtitle">Суммарный сетевой трафик всех интерфейсов · история за последние 5 минут</div></div><Space size={18}><span className="monitor-legend"><ArrowUpOutlined/> Входящий <b>{rate(metrics?.rx_bytes_per_second||0)}</b></span><span className="monitor-legend muted"><ArrowDownOutlined/> Исходящий <b>{rate(metrics?.tx_bytes_per_second||0)}</b></span></Space></div><div className="monitor-network-chart"><Spark points={chartPoints} primary="rx_bytes_per_second" secondary="tx_bytes_per_second"/></div><div className="monitor-stats"><div><span>СРЕДНИЙ ВХОДЯЩИЙ</span><b>{rate(avg("rx_bytes_per_second"))}</b></div><div><span>СРЕДНИЙ ИСХОДЯЩИЙ</span><b>{rate(avg("tx_bytes_per_second"))}</b></div><div><span>СРЕДНЯЯ СКОРОСТЬ</span><b>↓ {rate(avg("rx_bytes_per_second"))} / ↑ {rate(avg("tx_bytes_per_second"))}</b></div></div></Card></Col>
 <Col xs={24} xl={8}><Card className="monitor-panel monitor-connections" bordered><div className="monitor-label">КОЛИЧЕСТВО СОЕДИНЕНИЙ</div><div className="monitor-connection-total">{totalConnections} <small>открытых TCP/UDP сокетов</small></div><div className="monitor-protocols"><span>━ TCP <b>{metrics?.tcp_connections||0}</b></span><span>━ UDP <b>{metrics?.udp_connections||0}</b></span></div><div className="monitor-connection-chart"><Spark points={chartPoints} primary="tcp_connections" secondary="udp_connections"/></div></Card></Col>
 </Row>
 <Card className="monitor-footer" bordered><div className="monitor-footer-section"><div className="monitor-label"><ClockCircleOutlined/> ВРЕМЯ РАБОТЫ</div><div className="monitor-footer-values"><div><small>СИСТЕМА</small><b>{duration(metrics?.uptime_seconds||0)}</b></div></div></div><div className="monitor-footer-section"><div className="monitor-label"><ApiOutlined/> ПАНЕЛЬ</div><div className="monitor-footer-values"><div><small>ПАМЯТЬ ПРОЦЕССА</small><b>{bytes(metrics?.panel_memory||0)}</b></div><div><small>ПОТОКИ</small><b>{metrics?.panel_goroutines??0}</b></div><div><small>СЛУЖБА</small><b className={status?.service==="active"?"monitor-ok":"monitor-warn"}>{status?.service||"unknown"}</b></div></div></div><div className="monitor-footer-section monitor-ip"><div className="monitor-label"><GlobalOutlined/> IP-АДРЕС СЕРВЕРА</div><b className="monitor-ip-address">{ip}</b></div></Card>
 <div className="monitor-updated">Последний замер: {metrics?.sampled_at?new Date(metrics.sampled_at).toLocaleTimeString("ru-RU"):"—"} · храним последние 5 минут</div>
 </>}
 </>;
}
