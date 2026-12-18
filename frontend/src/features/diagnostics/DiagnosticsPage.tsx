import React,{useState} from "react";
import {Alert,Button,Card,Descriptions,Space,Tag,Typography,message} from "antd";
import {ReloadOutlined} from "@ant-design/icons";
import {mergeResults,needsAttention,safeReport,type Check} from "./checks";
import {saveJson} from "../../shared/saveJson";
import type {ConnectionDiagnostics} from "../../shared/models";
import {$} from "../../shared/api";
type Props={diagnostic?:ConnectionDiagnostics;onCheckTLS:()=>void};
export default function DiagnosticsPage({diagnostic,onCheckTLS}:Props){
 const [checks,setChecks]=useState<Check[]>([]),[busy,setBusy]=useState(false),[checkedAt,setCheckedAt]=useState("");
 const [duration,setDuration]=useState(0),[issuesOnly,setIssuesOnly]=useState(false);
 const issues=checks.filter(needsAttention);
 const errors=issues.filter(c=>c.status==="error").length;
 const run=async(only:string[]=[])=>{
  setBusy(true);
  try {
   const query=only.length?"?only="+encodeURIComponent(only.join(",")):"";
   const result=await $<{checked_at:string;checks:Check[];duration_ms:number}>("api/diagnostics/selfcheck"+query);
   setChecks(previous=>only.length?mergeResults(previous,result.checks):result.checks);
   setCheckedAt(result.checked_at);
   setDuration(result.duration_ms);
   setIssuesOnly(false);
  }catch{message.error("Не удалось получить результаты. Предыдущие данные сохранены.")}
  finally{setBusy(false)}
 };
 const statusTag=(status:Check["status"])=> <Tag color={status==="ok"?"success":status==="warning"?"warning":status==="skipped"?"default":"error"}>{status==="ok"?"Успешно":status==="warning"?"Предупреждение":status==="skipped"?"Пропущено":"Ошибка"}</Tag>;
 return <><div className="page-heading"><div><Typography.Title level={3}>Диагностика</Typography.Title><Typography.Text type="secondary">Серверная проверка параметров, влияющих на работу прокси</Typography.Text></div><Button type="primary" icon={<ReloadOutlined/>} loading={busy} onClick={()=>void run()}>Запустить полную проверку</Button></div>
 <Card title="Самодиагностика" style={{marginTop:16}}>
 {checks.length===0?<Typography.Text type="secondary">Проверим службы, сертификаты, подписки, учёт трафика, правила и резервные копии.</Typography.Text>:<Space direction="vertical" size="middle" style={{width:"100%"}}>
  <Alert showIcon type={errors?"error":issues.length?"warning":"success"}
   message={errors?"Обнаружены ошибки":issues.length?"Есть предупреждения":"Ошибок не обнаружено"}
   description={<Space wrap>{(["ok","warning","error","skipped"] as const).map(status=><span key={status}>{statusTag(status)}{checks.filter(c=>c.status===status).length}</span>)}</Space>}/>
  <Space wrap>
   <Button disabled={!issues.length||busy} onClick={()=>void run(issues.map(c=>c.key))}>Повторить проблемные проверки</Button>
   <Button disabled={!issues.length} type={issuesOnly?"primary":"default"} onClick={()=>setIssuesOnly(!issuesOnly)}>{issuesOnly?"Показать все":"Только проблемы"}</Button>
   <Button disabled={busy} onClick={()=>saveJson("selfcheck.json",safeReport(checks))}>Скачать отчёт без адресов</Button>
  </Space>
  <Descriptions bordered column={1} size="small">{(issuesOnly?issues:checks).map(c=><Descriptions.Item key={c.key} label={c.label}>
   <Space wrap>{statusTag(c.status)}<span style={{overflowWrap:"anywhere"}}>{c.detail}</span>
   <Typography.Text type="secondary">{new Date(c.checked_at).toLocaleTimeString("ru-RU")} · {c.duration_ms} мс</Typography.Text>
   <Button type="text" size="small" icon={<ReloadOutlined/>} disabled={busy} aria-label={"Повторить проверку — "+c.label} onClick={()=>void run([c.key])}/></Space>
  </Descriptions.Item>)}</Descriptions>
  <Typography.Text type="secondary">Последний запуск {new Date(checkedAt).toLocaleString("ru-RU")} · {(duration/1000).toFixed(2)} с. В отчёт входят только коды проверок, статусы и время.</Typography.Text>
 </Space>}
 </Card>
 <Card title="Подробности TLS" style={{marginTop:16}}><Space direction="vertical"><Typography.Text type="secondary">Отдельная проверка сертификатов домена подключения и Self-SNI.</Typography.Text><Button onClick={onCheckTLS}>Проверить TLS</Button>{diagnostic&&<Descriptions bordered column={1} size="small"><Descriptions.Item label="Подключение">{diagnostic.connection.status} — {diagnostic.connection.error||diagnostic.connection.domain}</Descriptions.Item><Descriptions.Item label="Self-SNI">{diagnostic.probe.status} — {diagnostic.probe.error||diagnostic.probe.domain}</Descriptions.Item></Descriptions>}</Space></Card></>;
}