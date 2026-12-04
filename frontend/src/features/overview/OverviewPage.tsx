import React from "react";
import {Alert,Button,Card,Col,Row,Space,Statistic,Table,Tag,Typography} from "antd";
import {CheckCircleOutlined,ThunderboltOutlined} from "@ant-design/icons";
import type {Status,ConnectionDiagnostics,Conn} from "../../shared/models";
type Props={status?:Status;users:string[];connections:Conn[];diagnostic?:ConnectionDiagnostics;onCheckTLS:()=>void;onRefresh:()=>void};
export default function OverviewPage({status,users,connections,diagnostic,onCheckTLS,onRefresh}:Props){
 const domain=connections[0]?.domain||status?.domain||"—";
 const rows=users.slice(0,5).map(username=>({username,key:username}));
 const domains=connections.map(c=>({key:c.id,domain:c.domain,probe:"—",transport:c.protocols.join(" / ")||"—",ip:"—"}));
 return <><div className="page-heading"><div><Typography.Title level={3}>Обзор системы</Typography.Title><Typography.Text type="secondary">Состояние NaiveProxy и быстрые действия</Typography.Text></div><Space><Button icon={<CheckCircleOutlined/>} onClick={onCheckTLS}>Проверить конфигурацию</Button><Button type="primary" icon={<ThunderboltOutlined/>} onClick={onRefresh}>Применить</Button></Space></div>
 <Row gutter={[16,16]}>{[{title:"Пользователи",value:status?.user_count??users.length,help:"0 активных"},{title:"Доменов / SNI",value:connections.length||(domain!=="—"?1:0),help:"Профили Self-SNI"},{title:"TLS сертификаты",value:diagnostic?.tls_valid?1:0,help:"Импортированные"},{title:"Активные пользователи",value:"—",help:"Доступ к прокси"}].map(x=><Col xs={24} sm={12} xl={6} key={x.title}><Card className="metric-card"><Statistic title={x.title} value={x.value}/><Typography.Text type="secondary">{x.help}</Typography.Text></Card></Col>)}</Row>
 <Row gutter={[16,16]} className="overview-row"><Col xs={24} xl={12}><Card title="Последние пользователи" extra={<a href="#users">Все пользователи</a>}><Table size="small" pagination={false} dataSource={rows} columns={[{title:"Логин",dataIndex:"username",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},{title:"Статус",render:()=> <Tag color="success">Активен</Tag>},{title:"Подключение",render:()=>domain}]} locale={{emptyText:"No data"}}/></Card></Col><Col xs={24} xl={12}><Card title="Доменные профили" extra={<a href="#connections">Все домены</a>}><Table size="small" pagination={false} dataSource={domains} columns={[{title:"Домен подключения",dataIndex:"domain",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},{title:"Self-SNI / probe",dataIndex:"probe"},{title:"Транспорт",dataIndex:"transport",render:(v:string)=><Tag color="cyan">{v}</Tag>},{title:"DNS IP",dataIndex:"ip"}]} locale={{emptyText:"No data"}}/></Card></Col></Row>
 <Alert className="section-alert" type="info" showIcon message="TLS и Self-SNI" description="Для автоматического ACME домены должны указывать на сервер, а входящие порты 80 и 443 должны быть доступны. При импорте собственного сертификата проверьте SAN для обоих доменов профиля."/>
 {diagnostic&&<Alert style={{marginTop:16}} type={diagnostic.tls_valid?"success":"warning"} showIcon message={diagnostic.status} description={diagnostic.error||diagnostic.subject}/>}
 </>;
}
