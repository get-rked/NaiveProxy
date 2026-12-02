import React from "react";
import {Alert,Button,Card,Col,Descriptions,Form,Input,Row,Select,Tag,Typography} from "antd";
import {SafetyCertificateOutlined} from "@ant-design/icons";
import type {Status,Conn,ConnectionDiagnostics,ConnectionUpdate} from "../../shared/models";

type Props = {
 status?: Status;
 connections: Conn[];
 diagnostic?: ConnectionDiagnostics;
 onCheckTLS: () => void;
 onUpdateConnection: (values: ConnectionUpdate) => void;
};

export default function ConnectionsPage({status,connections,diagnostic,onCheckTLS,onUpdateConnection}: Props) {
 return <><div className="page-heading"><div><Typography.Title level={3}>Домены и соединения</Typography.Title><Typography.Text type="secondary">DNS, транспорт и TLS основного подключения</Typography.Text></div><Button icon={<SafetyCertificateOutlined/>} onClick={()=>void onCheckTLS()}>Проверить TLS</Button></div><Alert className="section-alert" type="info" showIcon message="Настраивается одно основное подключение" description="Новый домен должен разрешаться в IP этого сервера. Перед применением менеджер проверяет конфигурацию и доступность TLS."/><Card title="Текущее подключение"><Descriptions column={{xs:1,md:2}}><Descriptions.Item label="Домен">{connections[0]?.domain||status?.domain||"—"}</Descriptions.Item><Descriptions.Item label="Порт">{connections[0]?.port||status?.listen_port||"—"}</Descriptions.Item><Descriptions.Item label="Транспорт">{connections[0]?.protocols?.join(" + ")||"—"}</Descriptions.Item><Descriptions.Item label="Статус">{status?.status==="configured"?<Tag color="success">Настроено</Tag>:<Tag>Не настроено</Tag>}</Descriptions.Item></Descriptions></Card><Card title="Изменить подключение" style={{marginTop:16}}><Form layout="vertical" initialValues={{domain:status?.domain,http3:status?.http3?"true":"false"}} onFinish={values=>onUpdateConnection({domain:values.domain,http3:values.http3==="true"})} key={status?.domain+String(status?.http3)}><Row gutter={16}><Col xs={24} md={12}><Form.Item name="domain" label="DNS-домен" rules={[{required:true}]}><Input placeholder="proxy.example.com"/></Form.Item></Col><Col xs={24} md={12}><Form.Item name="http3" label="Транспорт"><Select options={[{value:"false",label:"HTTPS / HTTP/2"},{value:"true",label:"HTTP/2 + HTTP/3"}]}/></Form.Item></Col></Row><Button type="primary" htmlType="submit">Применить изменения</Button></Form></Card><Card title="Результат проверки TLS" style={{marginTop:16}}>{diagnostic?<Descriptions column={2} size="small"><Descriptions.Item label="Статус">{diagnostic.status}</Descriptions.Item><Descriptions.Item label="Домен">{diagnostic.domain}</Descriptions.Item><Descriptions.Item label="DNS">{(diagnostic.resolved_ips||[]).join(", ")}</Descriptions.Item><Descriptions.Item label="Сертификат">{diagnostic.subject||"—"}</Descriptions.Item><Descriptions.Item label="Издатель">{diagnostic.issuer||"—"}</Descriptions.Item><Descriptions.Item label="Действителен до">{diagnostic.not_after||"—"}</Descriptions.Item></Descriptions>:<Typography.Text type="secondary">Проверка ещё не выполнялась.</Typography.Text>}<Button style={{marginTop:12}} onClick={()=>void onCheckTLS()}>Запустить проверку</Button></Card></>;
}
