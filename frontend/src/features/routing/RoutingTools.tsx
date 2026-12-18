import React,{useEffect,useRef,useState} from "react";
import {Alert,Button,Collapse,Input,Space,Typography} from "antd";
import {post} from "../../shared/api";
import {saveJson} from "../../shared/saveJson";
import {actions,parseExport,shadowedRules,type EditorRouting} from "./routingRules";

type Result={profile:unknown;prediction:{action:string;reason:string;partial:boolean}};
type Props={cfg:EditorRouting;busy:boolean;onDraft:(value:EditorRouting)=>void};
const preview=(settings:EditorRouting,target:string)=>post<Result>("api/routing/preview",{settings,target});

export default function RoutingTools({cfg,busy,onDraft}:Props){
 const [target,setTarget]=useState(""),[result,setResult]=useState<Result>(),[error,setError]=useState("");
 const [pending,setPending]=useState(false);
 const chooser=useRef<HTMLInputElement>(null),version=useRef(0);
 useEffect(()=>{version.current++;setResult(undefined);setError("");setPending(false)},[cfg,target]);
 const run=async(file?:File)=>{
  const id=++version.current;
  setPending(true);setError("");setResult(undefined);
  try{
   if(file&&file.size>96*1024)throw Error("Файл больше 96 КиБ");
   const draft=file?parseExport(await file.text()):cfg;
   const response=await preview(draft,file?"":target.trim());
   if(id!==version.current)return;
   if(file)onDraft(draft);else setResult(response);
  }catch(e){if(id===version.current)setError(e instanceof Error?e.message:"Не удалось проверить настройки")}
  finally{if(id===version.current)setPending(false)}
 };
 const notes=shadowedRules(cfg.rules);
 const prediction=result?.prediction;
 const action=actions.find(a=>a.value===prediction?.action);
 return <Space direction="vertical" style={{width:"100%"}} size="middle">
  <Space wrap>
   <Button disabled={busy||pending} onClick={()=>chooser.current?.click()}>Импорт в черновик</Button>
   <input type="file" ref={chooser} hidden accept=".json,application/json" onChange={event=>{const file=event.target.files?.[0];event.target.value="";if(file)void run(file)}}/>
   <Button onClick={()=>saveJson("routing.json",JSON.stringify(cfg,null,2))}>Экспорт правил и DNS</Button>
  </Space>
  {notes.length>0&&<Alert showIcon type="warning" message={notes.join(" ")}/>}
  <Space wrap>
   <Input aria-label="Домен или IP для проверки" style={{width:250,maxWidth:"100%"}} placeholder="Домен или IP-адрес" value={target} onChange={e=>setTarget(e.target.value)} onPressEnter={()=>{if(!busy&&!pending)void run()}}/>
   <Button disabled={busy} loading={pending} onClick={()=>void run()}>{target.trim()?"Проверить маршрут TCP":"Проверить конфигурацию"}</Button>
  </Space>
  {error&&<Alert showIcon type="error" message={error}/>}
  {result&&<>
   <Alert showIcon type={prediction?.partial?"warning":"success"} message={action?action.label+" · "+prediction?.reason:"Конфигурация сформирована"}
    description={prediction?.partial?"Предварительная оценка. Более раннее правило может зависеть от DNS, GeoIP или клиентского набора доменов.":undefined}/>
   <Collapse items={[{key:"profile",label:"Предпросмотр правил и DNS sing-box",children:<>
    <Typography.Paragraph type="secondary">Без учётных данных. Адрес подписки заменён на proxy.invalid. Проверка не выполняет запросы к указанному адресу.</Typography.Paragraph>
    <pre style={{maxHeight:360,overflow:"auto",whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{JSON.stringify(result.profile,null,2)}</pre>
   </>}]}/>
  </>}
 </Space>
}
