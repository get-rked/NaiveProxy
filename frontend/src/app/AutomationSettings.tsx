import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,InputNumber,Select,Space,Switch,message} from "antd";
import {$,post} from "../shared/api";

export type Config={
 Control:boolean;Owner:string;Token:string;Revision:number;
 Hours:number;Keep:number;Backup:boolean;Metrics:boolean;Cycle:string;
};
type Changes=Partial<Config>&{AdminPassword?:string;AdminCode?:string};
export type SaveSettings=(patch:Changes,success?:string)=>Promise<Config|undefined>;
type Response={settings:Config};
type Kind="backup"|"traffic"|"sessions"|"statistics";
const url="api/automation?span=none";

export function useAutomation(){
 const [settings,set]=useState<Config>();
 const [busy,lock]=useState(false);
 const [error,fail]=useState(false);
 useEffect(()=>{
  let active=true;
  void $<Response>(url).then(data=>{if(active)set(data.settings)}).catch(()=>{if(active)fail(true)});
  return ()=>{active=false};
 },[]);
 const save:SaveSettings=async(values,success="Настройки сохранены")=>{
  if(!settings||busy)return;
  lock(true);
  try{
   const data=await post<Response>(url,{...settings,...values});
   set(data.settings);
   message.success(success);
   return data.settings;
  }catch(e){message.error(e instanceof Error?e.message:"Не удалось сохранить настройки")}
  finally{lock(false)}
 };
 return {settings,busy,error,save};
}

export function AutomationSettings({kind}:{kind:"backup"|"sessions"}){
 const {settings,busy,error,save}=useAutomation();
 if(error)return <Alert type="error" message="Не удалось загрузить настройки автоматизации." style={{marginTop:16}}/>;
 if(!settings)return <Card loading style={{marginTop:16}}/>;
 return <AutomationSection kind={kind} settings={settings} busy={busy} onSave={save}/>;
}

type Props={kind:Kind;settings:Config;busy:boolean;onSave:SaveSettings};
export function AutomationSection({kind,settings,busy,onSave}:Props){
 function section(title:string,description:string,children:React.ReactNode){
  return <section className="atlas-form-section" style={{marginBlock:16}}>
   <h3>{title}</h3>
   <p>{description}</p>
   <Form layout="vertical" disabled={busy} initialValues={settings} onFinish={values=>onSave(values)}>
    <Space align="end" wrap>
     {children}
     <Form.Item><Button htmlType="submit" disabled={busy} aria-label={"Сохранить · "+title}>Сохранить</Button></Form.Item>
    </Space>
   </Form>
  </section>
 }
 switch(kind){
  case "backup":return section("Автоматические резервные копии","Первая копия создаётся в течение минуты после включения.",<>
   <Form.Item label="Ежедневно" name="Backup" valuePropName="checked"><Switch/></Form.Item>
   <Form.Item label="Хранить копий" name="Keep" rules={[{required:true}]}><InputNumber min={1} max={30} precision={0}/></Form.Item>
  </>);
  case "traffic":return section("Сброс трафика","Для пользователей с лимитом трафика. Время указано по UTC.",
   <Form.Item label="Периодичность" name="Cycle" style={{width:230,maxWidth:"100%"}}><Select options={[{value:"",label:"Выключен"},{value:"daily",label:"Каждый день"},{value:"weekly",label:"Каждый понедельник"},{value:"monthly",label:"Первого числа месяца"}]}/></Form.Item>);
  case "sessions":return section("Сеансы панели","Изменение применяется при следующем входе.",
   <Form.Item label="Срок действия, часов" name="Hours" rules={[{required:true}]}><InputNumber min={1} max={24} precision={0}/></Form.Item>);
  case "statistics":return section("Статистика","Сбор данных для вкладок «Трафик» и «Статистика».",
   <Form.Item label="Собирать статистику" name="Metrics" valuePropName="checked"><Switch/></Form.Item>);
 }
}
