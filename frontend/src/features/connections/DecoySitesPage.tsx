import React,{useEffect,useMemo,useRef,useState} from "react";
import {Alert,Button,Card,Select,Space,Typography,Tag} from "antd";
import {SaveOutlined,GlobalOutlined,ReloadOutlined,UploadOutlined} from "@ant-design/icons";
import {$,postForm} from "../../shared/api";
import {waitForOperation} from "../../shared/operations";
import type {Conn} from "../../shared/models";
type DecoyState={domains:string[];sites:Record<string,string>};
const maxSize=2*1024*1024;
export default function DecoySitesPage({connections}:{connections:Conn[]}){
 const [state,setState]=useState<DecoyState>({domains:[],sites:{}});
 const [domain,setDomain]=useState("");
 const [file,setFile]=useState<File>();
 const [loading,setLoading]=useState(true),[saving,setSaving]=useState(false);
 const [loadError,setLoadError]=useState(""),[saveError,setSaveError]=useState(""),[status,setStatus]=useState("");
 const selectedDomain=useRef("");
 const fileInput=useRef<HTMLInputElement>(null);
 const available=useMemo(()=>Array.from(new Set(connections.flatMap(c=>[c.domain,c.probe_domain].filter((v):v is string=>Boolean(v))))),[connections]);
 const clearFile=()=>{setFile(undefined);if(fileInput.current)fileInput.current.value=""};
 const load=async(preferred=selectedDomain.current)=>{
  setLoading(true);setLoadError("");
  try{
   const value=await $<DecoyState>("api/decoy");
   const next={domains:value.domains||[],sites:value.sites||{}};
   setState(next);
   const choices=next.domains.length?next.domains:available;
   const selected=choices.includes(preferred)?preferred:(choices[0]||"");
   selectedDomain.current=selected;setDomain(selected);
   return next;
  }catch(e){setLoadError(e instanceof Error?e.message:"Не удалось загрузить HTML-заглушки");return undefined}
  finally{setLoading(false)}
 };
 useEffect(()=>{void load()},[]);
 const chooseFile=(chosen?:File)=>{
  setSaveError("");setStatus("");setFile(undefined);
  if(!chosen)return;
  if(chosen.name!=="index.html"||chosen.size===0||chosen.size>maxSize){
   setSaveError("Выберите непустой файл index.html размером не более 2 МБ.");
   if(fileInput.current)fileInput.current.value="";
   return
  }
  setFile(chosen);
 };
 const save=async()=>{
  if(!domain||!file||saving||loading||loadError)return;
  const target=domain,selected=file;
  setSaving(true);setSaveError("");setStatus("Проверка и загрузка файла…");
  try{
   const source=new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(await selected.arrayBuffer());
   if(source.includes("\0"))throw new Error("HTML содержит недопустимые нулевые байты.");
   if(!source.trim())throw new Error("Файл HTML пуст.");
   const form=new FormData();form.append("domain",target);form.append("file",selected,selected.name);
   const op=await postForm<{operation_id:string}>("api/decoy/update",form);
   if(!/^[a-f0-9]{64}$/.test(op.operation_id))throw new Error("Сервер не вернул идентификатор операции.");
   setStatus("Файл принят. Проверяется публикация через HTTPS…");
   await waitForOperation(op.operation_id);
   const next=await load(target);
   if(next?.sites[target]!==source)throw new Error("Сохранённый HTML не совпадает с отправленным. Проверьте состояние сайта.");
   clearFile();setStatus("Файл index.html опубликован для "+target+".");
  }catch(e){setStatus("");setSaveError(e instanceof Error?e.message:"Не удалось применить HTML-заглушку")}
  finally{setSaving(false)}
 };
 const domains=state.domains.length?state.domains:available;
 return <><div className="page-heading"><div><Typography.Title level={3}>Decoy-сайты</Typography.Title><Typography.Text type="secondary">Индивидуальные HTML-заглушки для DNS-записей</Typography.Text></div><Button icon={<ReloadOutlined/>} onClick={()=>void load()} loading={loading} disabled={saving}>Обновить</Button></div>
 <Alert type="info" showIcon message="Отдельный сайт для каждой DNS-записи" description="Выберите домен подключения или Self-SNI и загрузите файл index.html. Заглушка будет опубликована только для выбранного имени."/>
 {loadError&&<Alert type="error" showIcon message={loadError} style={{marginTop:12}}/>}
 <Card title="DNS-запись" style={{marginTop:16,marginBottom:16}} loading={loading}>
 <Select style={{width:"100%"}} value={domain||undefined} options={domains.map(value=>({value,label:value}))} placeholder="Выберите DNS-запись" disabled={saving||!!loadError} onChange={value=>{selectedDomain.current=value;setDomain(value);clearFile();setSaveError("");setStatus("")}}/>
 <Space wrap style={{marginTop:12}}>{connections.map(c=><a key={c.id} href={"https://"+c.domain+":"+c.port+"/"} target="_blank" rel="noopener noreferrer" aria-label={"Открыть "+c.domain+" в новой вкладке"}><Tag icon={<GlobalOutlined/>} color="blue" style={{cursor:"pointer"}}>{c.domain}</Tag></a>)}{connections.filter(c=>c.probe_domain).map(c=><a key={c.id+"-probe"} href={"https://"+c.probe_domain+"/"} target="_blank" rel="noopener noreferrer" aria-label={"Открыть "+c.probe_domain+" в новой вкладке"}><Tag icon={<GlobalOutlined/>} color="purple" style={{cursor:"pointer"}}>{c.probe_domain}</Tag></a>)}</Space>
 </Card>
 <Card title={<Space><UploadOutlined/>Загрузка index.html</Space>} loading={loading}>
 <Space direction="vertical" size="middle" style={{width:"100%"}}>
 <Typography.Text type="secondary">{domain&&state.sites[domain]!==undefined?"Сейчас используется собственный index.html":"Сейчас используется стандартная заглушка"}</Typography.Text>
 <input ref={fileInput} type="file" accept=".html,text/html" aria-label="Выберите index.html" style={{display:"none"}} disabled={saving||!!loadError} onChange={e=>chooseFile(e.target.files?.[0])}/>
 <Space wrap><Button icon={<UploadOutlined/>} disabled={saving||!!loadError||!domain} onClick={()=>fileInput.current?.click()}>Выбрать файл</Button>{file&&<><Typography.Text>{file.name} · {(file.size/1024).toFixed(1)} КБ</Typography.Text><Button type="text" disabled={saving} onClick={()=>{clearFile();setSaveError("");setStatus("")}}>Удалить</Button></>}</Space>
 <Typography.Text type="secondary">Только index.html в UTF-8, до 2 МБ. CSS можно встроить в HTML; JavaScript блокируется политикой безопасности. Дополнительные локальные файлы не загружаются.</Typography.Text>
 {saveError&&<Alert type="error" showIcon message={saveError}/>}
 {status&&<Alert type={saving?"info":"success"} showIcon message={status}/>}
 <Button type="primary" icon={<SaveOutlined/>} loading={saving} disabled={!domain||!file||loading||!!loadError} onClick={()=>void save()}>Сохранить и применить</Button>
 </Space>
 </Card></>;
}
