import React from "react";
import {Alert,Button,Card,Col,Descriptions,Row,Space,Statistic,Table,Tag,Typography} from "antd";
import {CheckCircleOutlined} from "@ant-design/icons";
import type {Status,ConnectionDiagnostics} from "../../shared/models";

type Props = {
 status?: Status;
 users: string[];
 diagnostic?: ConnectionDiagnostics;
 onCheckTLS: () => void;
 onRefresh: () => void;
};

export default function OverviewPage({status,users,diagnostic,onCheckTLS,onRefresh}: Props) {
 return <><div className="page-heading"><div><Typography.Title level={3}>Обзор системы</Typography.Title><Typography.Text type="secondary">Состояние NaiveProxy и быстрые действия</Typography.Text></div><Space><Button icon={<CheckCircleOutlined/>} onClick={()=>void onCheckTLS()}>Проверить конфигурацию</Button><Button type="primary" onClick={()=>void onRefresh()}>Обновить данные</Button></Space></div><Row gutter={[16,16]}>{[{t:"Пользователи",v:status?.user_count??users.length,h:"Учётные записи прокси"},{t:"Домен подключения",v:status?.domain||"Не настроен",h:"Основной профиль"},{t:"Сервис Caddy",v:status?.service||"Проверка",h:"Состояние службы"},{t:"Транспорт",v:status?(status.http3?"HTTP/2 + HTTP/3":"HTTPS / HTTP/2"):"—",h:"Режим соединения"}].map(x=><Col xs={24} sm={12} xl={6} key={x.t}><Card className="metric-card"><Statistic title={x.t} value={x.v}/><Typography.Text type="secondary">{x.h}</Typography.Text></Card></Col>)}</Row><Row gutter={[16,16]} className="overview-row"><Col xs={24} xl={12}><Card title="Последние пользователи" extra={<a href="#users">Все пользователи</a>}><Table size="small" pagination={false} dataSource={users.slice(0,5).map(u=>({username:u,key:u}))} columns={[{title:"Логин",dataIndex:"username"},{title:"Статус",render:()=> <Tag color="green">Активен</Tag>}]} locale={{emptyText:"Пользователей пока нет"}}/></Card></Col><Col xs={24} xl={12}><Card title="Основное соединение"><Descriptions column={1} size="small"><Descriptions.Item label="Домен">{status?.domain||"—"}</Descriptions.Item><Descriptions.Item label="Порт">{status?.listen_port||"—"}</Descriptions.Item><Descriptions.Item label="Транспорт">{status?.http3?"HTTP/2 + HTTP/3":"HTTPS / HTTP/2"}</Descriptions.Item></Descriptions></Card></Col></Row>{diagnostic&&<Alert className="section-alert" type={diagnostic.status==="tls_valid"?"success":"warning"} message={diagnostic.status} description={diagnostic.error||diagnostic.subject}/>}</>;
}
