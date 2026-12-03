import React from "react";
import {Alert,Button,Card,Col,Descriptions,Row,Space,Statistic,Table,Tag,Typography} from "antd";
import {CheckCircleOutlined,ReloadOutlined,UserOutlined,GlobalOutlined,CloudServerOutlined,ApiOutlined} from "@ant-design/icons";
import type {Status,ConnectionDiagnostics} from "../../shared/models";

type Props = {
 status?: Status;
 users: string[];
 diagnostic?: ConnectionDiagnostics;
 onCheckTLS: () => void;
 onRefresh: () => void;
};

const serviceState=(value?:string)=>{
 const normalized=(value||"").toLowerCase();
 if(normalized==="active"||normalized==="running") return <Tag color="success">Работает</Tag>;
 if(normalized==="inactive"||normalized==="failed") return <Tag color="error">Остановлен</Tag>;
 return <Tag>Неизвестно</Tag>;
};

export default function OverviewPage({status,users,diagnostic,onCheckTLS,onRefresh}:Props) {
 const metrics=[
  {title:"Пользователи",value:status?.user_count??users.length,description:"Созданные учётные записи",icon:<UserOutlined/>},
  {title:"Домен",value:status?.domain||"Не настроен",description:"Основной адрес подключения",icon:<GlobalOutlined/>},
  {title:"Служба Caddy",value:status?.service||"—",description:"Состояние системной службы",icon:<CloudServerOutlined/>,render:serviceState(status?.service)},
  {title:"Транспорт",value:status?(status.http3?"HTTP/2 + HTTP/3":"HTTPS / HTTP/2"):"—",description:"Протокол подключения",icon:<ApiOutlined/>}
 ];
 const diagnosticTone=diagnostic?.tls_valid?"success":diagnostic?"warning":"info";
 return <>
  <div className="page-heading">
   <div><Typography.Title level={3}>Обзор</Typography.Title><Typography.Text type="secondary">Сводка состояния сервера и подключений</Typography.Text></div>
   <Space wrap><Button icon={<CheckCircleOutlined/>} onClick={()=>void onCheckTLS()}>Проверить TLS</Button><Button type="primary" icon={<ReloadOutlined/>} onClick={()=>void onRefresh()}>Обновить данные</Button></Space>
  </div>
  <Row gutter={[16,16]} className="metric-grid">
   {metrics.map(item=><Col xs={24} sm={12} xl={6} key={item.title}>
    <Card className="metric-card"><div className="metric-head"><span className="metric-icon">{item.icon}</span>{item.render}</div><Statistic title={item.title} value={item.value}/><Typography.Text type="secondary">{item.description}</Typography.Text></Card>
   </Col>)}
  </Row>
  <Row gutter={[16,16]} className="overview-row">
   <Col xs={24} xl={12}><Card title="Пользователи" extra={<a href="#users">Управление</a>}>
    <Table size="small" pagination={false} dataSource={users.slice(0,5).map(username=>({username,key:username}))} columns={[{title:"Логин",dataIndex:"username",render:(value:string)=><Typography.Text strong>{value}</Typography.Text>},{title:"Доступ",align:"right",render:()=> <Tag color="success">Создан</Tag>}]} locale={{emptyText:"Пользователей пока нет"}}/>
    {users.length>5&&<Typography.Text type="secondary" className="table-footnote">Показано 5 из {users.length} пользователей</Typography.Text>}
   </Card></Col>
   <Col xs={24} xl={12}><Card title="Основное подключение">
    <Descriptions column={1} size="small"><Descriptions.Item label="Домен">{status?.domain||"—"}</Descriptions.Item><Descriptions.Item label="Порт">{status?.listen_port||"—"}</Descriptions.Item><Descriptions.Item label="Транспорт">{status?(status.http3?"HTTP/2 + HTTP/3":"HTTPS / HTTP/2"):"—"}</Descriptions.Item><Descriptions.Item label="Служба">{serviceState(status?.service)}</Descriptions.Item></Descriptions>
   </Card></Col>
  </Row>
  {diagnostic?<Alert className="section-alert diagnostic-alert" type={diagnosticTone} showIcon message={diagnostic.tls_valid?"TLS-сертификат действителен":"Проверка TLS требует внимания"} description={<Descriptions size="small" column={{xs:1,md:2}}><Descriptions.Item label="Домен">{diagnostic.domain}</Descriptions.Item><Descriptions.Item label="Проверено">{diagnostic.checked_at||"—"}</Descriptions.Item><Descriptions.Item label="DNS">{diagnostic.resolved_ips?.join(", ")||"—"}</Descriptions.Item><Descriptions.Item label="Протокол">{diagnostic.tls_version||"—"}</Descriptions.Item><Descriptions.Item label="Издатель">{diagnostic.issuer||"—"}</Descriptions.Item><Descriptions.Item label="Срок действия">{diagnostic.not_after||"—"}</Descriptions.Item><Descriptions.Item label="Осталось дней">{diagnostic.days_remaining}</Descriptions.Item></Descriptions>}/>:<Card className="diagnostic-placeholder" title="Проверка TLS"><Typography.Text type="secondary">Проверка сертификата ещё не запускалась.</Typography.Text><div><Button size="small" onClick={()=>void onCheckTLS()}>Проверить сертификат</Button></div></Card>}
 </>;
}
