import React from "react";
import {Alert,Button,Card,Col,Descriptions,Form,Input,Row,Select,Tag,Typography} from "antd";
import {SafetyCertificateOutlined,ReloadOutlined} from "@ant-design/icons";
import type {Status,Conn,ConnectionDiagnostics,ConnectionUpdate} from "../../shared/models";

type Props={status?:Status;connections:Conn[];diagnostic?:ConnectionDiagnostics;onCheckTLS:()=>Promise<void>;onUpdateConnection:(values:ConnectionUpdate)=>Promise<void>};

export default function ConnectionsPage({status,connections,diagnostic,onCheckTLS,onUpdateConnection}:Props) {\n const [checking,setChecking]=React.useState(false),[saving,setSaving]=React.useState(false);\n async function checkTLS(){setChecking(true);try{await onCheckTLS()}finally{setChecking(false)}}\n async function saveConnection(values:ConnectionUpdate){setSaving(true);try{await onUpdateConnection(values)}finally{setSaving(false)}}
 const domain=connections[0]?.domain||status?.domain||"—";
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>Домены и Self-SNI</Typography.Title><Typography.Text type="secondary">Домен подключения, транспорт и проверка TLS</Typography.Text></div><Button icon={<ReloadOutlined/>} loading={checking} onClick={()=>void checkTLS()}>Проверить TLS</Button></div>
  <Alert className="section-alert" type="info" showIcon message="Один основной домен подключения" description="Домен должен разрешаться в IP этого сервера. Перед применением изменений менеджер проверяет конфигурацию и доступность TLS."/>
  <Row gutter={[16,16]}>
   <Col xs={24} xl={12}>
    <Card title="Текущее подключение" extra={status?.status==="configured"?<Tag color="success">Настроено</Tag>:<Tag>Не настроено</Tag>}>
     <Descriptions column={1} size="small"><Descriptions.Item label="DNS-домен">{domain}</Descriptions.Item><Descriptions.Item label="Порт">{connections[0]?.port||status?.listen_port||"—"}</Descriptions.Item><Descriptions.Item label="Транспорт">{connections[0]?.protocols?.join(" + ")||(status?(status.http3?"HTTP/2 + HTTP/3":"HTTPS / HTTP/2"):"—")}</Descriptions.Item></Descriptions>
    </Card>
    <Card title="Проверка TLS" className="connection-tls-card">
     {diagnostic?<><div className="tls-result-head">{diagnostic.tls_valid?<Tag color="success">Сертификат действителен</Tag>:<Tag color="warning">Требуется внимание</Tag>}<Typography.Text type="secondary">{diagnostic.checked_at||""}</Typography.Text></div>
      <Descriptions column={1} size="small"><Descriptions.Item label="DNS">{diagnostic.resolved_ips?.join(", ")||"—"}</Descriptions.Item><Descriptions.Item label="TLS">{diagnostic.tls_version||"—"}</Descriptions.Item><Descriptions.Item label="Шифр">{diagnostic.cipher_suite||"—"}</Descriptions.Item><Descriptions.Item label="Субъект">{diagnostic.subject||"—"}</Descriptions.Item><Descriptions.Item label="Издатель">{diagnostic.issuer||"—"}</Descriptions.Item><Descriptions.Item label="Действителен до">{diagnostic.not_after||"—"}</Descriptions.Item><Descriptions.Item label="Осталось дней">{diagnostic.days_remaining}</Descriptions.Item></Descriptions>
      {diagnostic.error&&<Alert type="warning" showIcon message={diagnostic.error}/>}
     </>:<Typography.Text type="secondary">Нажмите «Проверить TLS», чтобы получить сведения о DNS и сертификате.</Typography.Text>}
     <Button icon={<SafetyCertificateOutlined/>} style={{marginTop:14}} loading={checking} onClick={()=>void checkTLS()}>Запустить проверку</Button>
    </Card>
   </Col>
   <Col xs={24} xl={12}>
    <Card title="Изменить подключение">
     <Form layout="vertical" initialValues={{domain:status?.domain,http3:status?.http3?"true":"false"}} onFinish={values=>void saveConnection({domain:values.domain,http3:values.http3==="true"})} key={status?.domain+String(status?.http3)}>
      <Form.Item name="domain" label="DNS-домен" rules={[{required:true,message:"Укажите домен"},{type:"string",max:253,message:"Слишком длинное имя домена"},{pattern:/^(?=.{4,253}$)(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,63}\.?$/,message:"Введите корректное доменное имя"}]}><Input placeholder="proxy.example.com"/></Form.Item>
      <Form.Item name="http3" label="Транспорт"><Select options={[{value:"false",label:"HTTPS / HTTP/2"},{value:"true",label:"HTTP/2 + HTTP/3"}]}/></Form.Item>
      <Button type="primary" htmlType="submit" loading={saving} disabled={saving}>Применить изменения</Button>
     </Form>
    </Card>
   </Col>
  </Row>
 </>;
}
