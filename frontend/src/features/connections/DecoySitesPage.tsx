import React,{useEffect,useMemo,useRef,useState} from "react";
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
 const [loadError,setLoadError]=useState("");
 const selectedDomain=useRef("");
 const available=useMemo(()=>Array.from(new Set(connections.flatMap(c=>[c.domain,c.probe_domain].filter((v):v is string=>Boolean(v))))),[connections]);
 const load=async(preferred=selectedDomain.current)=>{
  setLoading(true);setLoadError("");
  try{
   const value=await $<DecoyState>("api/decoy");
   const next={domains:value.domains||[],sites:value.sites||{}};
   setState(next);
   const choices=next.domains.length?next.domains:available;
   const selected=choices.includes(preferred)?preferred:(choices[0]||"");
   selectedDomain.current=selected;setDomain(selected);setHtml(next.sites[selected]??emptyHTML);
   return next;
  }catch(e){const error=e instanceof Error?e.message:"Не удалось загрузить HTML-заглушки";setLoadError(error);message.error(error);return undefined}
  finally{setLoading(false)}
 };
 useEffect(()=>{void load()},[]);
 const save=async()=>{
  if(!domain||!html.trim()||saving||loading||loadError)return;
  if(new TextEncoder().encode(html).length>48*1024){message.error("Размер HTML превышает 48 КБ");return}
  const target=domain,source=html;
  setSaving(true);
  try{
   const op=await post<{operation_id:string}>("api/decoy/update",{domain:target,html:source});
   await waitForOperation(op.operation_id);
   const next=await load(target);
   if(next?.sites[target]!==source)throw new Error("Сохранённый HTML не совпадает с отправленным. Проверьте состояние сайта.");
   message.success("HTML-заглушка для "+target+" применена");
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось применить HTML-заглушку")}
  finally{setSaving(false)}
 };
 const domains=state.domains.length?state.domains:available;
 return <><div className="page-heading"><div><Typography.Title level={3}>Decoy-сайты</Typography.Title><Typography.Text type="secondary">Индивидуальные HTML-заглушки для DNS-записей</Typography.Text></div><Button icon={<ReloadOutlined/>} onClick={()=>void load()} loading={loading} disabled={saving}>Обновить</Button></div>
 <Alert type="info" showIcon message="Отдельный сайт для каждой DNS-записи" description="Выберите домен подключения или Self-SNI и вставьте полный HTML-код. Заглушка будет опубликована только для выбранного имени."/>
 {loadError&&<Alert type="error" showIcon message={loadError} style={{marginTop:12}}/>}
 <Card title="DNS-запись" style={{marginTop:16,marginBottom:16}} loading={loading}>
 <Select style={{width:"100%"}} value={domain||undefined} options={domains.map(value=>({value,label:value}))} placeholder="Выберите DNS-запись" disabled={saving||!!loadError} onChange={value=>{selectedDomain.current=value;setDomain(value);setHtml(state.sites[value]??emptyHTML)}}/>
 <Space wrap style={{marginTop:12}}>{connections.map(c=><a key={c.id} href={"https://"+c.domain+"/"} target="_blank" rel="noopener noreferrer" aria-label={"Открыть "+c.domain+" в новой вкладке"}><Tag icon={<GlobalOutlined/>} color="blue" style={{cursor:"pointer"}}>{c.domain}</Tag></a>)}{connections.filter(c=>c.probe_domain).map(c=><a key={c.id+"-probe"} href={"https://"+c.probe_domain+"/"} target="_blank" rel="noopener noreferrer" aria-label={"Открыть "+c.probe_domain+" в новой вкладке"}><Tag icon={<GlobalOutlined/>} color="purple" style={{cursor:"pointer"}}>{c.probe_domain}</Tag></a>)}</Space>
 </Card>
 <Card title={<Space><CodeOutlined/>HTML-код сайта</Space>} loading={loading}>
 <Input.TextArea disabled={saving||!!loadError} value={html} onChange={e=>setHtml(e.target.value)} autoSize={{minRows:16,maxRows:32}} spellCheck={false} style={{fontFamily:"ui-monospace,SFMono-Regular,Consolas,monospace",fontSize:12}} placeholder="Вставьте HTML-код страницы"/>
 <Typography.Paragraph type="secondary" style={{marginTop:10}}>Максимальный размер — 48 КБ. HTML, CSS и JavaScript публикуются как есть. Добавляйте только доверенный код.</Typography.Paragraph>
 <Button type="primary" icon={<SaveOutlined/>} loading={saving} disabled={!domain||!html.trim()||loading||!!loadError} onClick={()=>void save()}>Сохранить и применить</Button>
 </Card></>;
}
