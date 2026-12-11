import React,{useEffect,useState} from "react";
import {Alert,Button,Collapse,Input,InputNumber,Modal,Space,Typography} from "antd";
import {$,post} from "../../shared/api";

type Policy={retention_days:number;max_mib:number;rotation_mib:number};
type Usage={policy:Policy;panel_bytes:number;panel_count:number;root_bytes:number;root_count:number;over_limit:boolean};
const mib=(n:number)=>(n/1048576).toFixed(2)+" МиБ";
const errText=(e:unknown)=>e instanceof Error?e.message:"Не удалось выполнить операцию";
export default function AuditManagement({onChange}:{onChange:()=>void}){
 const [usage,setUsage]=useState<Usage|null>(null),[draft,setDraft]=useState<Policy|null>(null),[busy,setBusy]=useState(false),[error,setError]=useState(""),[note,setNote]=useState(""),[confirm,setConfirm]=useState(false),[password,setPassword]=useState("");
 const load=async()=>{try{const v=await $<Usage>("api/audit/policy");setUsage(v);setDraft(old=>old??v.policy)}catch(e){setError(errText(e))}};
 useEffect(()=>{void load();const timer=window.setInterval(()=>void load(),30000);return()=>window.clearInterval(timer)},[]);
 const valid=draft!==null&&Number.isInteger(draft.retention_days)&&draft.retention_days>=1&&draft.retention_days<=365&&Number.isInteger(draft.max_mib)&&draft.max_mib>=4&&draft.max_mib<=64&&Number.isInteger(draft.rotation_mib)&&draft.rotation_mib>=1&&draft.rotation_mib<=Math.floor(draft.max_mib/2);
 const save=async()=>{if(!draft||!valid)return;setBusy(true);setError("");setNote("");try{const v=await post<Usage>("api/audit/policy",draft);setUsage(v);setDraft(v.policy);setNote("Настройки сохранены");onChange()}catch(e){setError(errText(e))}finally{setBusy(false)}};
 const clear=async()=>{if(!password)return;setBusy(true);setError("");setNote("");try{const v=await post<Usage>("api/audit/clear",{password});setUsage(v);setConfirm(false);setNote("Журнал очищен. Событие очистки будет записано.");onChange()}catch(e){setError(errText(e))}finally{setPassword("");setBusy(false)}};
 const download=async(format:"csv"|"json")=>{setBusy(true);setError("");try{const response=await fetch("api/audit/export?format="+format,{credentials:"same-origin",cache:"no-store"});if(!response.ok)throw new Error((await response.text()).slice(0,200)||"Ошибка экспорта");const url=URL.createObjectURL(await response.blob());const a=document.createElement("a");a.href=url;a.download="naiveproxy-audit."+format;a.click();window.setTimeout(()=>URL.revokeObjectURL(url),1000)}catch(e){setError(errText(e))}finally{setBusy(false)}};
 return <Collapse defaultActiveKey={[]} expandIconPosition="end" style={{marginBottom:16,background:"#fff"}} items={[{key:"audit-management",label:<Typography.Text strong>Управление журналами</Typography.Text>,children:<>
  {error&&<Alert showIcon type="error" message={error} style={{marginBottom:12}}/>}
  {note&&<Alert showIcon type="success" message={note} style={{marginBottom:12}}/>}
  {usage&&<Space wrap style={{marginBottom:16}}><Typography.Text strong>{mib(usage.panel_bytes+usage.root_bytes)} / {usage.policy.max_mib} МиБ</Typography.Text><Typography.Text>{usage.panel_count+usage.root_count} записей</Typography.Text><Typography.Text type="secondary">Панель: {mib(usage.panel_bytes)} · CLI / Bridge: {mib(usage.root_bytes)}</Typography.Text></Space>}
  {usage?.over_limit&&<Alert showIcon type="warning" message="Лимит превышен. База панели также содержит уведомления и остаточные данные прежней статистики; они не удаляются ради журнала." style={{marginBottom:12}}/>}
  {draft&&<Space wrap align="end" style={{display:"flex",marginBottom:16}}>
   <label style={{display:"grid",gap:6}}>Хранение, дней<InputNumber min={1} max={365} precision={0} value={draft.retention_days} onChange={v=>setDraft({...draft,retention_days:v??0})}/></label>
   <label style={{display:"grid",gap:6}}>Общий лимит, МиБ<InputNumber min={4} max={64} precision={0} value={draft.max_mib} onChange={v=>setDraft({...draft,max_mib:v??0})}/></label>
   <label style={{display:"grid",gap:6}}>Ротация CLI / Bridge, МиБ<InputNumber min={1} max={Math.max(1,Math.floor(draft.max_mib/2))} precision={0} value={draft.rotation_mib} onChange={v=>setDraft({...draft,rotation_mib:v??0})}/></label>
   <Button type="primary" loading={busy} disabled={!valid} onClick={()=>void save()}>Сохранить</Button>
  </Space>}
  <Typography.Paragraph type="secondary">Половина лимита выделяется панели, половина — CLI и Manager Bridge. Устаревшие записи удаляются автоматически. Для панели используется сжатие SQLite. Уведомления не очищаются.</Typography.Paragraph>
  <Space wrap><Button disabled={busy||!usage} onClick={()=>void download("csv")}>Экспорт CSV</Button><Button disabled={busy||!usage} onClick={()=>void download("json")}>Экспорт JSON</Button><Button danger disabled={busy||!usage} onClick={()=>{setPassword("");setConfirm(true)}}>Очистить журнал</Button></Space>
  <Modal title="Очистить журнал событий?" open={confirm} onCancel={()=>{if(!busy){setConfirm(false);setPassword("")}}} onOk={()=>void clear()} okText="Очистить" cancelText="Отмена" okButtonProps={{danger:true,disabled:!password}} confirmLoading={busy}>
   <Typography.Paragraph>Будут удалены накопленные события всех источников. Уведомления сохранятся. Для подтверждения введите пароль администратора.</Typography.Paragraph>
   <Input.Password autoComplete="current-password" placeholder="Пароль администратора" value={password} onChange={e=>setPassword(e.target.value)}/>
   {error&&<Alert type="error" message={error} style={{marginTop:8}}/>}
  </Modal>
 </>}]} />
}
