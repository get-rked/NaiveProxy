import React,{useEffect,useMemo,useState} from "react";
import {Alert,Button,Card,Select,Space,Typography,message,Tag,Input} from "antd";
import {SaveOutlined,GlobalOutlined,ReloadOutlined,CodeOutlined} from "@ant-design/icons";
import {$,post} from "../../shared/api";
import {waitForOperation} from "../../shared/operations";
import type {Conn} from "../../shared/models";
type DecoyState={domains:string[];sites:Record<string,string>};
const emptyHTML='<!doctype html>\n<html lang="ru">\n<head>\n<meta charset="utf-8">\n<meta name="viewport" content="width=device-width, initial-scale=1">\n<title>Welcome</title>\n</head>\n<body>\n<main><h1>Welcome</h1><p>It works.</p></main>\n</body>\n</html>';
export default function DecoySitesPage({connections}:{connections:Conn[]}){
 const [state,setState]=useState<DecoyState>({domains:[],sites:{}});
 const [domain,setDomain]=useState("");
 const [html,setHtml]=useState("");
 const [loading,setLoading]=useState(true),[saving,setSaving]=useState(false);
 const available=useMemo(()=>Array.from(new Set(connections.flatMap(c=>[c.domain,c.probe_domain].filter((v):v is string=>Boolean(v))))),[connections]);
 const load=async()=>{setLoading(true);try{const value=await $<DecoyState>("api/decoy");const next={domains:value.domains||[],sites:value.sites||{}};setState(next);const choices=next.domains.length?next.domains:available;const selected=choices.includes(domain)?domain:(choices[0]||"");setDomain(selected);setHtml(next.sites[selected]||emptyHTML)}catch(e){message.error(e instanceof Error?e.message:"Не удалось загрузить HTML-заглушки")}finally{setLoading(false)}};
 useEffect(()=>{void load()},[]);
 useEffect(()=>{if(domain)setHtml(state.sites[domain]||emptyHTML)},[domain]);
 const save=async()=>{if(!domain||!html.trim())return;setSaving(true);try{const op=await post<{operation_id:string}>("api/decoy/update",{domain,html});await waitForOperation(op.operation_id);message.success("HTML-заглушка для "+domain+" применена");await load()}catch(e){message.error(e instanceof Error?e.message:"Не удалось применить HTML-заглушку")}finally{setSaving(false)}};
 const domains=state.domains.length?state.domains:available;
 return <><div className="page-heading"><div><Typography.Title level={3}>Decoy-сайты</Typography.Title><Typography.Text type="secondary">Индивидуальные HTML-заглушки для DNS-записей</Typography.Text></div><Button icon={<ReloadOutlined/>} onClick={()=>void load()} loading={loading}>Обновить</Button></div>
 <Alert type="info" showIcon message="Отдельный сайт для каждой DNS-записи" description="Выберите домен подключения или Self-SNI и вставьте полный HTML-код. Заглушка будет опубликована только для выбранного имени."/>
 <Card title="DNS-запись" style={{marginTop:16,marginBottom:16}} loading={loading}>
 <Select style={{width:"100%"}} value={domain||undefined} options={domains.map(value=>({value,label:value}))} placeholder="Выберите DNS-запись" onChange={setDomain}/>
 <Space wrap style={{marginTop:12}}>{connections.map(c=><Tag key={c.id} icon={<GlobalOutlined/>} color="blue">{c.domain}</Tag>)}{connections.filter(c=>c.probe_domain).map(c=><Tag key={c.id+"-probe"} icon={<GlobalOutlined/>} color="purple">{c.probe_domain}</Tag>)}</Space>
 </Card>
 <Card title={<Space><CodeOutlined/>HTML-код сайта</Space>} loading={loading}>
 <Input.TextArea value={html} onChange={e=>setHtml(e.target.value)} autoSize={{minRows:16,maxRows:32}} spellCheck={false} style={{fontFamily:"ui-monospace,SFMono-Regular,Consolas,monospace",fontSize:12}} placeholder="Вставьте HTML-код страницы"/>
 <Typography.Paragraph type="secondary" style={{marginTop:10}}>Максимальный размер — 48 КБ. HTML, CSS и JavaScript публикуются как есть. Добавляйте только доверенный код.</Typography.Paragraph>
 <Button type="primary" icon={<SaveOutlined/>} loading={saving} disabled={!domain||!html.trim()} onClick={()=>void save()}>Сохранить и применить</Button>
 </Card></>;
}
