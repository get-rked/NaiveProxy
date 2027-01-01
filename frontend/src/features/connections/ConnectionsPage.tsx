import React,{useState} from "react";
import {Button,Card,Collapse,Descriptions,Form,Input,InputNumber,Modal,Radio,Space,Switch,Table,Tag,Typography} from "antd";
import {EditOutlined,SafetyCertificateOutlined} from "@ant-design/icons";
import type {ClientOptions,Status,Conn,ConnectionDiagnostics,ConnectionTLSDetails,ConnectionUpdate} from "../../shared/models";
type Props={status?:Status;connections:Conn[];diagnostic?:ConnectionDiagnostics;onCheckTLS:()=>void;onUpdateConnection:(values:ConnectionUpdate,progress:(label:string)=>void)=>Promise<boolean>};
const date=(v?:string)=>v?new Date(v).toLocaleString("ru-RU"):"—";
export function CertificateCard({title,data}:{title:string;data?:ConnectionTLSDetails}){
 if(!data)return <Card size="small" title={title}><Typography.Text type="secondary">Нажмите «Проверить TLS», чтобы получить данные сертификата.</Typography.Text></Card>;
 const statusColor=data.tls_valid?"success":data.status==="checking"?"processing":"error";
 return <Card size="small" title={<Space>{title}<Tag color={statusColor}>{data.tls_valid?"Сертификат действителен":data.status}</Tag></Space>}>
 <Descriptions size="small" column={1} bordered>
 <Descriptions.Item label="Домен">{data.domain}</Descriptions.Item>
 <Descriptions.Item label="Порт">{data.port}</Descriptions.Item>
 <Descriptions.Item label="IP-адреса">{data.resolved_ips?.join(", ")||"—"}</Descriptions.Item>
 <Descriptions.Item label="Subject">{data.subject||"—"}</Descriptions.Item>
 <Descriptions.Item label="SAN (DNS)">{data.dns_names?.join(", ")||"—"}</Descriptions.Item>
 <Descriptions.Item label="SAN (IP)">{data.ip_addresses?.join(", ")||"—"}</Descriptions.Item>
 <Descriptions.Item label="Issuer">{data.issuer||"—"}</Descriptions.Item>
 <Descriptions.Item label="Серийный номер">{data.serial_number||"—"}</Descriptions.Item>
 <Descriptions.Item label="Действует с">{date(data.not_before)}</Descriptions.Item>
 <Descriptions.Item label="Действует до">{date(data.not_after)}</Descriptions.Item>
 <Descriptions.Item label="Осталось дней">{data.days_remaining??"—"}</Descriptions.Item>
 <Descriptions.Item label="Версия TLS">{data.tls_version||"—"}</Descriptions.Item>
 <Descriptions.Item label="Шифр">{data.cipher_suite||"—"}</Descriptions.Item>
 <Descriptions.Item label="Алгоритм подписи">{data.signature_algorithm||"—"}</Descriptions.Item>
 <Descriptions.Item label="Алгоритм открытого ключа">{data.public_key_algorithm||"—"}</Descriptions.Item>
 <Descriptions.Item label="Версия сертификата">{data.certificate_version||"—"}</Descriptions.Item>
 <Descriptions.Item label="Email SAN">{data.email_addresses?.join(", ")||"—"}</Descriptions.Item>
 <Descriptions.Item label="Проверено">{date(data.checked_at)}</Descriptions.Item>
 {data.error&&<Descriptions.Item label="Ошибка"><Typography.Text type="danger">{data.error}</Typography.Text></Descriptions.Item>}
 </Descriptions>
 {data.chain?.length>0&&<Collapse style={{marginTop:12}} items={[{key:"chain",label:"Цепочка сертификатов ("+data.chain.length+")",children:<Space direction="vertical" style={{width:"100%"}}>{data.chain.map((cert,i)=><Card size="small" key={i} title={"Сертификат "+(i+1)}><Descriptions size="small" column={1}><Descriptions.Item label="Subject">{cert.subject}</Descriptions.Item><Descriptions.Item label="Issuer">{cert.issuer}</Descriptions.Item><Descriptions.Item label="Серийный номер">{cert.serial_number}</Descriptions.Item><Descriptions.Item label="SAN">{cert.dns_names?.join(", ")||"—"}</Descriptions.Item><Descriptions.Item label="Действует с">{date(cert.not_before)}</Descriptions.Item><Descriptions.Item label="Действует до">{date(cert.not_after)}</Descriptions.Item><Descriptions.Item label="Подпись">{cert.signature_algorithm}</Descriptions.Item><Descriptions.Item label="Открытый ключ">{cert.public_key_algorithm}</Descriptions.Item></Descriptions></Card>)}</Space>}]}/>}
 </Card>;
}
export default function ConnectionsPage({status,connections,diagnostic,onCheckTLS,onUpdateConnection}:Props){
 const [tlsOpen,setTlsOpen]=useState(false),[editOpen,setEditOpen]=useState(false);
 const [form]=Form.useForm();
 const rows=connections.map(c=>({key:c.id,domain:c.domain+":"+c.port,probe:c.probe_domain||"—",transport:c.protocols.join(" / "),ip:c.resolved_ips??[],state:status?.status==="configured"?"ready":"—"}));
 const h3=Form.useWatch("http3",form)==="true";
 const quic=Form.useWatch("quic",form) && h3;
 const openEdit=()=>{
 const c=status?.client;
 form.setFieldsValue({listen_port:status?.listen_port||connections[0]?.port||443,user_agent:c?.user_agent??"sing-box",keepalive:(c?.keepalive??-1)<0?null:c?.keepalive,mtu:c?.mtu||null,quic:c?.quic??false,bbr:c?.bbr??true,uot:status?.uot??false,tfo:status?.tfo??true,http3:status?.http3?"true":"false"});setEditOpen(true)};
 const [saving,setSaving]=useState(false),[phase,setPhase]=useState("");
 const save=async(v:ClientOptions & {listen_port:number;http3:string;uot:boolean;tfo:boolean})=>{
  if(saving)return;
  setSaving(true);setPhase("Сохранение…");
  try{
   const applied=await onUpdateConnection({listen_port:v.listen_port,client:{user_agent:(v.user_agent??"").trim(),keepalive:v.keepalive??-1,mtu:v.mtu??0,quic:v.http3==="true"&&v.quic,bbr:v.bbr},domain:status?.domain||connections[0]?.domain||"",uot:v.uot,tfo:v.tfo,http3:v.http3==="true"},setPhase);
   if(applied)setEditOpen(false);
  }finally{setSaving(false)}
 };
 return <><div className="page-heading"><div><Typography.Title level={3}>Домены и Self-SNI</Typography.Title><Typography.Text type="secondary">Проверка DNS и настройка SNI-профилей</Typography.Text></div></div>
 <Card className="atlas-table-card"><div className="atlas-table-toolbar"><div><strong>Настроенные подключения</strong><small>Домены, транспорт и TLS</small></div></div><Table scroll={{x:850}} rowKey="key" dataSource={rows} pagination={false} columns={[
 {title:"Домен подключения",dataIndex:"domain",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},
 {title:"Self-SNI / probe",dataIndex:"probe"},
 {title:"Транспорт",dataIndex:"transport",render:(v:string)=><Tag color="cyan">{v}</Tag>},
 {title:"IP подключения",dataIndex:"ip",render:(ips:string[])=>ips.length?<div style={{overflowWrap:"anywhere",whiteSpace:"normal",maxWidth:220}}>{ips.map(ip=><div key={ip}>{ip}</div>)}</div>:<Tag color="warning">DNS не ответил</Tag>},
 {title:"Статус",dataIndex:"state",render:(v:string)=><Tag color={v==="ready"?"success":"default"}>{v==="ready"?"Готово":v}</Tag>},
 {title:"Действия",width:180,render:()=> <Space wrap><Button size="small" icon={<SafetyCertificateOutlined/>} onClick={()=>{setTlsOpen(true);onCheckTLS()}}>TLS</Button><Button size="small" icon={<EditOutlined/>} onClick={openEdit}>Изменить</Button></Space>}
 ]} locale={{emptyText:"Домены ещё не добавлены"}}/></Card>
 <Modal title="Параметры TLS-сертификатов" open={tlsOpen} onCancel={()=>setTlsOpen(false)} footer={<Button onClick={onCheckTLS} icon={<SafetyCertificateOutlined/>}>Проверить повторно</Button>} width={760}>
 <Space direction="vertical" size={16} style={{width:"100%"}}>
 <CertificateCard title="Домен подключения" data={diagnostic?.connection}/>
 <CertificateCard title="Домен Probe Resistance" data={diagnostic?.probe}/>
 </Space>
 </Modal>
 <Modal title="Изменить подключение" open={editOpen} closable={!saving} keyboard={!saving} maskClosable={!saving}
  confirmLoading={saving} cancelButtonProps={{disabled:saving}} onCancel={()=>{if(!saving)setEditOpen(false)}}
  onOk={()=>{if(!saving)form.submit()}} okText={saving?phase:"Применить изменения"} width={560} styles={{body:{maxHeight:"65vh",overflowY:"auto",paddingRight:8}}}>
 <Form form={form} disabled={saving} layout="vertical" onValuesChange={v=>{if(v.http3==="false") form.setFieldValue("quic",false)}} onFinish={save}>
 <Typography.Paragraph type="secondary">Изменение DNS-записей доступно только через CLI.</Typography.Paragraph>
 <Form.Item name="http3" label="Тип подключения" rules={[{required:true}]}><Radio.Group className="atlas-choice-group"><Radio value="false"><span><strong>HTTPS / HTTP/2</strong><small>Подключение по TCP и TLS</small></span></Radio><Radio value="true"><span><strong>HTTP/2 + HTTP/3</strong><small>Дополнительная поддержка QUIC</small></span></Radio></Radio.Group></Form.Item>
 <Form.Item name="listen_port" label="Порт подключения" extra="Общий порт прокси и панели. При смене порта обновите ссылки и подписки. Заранее разрешите новый порт в firewall провайдера." rules={[{required:true,type:"integer",min:1,max:65535,message:"Введите целое число от 1 до 65535"},{validator:(_,v)=>v===80||v===8787?Promise.reject(new Error("Порты 80 и 8787 зарезервированы")):Promise.resolve()}]}>
  <InputNumber controls={false} inputMode="numeric" style={{width:"100%"}} placeholder="443"/>
 </Form.Item>
 <Form.Item name="uot" label="UDP over TCP (UoT v2)" valuePropName="checked" extra="UDP через прокси только для разрешённых адресов и портов."><Switch aria-label="UDP over TCP (UoT v2)" /></Form.Item>
 <Form.Item name="tfo" label="TCP Fast Open (TFO)" valuePropName="checked" extra="Для TCP при поддержке клиента и ОС. После сохранения обновите подписку или импортируйте профиль заново."><Switch aria-label="TCP Fast Open (TFO)" /></Form.Item>
 <Typography.Title level={5}>Профиль sing-box</Typography.Title>
 <Form.Item name="user_agent" label="User-Agent" extra="Оставьте пустым, чтобы убрать заданный заголовок." rules={[{pattern:/^[ -~]*$/,message:"Используйте печатные символы ASCII"}]}>
 <Input maxLength={256} allowClear placeholder="По умолчанию клиента"/>
 </Form.Item>
 <Form.Item name="quic" label="HTTP/3 в подписке" valuePropName="checked" extra={h3?"Для QUIC нужен доступ к UDP-порту сервера.":"Сначала включите HTTP/2 + HTTP/3."}>
 <Switch disabled={!h3} aria-label="HTTP/3 в подписке"/>
 </Form.Item>
 <Form.Item name="bbr" label="QUIC BBR" valuePropName="checked" extra="Для профилей HTTP/3. При выключении алгоритм выбирает клиент.">
 <Switch disabled={!h3} aria-label="QUIC BBR"/>
 </Form.Item>
 <Form.Item name="keepalive" label="TCP Keep Alive, секунды" extra={quic?"Применяется только к профилям HTTP/2.":"Время простоя до первой проверки. 0 — отключить, пусто — автоматически."} rules={[{type:"integer",min:0,max:86400,message:"Введите целое число от 0 до 86400"}]}>
 <InputNumber controls={false} style={{width:"100%"}} placeholder="Автоматически"/>
 </Form.Item>
 <Form.Item name="mtu" label="MTU клиентского TUN, байты" extra="1280–9000. Пустое поле оставляет выбор клиенту." rules={[{type:"integer",min:1280,max:9000,message:"Введите целое число от 1280 до 9000"}]}>
 <InputNumber controls={false} style={{width:"100%"}} placeholder="Автоматически"/>
 </Form.Item>
 <Typography.Text type="secondary">Клиентские параметры не требуют перезапуска. При изменении серверных настроек панель проверит доступность Caddy.</Typography.Text>
 </Form>
 </Modal>
 </>;
}
