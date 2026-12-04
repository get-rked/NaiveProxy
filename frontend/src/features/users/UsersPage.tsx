import React,{useMemo,useState} from "react";
import {Button,Card,Collapse,DatePicker,Divider,Form,Input,InputNumber,Modal,Popconfirm,Select,Space,Table,Tag,Typography,message} from "antd";
import {CopyOutlined,PlusOutlined,LinkOutlined,PauseCircleOutlined,CalendarOutlined,LockOutlined,EditOutlined,DeleteOutlined} from "@ant-design/icons";
import type {Bundle,UserMutation} from "../../shared/models";
type Props={users:string[];loading:boolean;onMutate:(mutation:UserMutation)=>Promise<void>;onLoadLinks:(username:string)=>Promise<Bundle>};
type LocalSettings={expires?:string;limit:number;disabled?:boolean};
export default function UsersPage({users,loading,onMutate,onLoadLinks}:Props){
 const [createOpen,setCreateOpen]=useState(false),[passwordOpen,setPasswordOpen]=useState(false),[linkUser,setLinkUser]=useState(""),[expiryUser,setExpiryUser]=useState(""),[limitUser,setLimitUser]=useState("");
 const [bundle,setBundle]=useState<Bundle>();const [settings,setSettings]=useState<Record<string,LocalSettings>>({});
 const [userForm]=Form.useForm(),[passwordForm]=Form.useForm(),[expiryForm]=Form.useForm(),[limitForm]=Form.useForm();
 const update=(username:string,patch:Partial<LocalSettings>)=>setSettings(prev=>({...prev,[username]:{...prev[username],...patch,limit:patch.limit??prev[username]?.limit??0}}));
 async function createUser(v:{username:string;password:string;expires?:any;limit?:number}){try{await onMutate({action:"create",payload:{username:v.username,password:v.password}});setSettings(p=>({...p,[v.username]:{expires:v.expires?.toISOString(),limit:v.limit||0}}));setCreateOpen(false);userForm.resetFields()}catch{}}
 async function rotatePassword(v:{username:string;password:string}){try{await onMutate({action:"rotate",payload:v});setPasswordOpen(false);passwordForm.resetFields()}catch{}}
 async function showLinks(username:string){setLinkUser(username);setBundle(undefined);try{setBundle(await onLoadLinks(username))}catch(e){message.error(e instanceof Error?e.message:"Ссылки недоступны")}}
 async function copy(value:string){try{await navigator.clipboard.writeText(value);message.success("Ссылка скопирована")}catch{message.error("Не удалось скопировать ссылку")}}
 const data=useMemo(()=>users.map(username=>({username,...(settings[username]||{limit:0})})),[users,settings]);
 const domain=bundle?.naive_link.match(/@([^:/?]+)/)?.[1]||"—";
 const transport=bundle?.naive_link.startsWith("naive+https://")?"HTTPS / HTTP/2":"—";
 const linkFields=bundle?[{key:"naive",title:"NaiveProxy",value:bundle.naive_link,qr:bundle.naive_qr},{key:"shadowrocket",title:"Shadowrocket",value:bundle.shadowrocket_link,qr:bundle.shadowrocket_qr}]:[];
 return <><div className="page-heading"><div><Typography.Title level={3}>Пользователи</Typography.Title><Typography.Text type="secondary">Учётные записи, срок действия и лимиты трафика</Typography.Text></div><Button type="primary" icon={<PlusOutlined/>} onClick={()=>setCreateOpen(true)}>Добавить пользователя</Button></div>
 <Card><Table rowKey="username" loading={loading} dataSource={data} pagination={{pageSize:10}} columns={[
 {title:"Логин",dataIndex:"username",render:(v:string)=><Typography.Text strong>{v}</Typography.Text>},
 {title:"Статус",render:(_,r:any)=><Tag color={r.disabled?"default":"success"}>{r.disabled?"Отключён":"Активен"}</Tag>},
 {title:"Подключение",render:()=> <Tag color="error">Offline</Tag>},
 {title:"Срок действия",render:(_,r:any)=>r.expires?new Date(r.expires).toLocaleDateString("ru-RU"):"Без срока"},
 {title:"Трафик",render:(_,r:any)=>r.limit?"0 MB / "+(r.limit/1048576).toFixed(0)+" MB":"0.0 MB / ∞"},
 {title:"Действия",width:280,render:(_,r:any)=><Space wrap size={[6,6]}>
 <Button size="small" icon={<LinkOutlined/>} onClick={()=>void showLinks(r.username)}>Ссылка</Button>
 <Button size="small" icon={<PauseCircleOutlined/>} onClick={()=>update(r.username,{disabled:!r.disabled})}>{r.disabled?"Включить":"Отключить"}</Button>
 <Button size="small" icon={<CalendarOutlined/>} onClick={()=>{setExpiryUser(r.username);expiryForm.resetFields()}}>Срок</Button>
 <Button size="small" icon={<LockOutlined/>} onClick={()=>{passwordForm.setFieldsValue({username:r.username});setPasswordOpen(true)}}>Пароль</Button>
 <Button size="small" icon={<EditOutlined/>} onClick={()=>{setLimitUser(r.username);limitForm.setFieldsValue({limit:r.limit||0})}}>Лимит</Button>
 <Popconfirm title={"Удалить пользователя "+r.username+"?"} onConfirm={()=>void onMutate({action:"delete",payload:{username:r.username}})}><Button size="small" danger icon={<DeleteOutlined/>}/></Popconfirm>
 </Space>}
 ]} locale={{emptyText:"Пользователей пока нет"}}/></Card>
 <Modal title="Новый пользователь" open={createOpen} onCancel={()=>setCreateOpen(false)} onOk={()=>userForm.submit()} okText="Создать"><Form form={userForm} layout="vertical" onFinish={createUser}><Form.Item name="username" label="Логин" rules={[{required:true,pattern:/^[A-Za-z0-9._-]{1,64}$/}]}><Input/></Form.Item><Form.Item name="password" label="Пароль" rules={[{required:true,min:12,max:128}]}><Input.Password/></Form.Item><Form.Item name="expires" label="Действует до (необязательно)"><DatePicker showTime style={{width:"100%"}}/></Form.Item><Form.Item name="limit" label="Лимит трафика, байт" initialValue={0} extra="0 — без ограничения"><InputNumber min={0} style={{width:"100%"}}/></Form.Item></Form></Modal>
 <Modal title="Сменить пароль" open={passwordOpen} onCancel={()=>setPasswordOpen(false)} onOk={()=>passwordForm.submit()} okText="Сохранить"><Form form={passwordForm} layout="vertical" onFinish={rotatePassword}><Form.Item name="username" label="Пользователь"><Input disabled/></Form.Item><Form.Item name="password" label="Новый пароль" rules={[{required:true,min:12,max:128}]}><Input.Password/></Form.Item></Form></Modal>
 <Modal title={"Срок действия — "+expiryUser} open={!!expiryUser} onCancel={()=>setExpiryUser("")} onOk={()=>expiryForm.submit()} okText="Сохранить"><Form form={expiryForm} onFinish={v=>{update(expiryUser,{expires:v.expires?.toISOString()});setExpiryUser("")}} layout="vertical"><Form.Item name="expires" label="Действует до (необязательно)"><DatePicker showTime style={{width:"100%"}}/></Form.Item></Form><Typography.Text type="secondary">Настройка пока действует только в интерфейсе панели.</Typography.Text></Modal>
 <Modal title={"Лимит трафика — "+limitUser} open={!!limitUser} onCancel={()=>setLimitUser("")} onOk={()=>limitForm.submit()} okText="Сохранить"><Form form={limitForm} onFinish={v=>{update(limitUser,{limit:v.limit||0});setLimitUser("")}} layout="vertical"><Form.Item name="limit" label="Лимит трафика, байт" extra="0 — без ограничения"><InputNumber min={0} style={{width:"100%"}}/></Form.Item></Form><Typography.Text type="secondary">Настройка пока действует только в интерфейсе панели.</Typography.Text></Modal>
 <Modal className="connection-links-modal" title={"Ссылки подключения — "+linkUser} open={!!linkUser} onCancel={()=>{setLinkUser("");setBundle(undefined)}} footer={null} width={500} destroyOnClose>
 {!bundle?<Typography.Text type="secondary">Загружаем ссылки и QR-коды…</Typography.Text>:<div className="connection-links-content">
 <div className="connection-link-field"><Typography.Text>Домен подключения</Typography.Text><Select disabled value={domain} options={[{value:domain,label:domain}]} /></div>
 <div className="connection-link-field"><Typography.Text>Транспорт NaiveProxy</Typography.Text><Select disabled value={transport} options={[{value:transport,label:transport}]} /></div>
 <div className="connection-link-field"><Typography.Text>Ссылка для NaiveProxy</Typography.Text><Input readOnly value={bundle.naive_link}/><Typography.Text type="secondary" className="connection-link-hint">Ссылка содержит данные доступа. Не передавайте её посторонним.</Typography.Text><Button block icon={<CopyOutlined/>} onClick={()=>void copy(bundle.naive_link)}>Скопировать ссылку NaiveProxy</Button></div>
 <Divider/>
 <div className="connection-link-field"><Typography.Text>Ссылка для Shadowrocket</Typography.Text><Input readOnly value={bundle.shadowrocket_link}/><Typography.Text type="secondary" className="connection-link-hint">Для Shadowrocket используется HTTPS / HTTP/2.</Typography.Text><Button type="primary" block icon={<CopyOutlined/>} onClick={()=>void copy(bundle.shadowrocket_link)}>Скопировать ссылку Shadowrocket</Button></div>
 <Collapse className="connection-link-qr" items={linkFields.map(c=>({key:c.key,label:"QR-код "+c.title,children:<img className="qr-image" src={"data:image/png;base64,"+c.qr} alt={"QR "+c.title}/>}))}/>
 </div>}
 </Modal>
 </>;
}
