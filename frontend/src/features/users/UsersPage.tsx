import React,{useState} from "react";
import {Button,Card,Col,Form,Input,Modal,Row,Typography,message} from "antd";
import {CopyOutlined,PlusOutlined} from "@ant-design/icons";
import type {Bundle,UserMutation} from "../../shared/models";
import UserList from "./UserList";
type Props={users:string[];loading:boolean;onMutate:(mutation:UserMutation)=>Promise<void>;onLoadLinks:(username:string)=>Promise<Bundle>};
export default function UsersPage({users,loading,onMutate,onLoadLinks}:Props){
 const [createOpen,setCreateOpen]=useState(false),[passwordOpen,setPasswordOpen]=useState(false),[linkUser,setLinkUser]=useState("");
 const [bundle,setBundle]=useState<Bundle>();
 const [userForm]=Form.useForm(),[passwordForm]=Form.useForm();
 async function createUser(values:{username:string;password:string}){try{await onMutate({action:"create",payload:values});setCreateOpen(false);userForm.resetFields()}catch{/* Keep the form open so the request can be corrected or retried. */}}
 async function rotatePassword(values:{username:string;password:string}){try{await onMutate({action:"rotate",payload:values});setPasswordOpen(false);passwordForm.resetFields()}catch{/* Keep the form open so the request can be retried. */}}
 async function showLinks(username:string){setLinkUser(username);setBundle(undefined);try{setBundle(await onLoadLinks(username))}catch(error){message.error(error instanceof Error?error.message:"Ссылки недоступны")}}
 async function copyLink(link:string){try{await navigator.clipboard.writeText(link);message.success("Ссылка скопирована")}catch{message.error("Не удалось скопировать ссылку")}}
 return <>
  <div className="page-heading"><div><Typography.Title level={3}>Пользователи</Typography.Title><Typography.Text type="secondary">Учётные записи, доступ и ссылки подключения</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>setCreateOpen(true)}>Добавить пользователя</Button></div>
  <Card><UserList users={users} loading={loading} onShowLinks={showLinks} onChangePassword={username=>{passwordForm.setFieldsValue({username});setPasswordOpen(true)}} onDelete={async username=>{try{await onMutate({action:"delete",payload:{username}})}catch{/* Error is reported by the controller. */}}}/></Card>
  <Modal title="Новый пользователь" open={createOpen} onCancel={()=>setCreateOpen(false)} onOk={()=>userForm.submit()} okText="Создать"><Typography.Paragraph type="secondary">Пароль должен содержать от 12 до 128 символов.</Typography.Paragraph><Form form={userForm} layout="vertical" onFinish={createUser}><Form.Item name="username" label="Логин" rules={[{required:true,pattern:/^[A-Za-z0-9._-]{1,64}$/}]}><Input autoComplete="off"/></Form.Item><Form.Item name="password" label="Пароль" rules={[{required:true,min:12,max:128}]}><Input.Password autoComplete="new-password"/></Form.Item></Form></Modal>
  <Modal title="Сменить пароль" open={passwordOpen} onCancel={()=>setPasswordOpen(false)} onOk={()=>passwordForm.submit()} okText="Сохранить"><Form form={passwordForm} layout="vertical" onFinish={rotatePassword}><Form.Item name="username" label="Пользователь"><Input disabled/></Form.Item><Form.Item name="password" label="Новый пароль" rules={[{required:true,min:12,max:128}]}><Input.Password autoComplete="new-password"/></Form.Item></Form></Modal>
  <Modal title={"Ссылки подключения — "+linkUser} open={!!linkUser} onCancel={()=>{setLinkUser("");setBundle(undefined)}} footer={null} width={620}>{!bundle?<Typography.Text type="secondary">Загружаем ссылки и QR-коды…</Typography.Text>:<Row gutter={16}>{[{title:"NaiveProxy",link:bundle.naive_link,qr:bundle.naive_qr},{title:"Shadowrocket",link:bundle.shadowrocket_link,qr:bundle.shadowrocket_qr}].map(client=><Col xs={24} md={12} key={client.title}><Card size="small" title={client.title}><div className="client-link">{client.link}</div><Button block style={{marginTop:10}} icon={<CopyOutlined/>} onClick={()=>void copyLink(client.link)}>Скопировать ссылку</Button><img className="qr-image" src={"data:image/png;base64,"+client.qr} alt={"QR "+client.title}/></Card></Col>)}</Row>}</Modal>
 </>;
}
