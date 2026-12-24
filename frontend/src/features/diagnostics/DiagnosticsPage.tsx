import React,{useEffect,useRef,useState} from "react";
import {Alert,Button,Card,Collapse,Empty,Space,Spin,Tag,Typography} from "antd";
import {DownloadOutlined,ReloadOutlined} from "@ant-design/icons";
import {mergeResults,needsAttention,safeReport,groupChecks,retryKeys,type Check} from "./checks";
import {saveJson} from "../../shared/saveJson";
import {CertificateCard} from "../connections/ConnectionsPage";
import type {ConnectionDiagnostics} from "../../shared/models";
import {$} from "../../shared/api";

const states={
 error:["Ошибки","Ошибка","error"],
 warning:["Предупреждения","Внимание","warning"],
 ok:["Успешно","В норме","success"],
 skipped:["Пропущено","Пропущено","default"]
} as const;
type Report={checked_at:string;checks:Check[];duration_ms:number;tls:ConnectionDiagnostics};
export default function DiagnosticsPage(){
 const [checks,setChecks]=useState<Check[]>([]);
 const [tls,setTLS]=useState<ConnectionDiagnostics>();
 const [filter,setFilter]=useState<Check["status"]|"all"|"issues">("all");
 const [last,setLast]=useState("");
 const [failure,setFailure]=useState(false);
 const [pending,setPending]=useState<string[]>([]);
 const active=useRef<AbortController>();
 const busy=pending.length>0;
 const issues=checks.filter(needsAttention);
 const visible=checks.filter(c=>filter==="all"||(filter==="issues"?needsAttention(c):c.status===filter));
 const run=async(keys:string[]=[])=>{
  if(active.current)return;
  const controller=new AbortController();
  active.current=controller;
  const only=retryKeys(keys);
  setPending(only.length?only:["*"]);
  setFailure(false);
  try{
   const query=only.length?"?only="+encodeURIComponent(only.join(",")):"";
   const report=await $<Report>("api/diagnostics/selfcheck"+query,{signal:controller.signal});
   if(controller.signal.aborted)return;
   setChecks(old=>only.length?mergeResults(old,report.checks):report.checks);
   if(!only.length||only.includes("tls"))setTLS(report.tls);
   setLast((only.length?"Выборочная":"Полная")+" проверка · "+new Date(report.checked_at).toLocaleString("ru-RU")+" · "+(report.duration_ms/1000).toFixed(2)+" с");
   if(!only.length)setFilter("all");
  }catch{if(!controller.signal.aborted)setFailure(true)}
  finally{if(active.current===controller){active.current=undefined;setPending([])}}
 };
 useEffect(()=>{
  const timer=setTimeout(()=>void run(),0);
  return ()=>{clearTimeout(timer);active.current?.abort();active.current=undefined};
 },[]);
 return <div className="diagnostic-view">
  <div className="page-heading"><div><Typography.Title level={3}>Самодиагностика</Typography.Title>
   <Typography.Text type="secondary">{last||"Проверка служб, доменов и настроек прокси"}</Typography.Text></div>
   <Button type="primary" icon={<ReloadOutlined/>} loading={pending.includes("*")} disabled={busy} onClick={()=>void run()}>Проверить всё</Button>
  </div>
  {failure&&<Alert showIcon type="error" message="Не удалось получить результаты" description={checks.length?"Показаны данные предыдущей проверки. Повторите запуск.":"Проверьте доступ к панели и повторите запуск."}/>}
  {!checks.length&&!failure&&<Card><Space><Spin/>Проверяем сервер…</Space></Card>}
  {!!checks.length&&<>
   <div className="diagnostic-counts">{(Object.keys(states) as Check["status"][]).map(k=>
    <button key={k} aria-pressed={filter===k} onClick={()=>setFilter(filter===k?"all":k)}>
     <Tag color={states[k][2]}>{states[k][0]}</Tag><strong>{checks.filter(c=>c.status===k).length}</strong>
    </button>)}</div>
   <Space wrap>
    <Button onClick={()=>setFilter("all")} type={filter==="all"?"primary":"default"}>Все ({checks.length})</Button>
    <Button onClick={()=>setFilter("issues")} type={filter==="issues"?"primary":"default"}>Только проблемы ({issues.length})</Button>
    <Button disabled={!issues.length||busy} onClick={()=>void run(issues.map(c=>c.key))}>Перепроверить проблемы</Button>
    <Button icon={<DownloadOutlined/>} disabled={busy} onClick={()=>saveJson("selfcheck.json",safeReport(checks))}>Отчёт без адресов</Button>
   </Space>
   {!visible.length&&<Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="Нет результатов с таким статусом"/>}
   {groupChecks(visible).map(([title,items])=><Card size="small" title={title} key={title}
    extra={<Button type="text" size="small" disabled={busy} aria-label={"Повторить раздел "+title} onClick={()=>void run(items.map(c=>c.key))}>Повторить</Button>}>
    {items.map(c=><div key={c.key} className="diagnostic-row">
     <div><Tag color={states[c.status][2]}>{states[c.status][1]}</Tag><strong>{c.label}</strong>
     <div className="diagnostic-detail">{c.detail}</div></div>
     <Space><Typography.Text type="secondary">{new Date(c.checked_at).toLocaleTimeString("ru-RU")} · {c.duration_ms} мс</Typography.Text>
     <Button type="text" size="small" icon={<ReloadOutlined/>} disabled={busy} loading={pending.includes(c.key)} aria-label={"Повторить проверку — "+c.label} onClick={()=>void run([c.key])}/></Space>
    </div>)}
   </Card>)}
   {tls&&<Collapse items={[{key:"certs",label:"Сертификаты по DNS и цепочки доверия",children:<Space direction="vertical" style={{width:"100%"}}>
    <Button disabled={busy} onClick={()=>void run(["tls","renewal","local_domain","local_probe","domain","probe"])}>Повторить проверку DNS и TLS</Button>
    <CertificateCard title="Домен подключения" data={tls.connection}/><CertificateCard title="Self-SNI" data={tls.probe}/>
   </Space>}]}/>}
   <Typography.Text type="secondary">В отчёт входят только коды проверок, результаты, время и длительность. Подробности и адреса остаются в панели.</Typography.Text>
  </>}
 </div>
}
