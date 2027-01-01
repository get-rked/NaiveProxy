import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Descriptions,Progress,Tag,Typography,message,Modal,Form,Input} from "antd";
import {$,post} from "../../shared/api";
type Release={target_branch?:string;installed:{commit:string;branch:string;caddy:string;forwardproxy:string};latest:string;available:boolean;relation:string;checked_at:string;error?:string};
type State={release:Release;checking?:boolean;job:{status:string;stage?:string;commit?:string;at?:number}};
export default function UpdatesPage(){
 const [state,setState]=useState<State>(),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const [commit,setCommit]=useState(""),[installing,install]=useState(false);
 const [credentials]=Form.useForm();
 const [geo,setGeo]=useState<{name:string;ready:boolean;updated_at?:string;database_at?:string}[]>([]);
 useEffect(()=>{void $<{databases:typeof geo}>("api/routing/geo").then(v=>setGeo(v.databases)).catch(()=>undefined)},[]);
 const load=async()=>{try{setState(await $<State>("api/updates"));setError("")}catch(e){setError(e instanceof Error?e.message:"Состояние недоступно")}};
 useEffect(()=>{void load();const t=window.setInterval(()=>void load(),5000);return()=>window.clearInterval(t)},[]);
 const check=async()=>{setBusy(true);try{await post("api/updates/check",{});await load()}catch(e){message.error(e instanceof Error?e.message:"Ошибка проверки")}finally{setBusy(false)}};

 const r=state?.release,j=state?.job;
 const canInstall=r?.available&&r.relation==="ahead"&&!r.error&&r.installed.branch==="refs/heads/"+r.target_branch&&!busy&&!state?.checking&&j?.status!=="running"&&j?.status!=="unknown";
 const start=async (values:{password:string;code?:string})=>{
  if(!canInstall||commit!==r?.latest){message.error("Проверьте доступную версию заново");return}
  install(true);
  try{
   await post("api/updates/install",{commit,...values});
   message.success("Установщик запущен. Этапы появятся в последней операции.");
   setCommit("");await load();
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось подтвердить запуск")}
  finally{credentials.resetFields();install(false)}
 };
 const stages:Record<string,{label:string;percent:number}>={verify:{label:"Проверка версии",percent:5},download:{label:"Загрузка установщика",percent:10},dependencies:{label:"Подготовка зависимостей",percent:15},caddy:{label:"Сборка Caddy",percent:30},panel:{label:"Сборка панели и Manager Bridge",percent:50},backup:{label:"Создание резервной копии",percent:65},apply:{label:"Применение файлов",percent:75},health:{label:"Проверка работоспособности",percent:90},commit:{label:"Фиксация транзакции",percent:98},complete:{label:"Завершено",percent:100}};
 const stage=stages[j?.stage||""];
 return <><div className="page-heading"><div><Typography.Title level={3}>Центр обновлений</Typography.Title><Typography.Text type="secondary">Проверка при входе в панель и вручную</Typography.Text></div><Button loading={busy||state?.checking} onClick={()=>void check()}>Проверить обновления</Button></div>
 {error&&<Alert type="warning" showIcon message={error} style={{marginBottom:16}}/>}
 {r?.installed.commit && r.latest && r.latest!==r.installed.commit && /^[a-f0-9]{40}$/.test(r.latest)&&/^[a-f0-9]{40}$/.test(r.installed.commit)&&<Typography.Paragraph><a target="_blank" rel="noopener noreferrer" href={"https://github.com/get-rked/NaiveProxy/compare/"+r.installed.commit+"..."+r.latest}>Сравнить установленную и доступную версии</a></Typography.Paragraph>}
 {r?.error&&<Alert type="warning" showIcon message={r.error} style={{marginBottom:16}}/>}
 <Card title="Компоненты"><Descriptions bordered column={1} size="small"><Descriptions.Item label="Коммит установленной панели">{r?.installed.commit||"Не определён"}</Descriptions.Item><Descriptions.Item label="Источник">{r?.installed.branch||"Не определён"}</Descriptions.Item><Descriptions.Item label="Caddy (версия сборки)">{r?.installed.caddy||"—"}</Descriptions.Item><Descriptions.Item label="Forwardproxy (коммит сборки)">{r?.installed.forwardproxy||"—"}</Descriptions.Item><Descriptions.Item label="Ветка обновлений">{r?.target_branch||r?.installed.branch||"main"}</Descriptions.Item><Descriptions.Item label="Последний коммит ветки обновлений">{r?.latest||"—"}</Descriptions.Item><Descriptions.Item label="Проверено">{r?.checked_at&&!r.checked_at.startsWith("0001")?new Date(r.checked_at).toLocaleString():"—"}</Descriptions.Item><Descriptions.Item label="Доступность">{state?.checking?<Tag color="blue">Проверяется</Tag>:r?.available?<Tag color="green">Доступно обновление</Tag>:<Tag>Нет подтверждённого обновления</Tag>}</Descriptions.Item>{geo.map(db=><Descriptions.Item key={db.name} label={db.name}>{db.ready?"Готова":"Недоступна"}{db.updated_at?" · "+new Date(db.updated_at).toLocaleString():""}</Descriptions.Item>)}</Descriptions>
 <div style={{marginTop:16}}><Button type="primary" loading={installing} disabled={!canInstall} onClick={()=>setCommit(r?.latest||"")}>Обновить сервер</Button></div>
 {r?.available&&r.installed.branch!=="refs/heads/"+r.target_branch&&<Alert type="warning" message="Переход между ветками выполняется через CLI."/>}</Card>
 <Modal open={!!commit} title="Обновление сервера" onCancel={()=>{credentials.resetFields();setCommit("")}} closable={!installing} maskClosable={false} cancelButtonProps={{disabled:installing}} okText="Установить" cancelText="Отмена" confirmLoading={installing} onOk={()=>credentials.submit()}>
  <p>Будет установлен коммит {commit.slice(0,12)} из ветки {r?.target_branch}. При перезапуске служб соединение может прерваться.</p>
  <Form form={credentials} layout="vertical" disabled={installing} onFinish={start}>
   <Form.Item name="password" label="Пароль администратора" rules={[{required:true}]}><Input.Password autoComplete="current-password"/></Form.Item>
   <Form.Item name="code" label="Новый код TOTP, если включён"><Input autoComplete="one-time-code" maxLength={6}/></Form.Item>
  </Form>
 </Modal>
 <Card title="Последняя операция" style={{marginTop:16}}><Typography.Paragraph>Статус: <Tag color={j?.status==="succeeded"?"green":j?.status==="failed"||j?.status==="interrupted"?"red":"blue"}>{j?.status||"—"}</Tag></Typography.Paragraph>{j?.commit&&<Typography.Paragraph>Коммит: {j.commit}</Typography.Paragraph>}{stage&&<><Typography.Paragraph>{stage.label}</Typography.Paragraph><Progress percent={stage.percent} status={j?.status==="running"?"active":j?.status==="succeeded"?"success":"exception"} showInfo={false}/></>}<Alert type="info" showIcon message="Во время обновления панель и прокси могут кратковременно перезапуститься. Установщик создаёт резервную копию перед изменением файлов."/></Card>
 </>;
}
