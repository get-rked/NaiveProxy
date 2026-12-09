import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,Input,Select,Space,Typography,message,Tag} from "antd";
import {SaveOutlined,GlobalOutlined,ReloadOutlined} from "@ant-design/icons";
import {$,post} from "../../shared/api";
import {waitForOperation} from "../../shared/operations";
import type {Conn} from "../../shared/models";
type Decoy={mode:"static"|"reverse_proxy"|"redirect"|"respond";title:string;upstream:string;redirect:string};
const defaults:Decoy={mode:"static",title:"Welcome",upstream:"",redirect:""};
export default function DecoySitesPage({connections}:{connections:Conn[]}){
 const [form]=Form.useForm<Decoy>();
 const [loading,setLoading]=useState(true),[saving,setSaving]=useState(false),[mode,setMode]=useState<Decoy["mode"]>("static");
 const load=async()=>{setLoading(true);try{const value=await $<Decoy>("api/decoy");form.setFieldsValue({...defaults,...value});setMode(value.mode)}catch(e){message.error(e instanceof Error?e.message:"Не удалось загрузить настройки Decoy")}finally{setLoading(false)}};
 useEffect(()=>{void load()},[]);
 const save=async(value:Decoy)=>{setSaving(true);try{const accepted=await post<{operation_id:string}>("api/decoy/update",value);await waitForOperation(accepted.operation_id);message.success("Настройки Decoy-сайта применены");await load()}catch(e){message.error(e instanceof Error?e.message:"Не удалось применить настройки Decoy")}finally{setSaving(false)}};
 return <><div className="page-heading"><div><Typography.Title level={3}>Decoy-сайты</Typography.Title><Typography.Text type="secondary">Настройка сайта-заглушки для DNS-имён прокси</Typography.Text></div><Button icon={<ReloadOutlined/>} onClick={()=>void load()} loading={loading}>Обновить</Button></div>
 <Alert type="info" showIcon message="Один сайт-заглушка для домена подключения и Self-SNI" description="Текущая конфигурация NaiveProxy использует общий decoy-обработчик. Выбранный сайт будет обслуживать обычные HTTP-запросы к домену подключения и probe-домену; прокси-трафик останется в обработчике forward proxy."/>
 <Card title="DNS-имена, обслуживаемые заглушкой" style={{marginTop:16,marginBottom:16}}>
 <Space direction="vertical" style={{width:"100%"}}>{connections.map(c=><div key={c.id} className="decoy-domain"><GlobalOutlined/><span><b>{c.domain}</b><small>Домен подключения</small></span><Tag color="blue">A / AAAA</Tag></div>)}{connections.map(c=>c.probe_domain&&<div key={c.id+"-probe"} className="decoy-domain"><GlobalOutlined/><span><b>{c.probe_domain}</b><small>Self-SNI / Probe Resistance</small></span><Tag color="purple">A / AAAA</Tag></div>)}</Space>
 </Card>
 <Card title="Параметры сайта-заглушки" loading={loading}>
 <Form form={form} layout="vertical" initialValues={defaults} onFinish={save} disabled={saving}>
 <Form.Item name="mode" label="Тип сайта" rules={[{required:true}]}><Select onChange={value=>setMode(value)} options={[{value:"static",label:"Встроенный статический сайт"},{value:"reverse_proxy",label:"Показывать внешний HTTPS-сайт"},{value:"redirect",label:"Перенаправлять на другой HTTPS-сайт"},{value:"respond",label:"Нейтральный ответ 404"}]}/></Form.Item>
 {mode==="static"&&<Form.Item name="title" label="Заголовок сайта" rules={[{required:true,max:80}]}><Input maxLength={80} placeholder="Welcome"/></Form.Item>}
 {mode==="reverse_proxy"&&<Form.Item name="upstream" label="Адрес внешнего сайта" rules={[{required:true,type:"url",pattern:/^https:\/\//,message:"Укажите HTTPS URL"}]}><Input placeholder="https://example.com"/></Form.Item>}
 {mode==="redirect"&&<Form.Item name="redirect" label="Адрес перенаправления" rules={[{required:true,pattern:/^https:\/\//,message:"Укажите HTTPS URL"}]}><Input placeholder="https://example.com"/></Form.Item>}
 <Typography.Paragraph type="secondary">После сохранения менеджер проверит конфигурацию Caddy, обновит сайт и перезапустит службу. Если проверка не пройдёт, изменение не будет считаться успешным.</Typography.Paragraph>
 <Button type="primary" htmlType="submit" icon={<SaveOutlined/>} loading={saving}>Сохранить и применить</Button>
 </Form>
 </Card></>;
}
