import React,{useState} from "react";
import {Button,Form,Input,InputNumber,Select,Space,message} from "antd";
import {post} from "../shared/api";
import type {PanelUser} from "../shared/models";

export default function Constraints({users,refresh}:{users:PanelUser[];refresh:()=>void}){
 const [form]=Form.useForm();
 const [chosen,set]=useState<PanelUser>(),[saving,lock]=useState(false);
 const groups=Array.from(new Set(users.map(u=>u.constraints?.Group).filter(Boolean)));
 const [group,filter]=useState<string>();
 return <>
  <p>Ограничения применяются к учётной записи на этом сервере. Несколько устройств за одним внешним IP занимают одно место.</p>
  <Space wrap>
   <Select style={{width:200}} disabled={saving} placeholder="Все группы" allowClear value={group} options={groups.map(value=>({value,label:value}))} onChange={v=>{filter(v);set(undefined)}}/>
   <Select style={{width:260}} showSearch placeholder="Пользователь" disabled={saving} value={chosen?.username} options={users.filter(u=>!group||u.constraints?.Group===group).map(u=>({value:u.username,label:u.username}))} onChange={name=>{
    const row=users.find(u=>u.username===name);
    set(row);form.resetFields();form.setFieldsValue(row?.constraints||{});
   }}/>
  </Space>
  <Form form={form} layout="vertical" disabled={saving||!chosen} style={{marginTop:16}} onFinish={async values=>{
   if(!chosen)return;
   lock(true);
   try{
    await post("api/users/update",{username:chosen.username,policy_revision:chosen.policy_revision,constraints:{...values,Revision:chosen.constraints?.Revision||""}});
    message.success("Ограничения сохранены");set(undefined);form.resetFields();refresh();
   }catch(e){message.error(e instanceof Error?e.message:"Не удалось сохранить ограничения")}finally{lock(false)}
  }}>
   <Space wrap>
    <Form.Item name="Group" label="Группа"><Input maxLength={32}/></Form.Item>
    <Form.Item name="Comment" label="Комментарий"><Input maxLength={160}/></Form.Item>
    <Form.Item name="MaxIPs" label="Одновременно IP"><InputNumber min={0} max={500} precision={0}/></Form.Item>
    <Form.Item name="DownMbps" label="Получение, Мбит/с"><InputNumber min={0} max={100000} precision={0}/></Form.Item>
    <Form.Item name="UpMbps" label="Отправка, Мбит/с"><InputNumber min={0} max={100000} precision={0}/></Form.Item>
    <Form.Item name="Days" label="Дней от первой активации"><InputNumber min={0} max={3650} precision={0}/></Form.Item>
    <Form.Item name="Cycle" label="Сброс квоты по UTC"><Select style={{width:230}} options={[{value:"",label:"По общему расписанию"},{value:"off",label:"Не сбрасывать"},{value:"daily",label:"Каждый день"},{value:"weekly",label:"Каждый понедельник"},{value:"monthly",label:"Первого числа месяца"}]}/></Form.Item>
   </Space>
   <p>0 снимает ограничение. Отсчёт начинается с первого входа после включения срока. Из двух сроков действует более ранний. Сброс трафика сохраняет дату активации.</p>
   {!!chosen?.activated&&<p>Активация · {new Date(chosen.activated*1000).toLocaleString()}</p>}
   <Button type="primary" loading={saving} htmlType="submit">Сохранить ограничения</Button>
  </Form>
 </>;
}
