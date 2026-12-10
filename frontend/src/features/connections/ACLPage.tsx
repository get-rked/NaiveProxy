import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Col,Empty,Row,Space,Spin,Tag,Typography,message} from "antd";
import {CheckCircleOutlined,CloseCircleOutlined,ReloadOutlined,SafetyCertificateOutlined,GlobalOutlined,LockOutlined} from "@ant-design/icons";
import {$} from "../../shared/api";

type ACLRule={action:"allow"|"deny";subjects:string[]};
type ACLResponse={rules:ACLRule[]};

const isNetwork=(value:string)=>value.includes("/")||/^\\d{1,3}(?:\\.\\d{1,3}){3}$/.test(value)||value.includes(":");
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
 const load=async()=>{
  setLoading(true);setError("");
  try{const data=await $<ACLResponse>("api/acl");setRules(data.rules||[])}
  catch(e){const text=e instanceof Error?e.message:"Не удалось загрузить ACL";setError(text);message.error(text)}
  finally{setLoading(false)}
 };
 useEffect(()=>{void load()},[]);
 const allowCount=rules.filter(rule=>rule.action==="allow").reduce((n,rule)=>n+rule.subjects.length,0);
 const denyCount=rules.filter(rule=>rule.action==="deny").reduce((n,rule)=>n+rule.subjects.length,0);
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>ACL — правила доступа</Typography.Title><Typography.Text type="secondary">Фактические правила контроля доступа, загруженные из конфигурации forwardproxy</Typography.Text></div><Button icon={<ReloadOutlined/>} onClick={()=>void load()} loading={loading}>Обновить</Button></div>
  <Alert showIcon type="info" message="Только просмотр" description="Здесь отображаются правила из активной конфигурации Caddyfile. Порядок правил сохранён; изменение настроек выполняется через конфигурацию сервера."/>
  {error&&<Alert style={{marginTop:16}} showIcon type="error" message="Не удалось прочитать ACL" description={error}/>}
  <Row gutter={[14,14]} style={{marginTop:16,marginBottom:16}}>
   <Col xs={24} sm={12}><Card className="acl-summary-card"><div className="acl-summary-label"><CheckCircleOutlined/> Разрешающие условия</div><div className="acl-summary-value">{allowCount}</div><Typography.Text type="secondary">В правилах allow</Typography.Text></Card></Col>
   <Col xs={24} sm={12}><Card className="acl-summary-card"><div className="acl-summary-label"><CloseCircleOutlined/> Запрещающие условия</div><div className="acl-summary-value">{denyCount}</div><Typography.Text type="secondary">В правилах deny</Typography.Text></Card></Col>
  </Row>
  <Card title={<Space><SafetyCertificateOutlined/>Порядок применения ACL</Space>} loading={loading}>
   {rules.length===0&&!loading?<Empty description="В конфигурации не найдены ACL-правила"/>:<div className="acl-rule-list">{rules.map((rule,index)=><RuleCard key={index} rule={rule} index={index}/>)}</div>}
  </Card>
 </>;
}
