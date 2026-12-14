import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Col,Empty,Row,Select,Space,Tag,Typography,message,Popconfirm} from "antd";
import {CheckCircleOutlined,CloseCircleOutlined,ReloadOutlined,SafetyCertificateOutlined,GlobalOutlined,LockOutlined,SaveOutlined} from "@ant-design/icons";
import {$,post} from "../../shared/api";
import {waitForOperation} from "../../shared/operations";

type ACLRule={action:"allow"|"deny";subjects:string[]};
type ACLPreset="basic"|"balanced"|"maximum";
type ACLResponse={rules:ACLRule[];preset:ACLPreset};
const presets:Record<ACLPreset,{label:string;description:string}>={
 basic:{label:"Базовый — 26 диапазонов",description:"Обязательная защита внутренних сетей, метаданных, собственного VPS и механизмов трансляции адресов."},
 balanced:{label:"Сбалансированный — 31 диапазон",description:"Базовая защита и блокировка дополнительных сетей, зарезервированных для документации."},
 maximum:{label:"Максимальный — 34 диапазона",description:"Сбалансированный набор и блокировка discard-префиксов и устаревшего ORCHID. Настройка по умолчанию."}
};

const isNetwork=(value:string)=>value.includes("/")||/^\d{1,3}(?:\.\d{1,3}){3}$/.test(value)||value.includes(":");
function RuleCard({rule,index}:{rule:ACLRule;index:number}){
 const allowed=rule.action==="allow";
 const Icon=allowed?CheckCircleOutlined:CloseCircleOutlined;
 return <Card size="small" className="acl-rule-card">
  <div className="acl-rule-head">
   <Space><span className={allowed?"acl-rule-icon allow":"acl-rule-icon deny"}><Icon/></span><Typography.Text strong>Правило {index+1}</Typography.Text><Tag color={allowed?"success":"error"}>{allowed?"РАЗРЕШИТЬ":"ЗАПРЕТИТЬ"}</Tag></Space>
   <Typography.Text type="secondary">{rule.subjects.length} {rule.subjects.length===1?"условие":"условий"}</Typography.Text>
  </div>
  <div className="acl-subjects">{rule.subjects.map((subject,i)=><Tag key={subject+"-"+i} color={subject==="all"?(allowed?"green":"red"):isNetwork(subject)?"blue":"purple"} icon={subject==="all"?<SafetyCertificateOutlined/>:isNetwork(subject)?<LockOutlined/>:<GlobalOutlined/>}>{subject}</Tag>)}</div>
 </Card>;
}

export default function ACLPage(){
 const [rules,setRules]=useState<ACLRule[]>([]);
 const [loading,setLoading]=useState(true);
 const [error,setError]=useState("");
 const [active,setActive]=useState<ACLPreset>();
 const [selected,setSelected]=useState<ACLPreset>();
 const [saving,setSaving]=useState(false);
 const [saveError,setSaveError]=useState("");
 const [status,setStatus]=useState("");
 const load=async()=>{
  setLoading(true);setError("");
  try{
   const data=await $<ACLResponse>("api/acl");
   if(!Object.prototype.hasOwnProperty.call(presets,data.preset))throw new Error("Сервер вернул неизвестный пресет ACL.");
   setRules(data.rules||[]);setActive(data.preset);setSelected(data.preset);return data;
  }
  catch(e){const text=e instanceof Error?e.message:"Не удалось загрузить ACL";setError(text);message.error(text);return undefined}
  finally{setLoading(false)}
 };
 useEffect(()=>{void load()},[]);
 const save=async()=>{
  if(!selected||selected===active||saving||loading||error)return;
  const target=selected;
  setSaving(true);setSaveError("");setStatus("Применяется ACL и системный firewall…");
  try{
   const op=await post<{operation_id:string}>("api/acl/update",{preset:target});
   if(!/^[a-f0-9]{64}$/.test(op.operation_id))throw new Error("Сервер не вернул идентификатор операции.");
   await waitForOperation(op.operation_id);
   const result=await load();
   if(result?.preset!==target)throw new Error("Не удалось подтвердить применение пресета.");
   setStatus("Пресет применён: "+presets[target].label+".");
  }catch(e){setStatus("");setSaveError(e instanceof Error?e.message:"Не удалось применить ACL");await load()}
  finally{setSaving(false)}
 };
 const allowCount=rules.filter(rule=>rule.action==="allow").reduce((n,rule)=>n+rule.subjects.length,0);
 const denyCount=rules.filter(rule=>rule.action==="deny").reduce((n,rule)=>n+rule.subjects.length,0);
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>ACL — правила доступа</Typography.Title><Typography.Text type="secondary">Фактические правила контроля доступа, загруженные из конфигурации forwardproxy</Typography.Text></div><Button icon={<ReloadOutlined/>} onClick={()=>{setStatus("");setSaveError("");void load()}} loading={loading} disabled={saving}>Обновить</Button></div>
  <Card title={<Space><SafetyCertificateOutlined/>Пресет серверного ACL</Space>} loading={loading}>
   <Space direction="vertical" size="middle" style={{width:"100%"}}>
    <Typography.Text type="secondary">Пресет применяется для всех пользователей одновременно в forwardproxy и nftables. Защита VPS, внутренних сетей и метаданных обязательна при любом уровне. Дополнительные пользовательские правила ACL и порты сохраняются.</Typography.Text>
    <Typography.Text>Текущий: {active?presets[active].label:"Не определён"}</Typography.Text>
    <Select<ACLPreset> aria-label="Пресет ACL" style={{width:"100%"}} value={selected} placeholder="Выберите уровень защиты" options={(Object.keys(presets) as ACLPreset[]).map(value=>({value,label:presets[value].label}))} disabled={saving||!!error||!active} onChange={value=>{setSelected(value);setSaveError("");setStatus("")}}/>
    {selected&&<Typography.Text type="secondary">{presets[selected].description}</Typography.Text>}
    {saveError&&<Alert showIcon type="error" message={saveError}/>}
    {status&&<Alert showIcon type={saving?"info":"success"} message={status}/>}
    <Popconfirm title="Применить пресет ACL?" description="Caddy будет перезапущен, текущие подключения могут кратковременно прерваться." okText="Применить" cancelText="Отмена" onConfirm={()=>void save()} disabled={!selected||selected===active||saving||loading||!!error}>
     <Button type="primary" icon={<SaveOutlined/>} loading={saving} disabled={!selected||selected===active||loading||!!error}>Сохранить и применить</Button>
    </Popconfirm>
   </Space>
  </Card>
  {error&&<Alert style={{marginTop:16}} showIcon type="error" message="Не удалось прочитать ACL" description={error}/>}
  <Row gutter={[14,14]} style={{marginTop:16,marginBottom:16}}>
   <Col xs={24} sm={12}><Card className="acl-summary-card"><div className="acl-summary-label"><CheckCircleOutlined/> Разрешающие условия</div><div className="acl-summary-value">{allowCount}</div><Typography.Text type="secondary">В правилах allow</Typography.Text></Card></Col>
   <Col xs={24} sm={12}><Card className="acl-summary-card"><div className="acl-summary-label"><CloseCircleOutlined/> Запрещающие условия</div><div className="acl-summary-value">{denyCount}</div><Typography.Text type="secondary">В правилах deny</Typography.Text></Card></Col>
  </Row>
  <Card title={<Space><SafetyCertificateOutlined/>Порядок применения ACL</Space>} loading={loading}>
   {rules.length===0&&!loading?<Empty description="Нет активных ACL-правил forwardproxy (например, пока не добавлены пользователи)"/>:<div className="acl-rule-list">{rules.map((rule,index)=><RuleCard key={index} rule={rule} index={index}/>)}</div>}
  </Card>
 </>;
}
