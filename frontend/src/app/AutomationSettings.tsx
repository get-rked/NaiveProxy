import React,{useState} from "react";
import {Button,Form,Input,InputNumber,Modal,Popconfirm,Select,Space,Switch,Table} from "antd";
import type {Config,Preset,SaveSettings} from "./Control";

type Props={settings:Config;busy:boolean;exits:string[];onSave:SaveSettings};

function Profiles({settings,busy,exits,onSave}:Props){
 const profiles=settings.Templates||[];
 const [editing,edit]=useState<number|null>(null);
 const [form]=Form.useForm<Preset>();
 const close=()=>{edit(null);form.resetFields()};
 const creating=editing===-1;
 function show(index:number){
  edit(index);
  form.setFieldsValue(profiles[index]||{Name:"",GiB:0,Days:0,Exit:""});
 }
 async function submit(values:Preset){
  if(editing===null||busy)return;
  const profile={...values,Name:values.Name.trim()};
  const next=creating?[...profiles,profile]:profiles.map((p,i)=>i===editing?profile:p);
  if(await onSave({Templates:next},creating?"Профиль создан":"Профиль сохранён"))close();
 }
 return <section className="atlas-form-section automation-profiles">
  <h3>Профили пользователей</h3>
  <p>Профиль задаёт срок, лимит и маршрут для новых пользователей. Изменения не затрагивают уже созданные учётные записи.</p>
  <Button type="primary" style={{marginBottom:16}} disabled={busy||profiles.length>=30} onClick={()=>show(-1)}>Создать профиль</Button>
  <Table<Preset> rowKey="Name" size="small" dataSource={profiles} scroll={{x:640}} pagination={false}
    locale={{emptyText:"Профилей пока нет"}} columns={[
     {title:"Профиль",dataIndex:"Name"},
     {title:"Срок",render:(_,p)=>p.Days?p.Days+" дн.":"Бессрочно"},
     {title:"Лимит",render:(_,p)=>p.GiB?p.GiB+" ГиБ":"Без лимита"},
     {title:"Маршрут",render:(_,p)=>p.Exit||"По правилам"},
     {title:"Действия",render:(_,p,i)=><Space wrap>
      <Button size="small" disabled={busy} onClick={()=>show(i)}>Изменить</Button>
      <Popconfirm title={"Удалить профиль «"+p.Name+"»?"} okText="Удалить" cancelText="Отмена"
       onConfirm={()=>onSave({Templates:profiles.filter((_,index)=>index!==i)},"Профиль удалён")}>
       <Button size="small" danger disabled={busy}>Удалить</Button>
      </Popconfirm>
     </Space>}
    ]}/>
  <Modal centered forceRender open={editing!==null} title={creating?"Создать профиль":"Изменить профиль"}
    okText={creating?"Создать":"Сохранить"} cancelText="Отмена" onOk={()=>form.submit()} onCancel={close}
    confirmLoading={busy} maskClosable={false} keyboard={!busy} closable={!busy} cancelButtonProps={{disabled:busy}}>
   <Form form={form} layout="vertical" disabled={busy} onFinish={submit}>
    <Form.Item name="Name" label="Название профиля" rules={[
     {required:true,whitespace:true,message:"Введите название профиля"},
     {validator:async(_,v:string)=>{if(profiles.some((p,i)=>i!==editing&&p.Name===v?.trim()))throw Error("Это название уже занято")}}
    ]}><Input maxLength={50} autoComplete="off"/></Form.Item>
    <div className="atlas-settings-grid">
     <Form.Item name="Days" label="Срок, дней" rules={[{required:true,message:"Укажите срок"}]}><InputNumber style={{width:"100%"}} min={0} max={3650} precision={0}/></Form.Item>
     <Form.Item name="GiB" label="Лимит, ГиБ" rules={[{required:true,message:"Укажите лимит"}]}><InputNumber style={{width:"100%"}} min={0} max={100000} precision={0}/></Form.Item>
    </div>
    <Form.Item name="Exit" label="Маршрут" extra="Нулевой срок или лимит снимает соответствующее ограничение.">
     <Select options={[{value:"",label:"По правилам"},...exits.map(value=>({value,label:value}))]}/>
    </Form.Item>
   </Form>
  </Modal>
 </section>
}

export default function AutomationSettings(props:Props){
 const {settings,busy,onSave}=props;
 function section(title:string,description:string,children:React.ReactNode){
  return <section className="atlas-form-section">
   <h3>{title}</h3>
   <p>{description}</p>
   <Form layout="vertical" disabled={busy} initialValues={settings} onFinish={values=>onSave(values)}>
    {children}
    <Button htmlType="submit" disabled={busy} aria-label={"Сохранить · "+title}>Сохранить</Button>
   </Form>
  </section>
 }
 return <div className="atlas-settings-grid automation-sections">
  <Profiles {...props}/>
  {section("Резервные копии","Первая копия создаётся в течение минуты после включения.",<Space wrap align="start">
   <Form.Item label="Ежедневно" name="Backup" valuePropName="checked"><Switch/></Form.Item>
   <Form.Item label="Хранить копий" name="Keep" rules={[{required:true}]}><InputNumber min={1} max={30} precision={0}/></Form.Item>
  </Space>)}
  {section("Сброс трафика","Для пользователей с лимитом без индивидуального расписания. Время указано по UTC.",
   <Form.Item label="Периодичность" name="Cycle"><Select options={[{value:"",label:"Выключен"},{value:"daily",label:"Каждый день"},{value:"weekly",label:"Каждый понедельник"},{value:"monthly",label:"Первого числа месяца"}]}/></Form.Item>)}
  {section("Сеансы панели","Изменение применяется при следующем входе.",
   <Form.Item label="Срок действия, часов" name="Hours" rules={[{required:true}]}><InputNumber min={1} max={24} precision={0}/></Form.Item>)}
  {section("Статистика","Сбор данных для вкладок «Трафик» и «Статистика».",
   <Form.Item label="Собирать статистику" name="Metrics" valuePropName="checked"><Switch/></Form.Item>)}
 </div>
}
