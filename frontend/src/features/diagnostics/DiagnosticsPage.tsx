import React,{useState} from "react";
import {Alert,Button,Card,Descriptions,Space,Tag,Typography,message} from "antd";
import {ReloadOutlined} from "@ant-design/icons";
import type {ConnectionDiagnostics} from "../../shared/models";
import {$} from "../../shared/api";
type Props={diagnostic?:ConnectionDiagnostics;onCheckTLS:()=>void};
type Check={key:string;label:string;status:"ok"|"error"|"skipped"|"warning";detail:string;checked_at:string};
export default function DiagnosticsPage({diagnostic,onCheckTLS}:Props){
 const [checks,setChecks]=useState<Check[]>([]),[busy,setBusy]=useState(false),[checkedAt,setCheckedAt]=useState("");
 const run=async()=>{setBusy(true);try{const result=await $<{checked_at:string;checks:Check[]}>("api/diagnostics/selfcheck");setChecks(result.checks||[]);setCheckedAt(result.checked_at||"");}catch{message.error("Не удалось выполнить SelfCheck на сервере");}finally{setBusy(false);}};
 const statusTag=(status:Check["status"])=> <Tag color={status==="ok"?"success":status==="warning"?"warning":status==="skipped"?"default":"error"}>{status==="ok"?"Успешно":status==="warning"?"Предупреждение":status==="skipped"?"Пропущено":"Ошибка"}</Tag>;
 return <><div className="page-heading"><div><Typography.Title level={3}>Диагностика и аудит</Typography.Title><Typography.Text type="secondary">Серверная проверка параметров, влияющих на работу прокси</Typography.Text></div><Button type="primary" icon={<ReloadOutlined/>} loading={busy} onClick={()=>void run()}>Запустить SelfCheck</Button></div>
 <Alert showIcon type="info" message="Проверки выполняются backend на сервере, а не по локальным данным браузера."/>
 <Card title="Результаты SelfCheck" style={{marginTop:16}}>
 {checks.length===0?<Typography.Text type="secondary">Запустите SelfCheck, чтобы проверить систему.</Typography.Text>:<><Descriptions bordered column={1} size="middle">{checks.map(c=><Descriptions.Item key={c.key} label={c.label}>{statusTag(c.status)} {c.detail}</Descriptions.Item>)}</Descriptions><Typography.Text type="secondary">Проверено: {new Date(checkedAt).toLocaleString("ru-RU")}</Typography.Text></>}
 </Card>
 <Card title="Подробности TLS" style={{marginTop:16}}><Space direction="vertical"><Typography.Text type="secondary">Отдельная проверка сертификатов домена подключения и Self-SNI.</Typography.Text><Button onClick={onCheckTLS}>Проверить TLS</Button>{diagnostic&&<Descriptions bordered column={1} size="small"><Descriptions.Item label="Подключение">{diagnostic.connection.status} — {diagnostic.connection.error||diagnostic.connection.domain}</Descriptions.Item><Descriptions.Item label="Self-SNI">{diagnostic.probe.status} — {diagnostic.probe.error||diagnostic.probe.domain}</Descriptions.Item></Descriptions>}</Space></Card></>;
}