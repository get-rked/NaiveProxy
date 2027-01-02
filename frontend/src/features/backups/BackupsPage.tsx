import {AutomationSettings} from "../../app/AutomationSettings";
import React,{useCallback,useEffect,useState} from "react";
import {Alert,Button,Card,Popconfirm,Space,Table,Typography,message} from "antd";
import {PlusOutlined,ReloadOutlined,RollbackOutlined,DeleteOutlined} from "@ant-design/icons";
import {$,post} from "../../shared/api";
import {waitForOperation} from "../../shared/operations";

type Backup={id:string;created_at:string;size:number};

export default function BackupsPage(){
 const [items,setItems]=useState<Backup[]>([]);
 const [loading,setLoading]=useState(true);
 const [creating,setCreating]=useState(false);
 const [restoring,setRestoring]=useState("");
 const [deleting,setDeleting]=useState("");
 const busy=creating||restoring!==""||deleting!=="";
 const load=useCallback(async()=>{
  setLoading(true);
  try{const result=await $<{backups:Backup[]}>("api/backups");setItems(result.backups||[])}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось загрузить копии")}
  finally{setLoading(false)}
 },[]);
 useEffect(()=>{void load()},[load]);
 const create=async()=>{
  setCreating(true);
  try{const op=await post<{operation_id:string}>("api/backups/create",{});await waitForOperation(op.operation_id);message.success("Резервная копия создана");await load()}
  catch(e){message.error(e instanceof Error?e.message:"Ошибка создания копии")}
  finally{setCreating(false)}
 };
 const remove=async(id:string)=>{
  setDeleting(id);
  try{const op=await post<{operation_id:string}>("api/backups/delete",{id});await waitForOperation(op.operation_id);message.success("Резервная копия удалена");await load()}
  catch(e){message.error(e instanceof Error?e.message:"Ошибка удаления копии")}
  finally{setDeleting("")}
 };
 const restore=async(id:string)=>{
  setRestoring(id);
  try{const op=await post<{operation_id:string}>("api/backups/restore",{id});await waitForOperation(op.operation_id);message.success("Восстановление завершено");await load()}
  catch(e){message.error(e instanceof Error?e.message:"Ошибка восстановления")}
  finally{setRestoring("")}
 };
 const fmt=(n:number)=>n<1048576?(n/1024).toFixed(1)+" KB":(n/1048576).toFixed(1)+" MB";
 const columns=[
  {title:"Идентификатор",dataIndex:"id",render:(value:string)=><Typography.Text code>{value}</Typography.Text>},
  {title:"Создана",dataIndex:"created_at",render:(value:string)=>value?new Date(value).toLocaleString():"—"},
  {title:"Размер",dataIndex:"size",render:(value:number)=>fmt(value)},
  {title:"Действия",key:"actions",render:(_:unknown,row:Backup)=>(
   <Space wrap>
    <Popconfirm title="Восстановить эту копию?" description="Текущая конфигурация будет заменена. Панель может перезапуститься, а текущая сессия завершиться. Убедитесь, что выбран правильный архив." okText="Восстановить" cancelText="Отмена" onConfirm={()=>void restore(row.id)}>
     <Button danger size="small" icon={<RollbackOutlined/>} loading={restoring===row.id} disabled={creating||deleting!==""||(restoring!==""&&restoring!==row.id)}>Восстановить</Button>
    </Popconfirm>
    <Popconfirm title="Удалить резервную копию?" description="Архив будет безвозвратно удалён. Восстановить его после этого будет невозможно." okText="Удалить" cancelText="Отмена" okButtonProps={{danger:true}} onConfirm={()=>void remove(row.id)}>
     <Button danger size="small" icon={<DeleteOutlined/>} loading={deleting===row.id} disabled={creating||restoring!==""||(deleting!==""&&deleting!==row.id)}>Удалить</Button>
    </Popconfirm>
   </Space>
  )}
 ];
 return (
  <>
   <div className="page-heading">
    <div><Typography.Title level={3}>Резервные копии</Typography.Title><Typography.Text type="secondary">Резервирование конфигурации и данных NaiveProxy</Typography.Text></div>
    <Space>
     <Button icon={<ReloadOutlined/>} disabled={busy} onClick={()=>void load()}>Обновить</Button>
     <Button type="primary" icon={<PlusOutlined/>} loading={creating} disabled={restoring!==""||deleting!==""} onClick={()=>void create()}>Создать копию</Button>
    </Space>
   </div>
   <Alert type="warning" showIcon message="Резервная копия содержит конфигурацию и приватные ключи." description="Храните доступ к серверу и каталогу резервных копий под контролем. Архивы не предназначены для публичного распространения. Целостность содержимого проверяется перед восстановлением."/>
   <AutomationSettings kind="backup"/>
   <Card className="atlas-table-card" style={{marginTop:16}}><div className="atlas-table-toolbar"><div><strong>Доступные резервные копии</strong><small>Всего: {items.length}</small></div></div>
    <Table scroll={{x:750}} rowKey="id" loading={loading} dataSource={items} pagination={{pageSize:10}} locale={{emptyText:"Резервных копий пока нет"}} columns={columns}/>
   </Card>
  </>
 );
}
