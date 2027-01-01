import React,{useState} from "react";
import {Button,Input,Modal,Select,Space,Table,message} from "antd";
import { $,post } from "../shared/api";
import {waitForOperation} from "../shared/operations";
import type {PanelUser} from "../shared/models";
import {currentProxyPassword} from "../features/users/userDirectory";
import {pack,unpack,type PortableAccount} from "../shared/portable";

export default function Transfer({users,refresh,exits}:{users:PanelUser[];refresh:()=>void;exits:string[]}){
 const [rows,preview]=useState<PortableAccount[]>([]);
 const [phrase,secret]=useState(""),[busy,lock]=useState(false),[status,report]=useState("");
 const [selected,select]=useState<string[]>([]),[restoring,choose]=useState<string[]>([]);
 const clear=()=>{preview([]);choose([]);secret("")};
 const reason=(row:PortableAccount)=>users.some(u=>u.username===row.username)?"Уже существует":
   row.outbound&&!exits.includes(row.outbound)?"Нет маршрута":"";
 async function save(){
  lock(true);
  try{
   const accounts:PortableAccount[]=[];
   for(const username of selected){
    report("Экспорт · "+(accounts.length+1)+" / "+selected.length);
    const name=encodeURIComponent(username);
    const u=users.find(r=>r.username===username);
    if(!u)throw Error();
    const link=await $<{naive_link:string}>("api/users/"+name+"/edit");
    const route=await $<{current:string}>("api/users/targets?username="+name);
    accounts.push({username,password:currentProxyPassword(link.naive_link,username),outbound:route.current||"",
     expires_at:u.expires_at||"",traffic_limit_bytes:u.traffic_limit_bytes,disabled:u.disabled});
   }
   const data=await pack(accounts,phrase);
   const a=document.createElement("a");
   a.href=URL.createObjectURL(new Blob([data]));a.download="naiveproxy-accounts.npa";
   a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000);
   report("Архив подготовлен · "+accounts.length);
  }catch{report("Не удалось создать архив. Проверьте доступ к профилям и длину фразы.")}
  finally{lock(false);secret("")}
 }
 async function load(file:File){
  clear();lock(true);report("");
  try{
   if(file.size>1048576)throw Error();
   preview(await unpack(await file.arrayBuffer(),phrase));
  }catch{message.error("Неверная фраза, формат или целостность архива")}
  finally{lock(false)}
 }
 async function restore(){
  const list=rows.filter(r=>restoring.includes(r.username));
  if(!list.length||users.length+list.length>500||list.some(reason)){message.error("Проверьте выбранные записи и лимит пользователей");return}
  Modal.confirm({title:"Создать отключённые записи · "+list.length+"?",content:"Пароли, маршруты, сроки и лимиты сохранятся. Счётчики начнутся с нуля. Проверьте доступ перед включением.",okText:"Создать",cancelText:"Отмена",async onOk(){
   let n=0;
   lock(true);
   try{
    for(const row of list){
     report("Импорт · "+(n+1)+" / "+list.length);
     const job=await post<{operation_id:string}>("api/users/create",{username:row.username,password:row.password,
      expires_at:row.expires_at,traffic_limit_bytes:row.traffic_limit_bytes,outbound:row.outbound,disabled:true});
     await waitForOperation(job.operation_id);
     n++;
    }
    report("Создано · "+n);
   }catch{report("Создано · "+n+". Проверьте результат для "+list[n].username+" перед повтором.")}
   finally{clear();lock(false);refresh()}
  }});
 }
 return <div className="automation-stack">
  <section className="atlas-form-section"><h3>Парольная фраза архива</h3>
  <p>Перенос выбранных пользователей между серверами. Архив содержит пароли прокси. Шифрование и проверка выполняются в браузере. Без фразы восстановить данные невозможно.</p>
   <Input.Password placeholder="Фраза от 16 символов" autoComplete="new-password" value={phrase} maxLength={512} onChange={e=>secret(e.target.value)} disabled={busy}/>
  </section>
  <section className="atlas-form-section"><h3>Экспорт</h3>
  <Space wrap>
   <Select mode="multiple" style={{width:260}} maxTagCount={2} placeholder="Пользователи для экспорта" value={selected} disabled={busy}
     options={users.map(u=>({label:u.username,value:u.username}))} onChange={select}/>
   <Button disabled={busy||!selected.length||phrase.length<16} onClick={save}>Скачать архив</Button>
  </Space>
  </section>
  <section className="atlas-form-section"><h3>Импорт</h3>
   <label>Предпросмотр <input type="file" accept=".npa" disabled={busy||phrase.length<16} onChange={e=>{
    const f=e.target.files?.[0];e.target.value="";if(f)void load(f);
   }}/></label>
  <p>{status}</p>
  {rows.length>0&&<>
   <Table<PortableAccount> rowKey="username" scroll={{x:620}} dataSource={rows} rowSelection={{selectedRowKeys:restoring,onChange:keys=>choose(keys.map(String)),getCheckboxProps:r=>({disabled:!!reason(r)||busy})}}
    columns={[{title:"Имя",dataIndex:"username"},{title:"Маршрут",render:(_,r)=>r.outbound||"По правилам"},
     {title:"Лимит, ГиБ",render:(_,r)=>r.traffic_limit_bytes/1024**3||"∞"},{title:"Срок",render:(_,r)=>r.expires_at||"∞"},
     {title:"Проверка",render:(_,r)=>reason(r)||"Можно создать"}]}/>
   <Space><Button type="primary" loading={busy} disabled={!restoring.length} onClick={restore}>Импортировать выбранных</Button>
   <Button disabled={busy} onClick={clear}>Очистить</Button></Space>
  </>}
 </section></div>;
}
