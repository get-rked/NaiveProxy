import React,{useState} from "react";
import {Alert,Button,Card,Descriptions,Space,Tag,Typography} from "antd";
import {ReloadOutlined} from "@ant-design/icons";
import type {Status,Conn,ConnectionDiagnostics} from "../../shared/models";
import {$} from "../../shared/api";
type Props={status?:Status;connections:Conn[];diagnostic?:ConnectionDiagnostics;onCheckTLS:()=>void};
type Check={key:string;label:string;state:"ok"|"fail"|"warn";detail:string};
export default function DiagnosticsPage({status,connections,diagnostic,onCheckTLS}:Props){
 const [checks,setChecks]=useState<Check[]>([]),[busy,setBusy]=useState(false);
 const run=async()=>{
  setBusy(true);const next:Check[]=[];
  try{const health=await $<{status:string}>("api/manager/health");next.push({key:"manager",label:"Менеджер прокси",state:health.status==="available"?"ok":"fail",detail:health.status==="available"?"Связь с manager bridge установлена":"Manager bridge недоступен"});}catch{next.push({key:"manager",label:"Менеджер прокси",state:"fail",detail:"Manager bridge недоступен"});}
  next.push({key:"config",label:"Конфигурация прокси",state:status?.status==="configured"?"ok":"fail",detail:status?.status==="configured"?"Конфигурация загружена":"Конфигурация не найдена или не загружена"});
  next.push({key:"service",label:"Служба прокси",state:status?.service==="active"?"ok":"fail",detail:"Состояние службы: "+(status?.service||"неизвестно")});
  next.push({key:"domain",label:"Домен подключения",state:connections[0]?.resolved_ips?.length?"ok":"fail",detail:connections[0]?.resolved_ips?.join(", ")||"DNS IP не получен"});
  next.push({key:"probe",label:"Домен Self-SNI",state:connections[0]?.probe_domain&&connections[0]?.probe_resolved_ips?.length?"ok":"fail",detail:connections[0]?.probe_resolved_ips?.join(", ")||"Домен Self-SNI не разрешается"});
  onCheckTLS();setChecks(next);setBusy(false);
 };
 const statusTag=(state:Check["state"])=> <Tag color={state==="ok"?"success":state==="warn"?"warning":"error"}>{state==="ok"?"Успешно":state==="warn"?"Предупреждение":"Ошибка"}</Tag>;
 return <><div className="page-heading"><div><Typography.Title level={3}>Диагностика и аудит</Typography.Title><Typography.Text type="secondary">Проверка параметров, влияющих на работу прокси</Typography.Text></div><Button type="primary" icon={<ReloadOutlined/>} loading={busy} onClick={()=>void run()}>Запустить SelfCheck</Button></div>
 <Alert showIcon type="info" message="SelfCheck проверяет доступность manager bridge, конфигурацию, службу, DNS домена и Self-SNI."/>
 <Card title="Результаты проверки" style={{marginTop:16}}>{checks.length===0?<Typography.Text type="secondary">Запустите SelfCheck, чтобы проверить систему.</Typography.Text>:<Descriptions bordered column={1} size="middle">{checks.map(c=><Descriptions.Item key={c.key} label={c.label}>{statusTag(c.state)} {c.detail}</Descriptions.Item>)}</Descriptions>}</Card>
 <Card title="TLS" style={{marginTop:16}}><Space direction="vertical"><Typography.Text type="secondary">Дополнительная проверка сертификатов домена подключения и Self-SNI.</Typography.Text><Button onClick={onCheckTLS}>Проверить TLS</Button>{diagnostic&&<Descriptions bordered column={1} size="small"><Descriptions.Item label="Подключение">{diagnostic.connection.status} — {diagnostic.connection.error||diagnostic.connection.domain}</Descriptions.Item><Descriptions.Item label="Self-SNI">{diagnostic.probe.status} — {diagnostic.probe.error||diagnostic.probe.domain}</Descriptions.Item></Descriptions>}</Space></Card></>;
}