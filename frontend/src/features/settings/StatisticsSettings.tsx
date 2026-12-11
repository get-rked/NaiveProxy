import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,InputNumber,Modal,Space,Switch,Typography,message} from "antd";
import {$,post} from "../../shared/api";
type Options={enabled:boolean;retention_days:number};
type Status=Options&{database_bytes:number;reclaim_warning?:string};
const size=(n:number)=>n>=1048576?(n/1048576).toFixed(2)+" МиБ":(n/1024).toFixed(1)+" КиБ";
export default function StatisticsSettings(){
 const [form]=Form.useForm<Options>();
 const [state,setState]=useState<Status>(),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const applyState=(next:Status)=>{setState(next);form.setFieldsValue({enabled:next.enabled,retention_days:next.retention_days});setError("");if(next.reclaim_warning)message.warning(next.reclaim_warning)};
 const load=async()=>{setBusy(true);try{applyState(await $<Status>("api/history/settings"))}catch(e){setError(e instanceof Error?e.message:"Не удалось загрузить настройки")}finally{setBusy(false)}};
 useEffect(()=>{void load()},[]);
 const save=async(values:Options)=>{
  setBusy(true);
  try{applyState(await post<Status>("api/history/settings",values));message.success("Настройки статистики сохранены")}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось сохранить настройки")}
  finally{setBusy(false)}
 };
 const clear=async()=>{
  setBusy(true);
  try{applyState(await post<Status>("api/history/clear",{confirm:true}));message.success("Историческая статистика очищена")}
  catch(e){message.error(e instanceof Error?e.message:"Не удалось очистить статистику")}
  finally{setBusy(false)}
 };
 return <Card title="Историческая статистика" style={{marginTop:16}} extra={<Button onClick={()=>void load()} loading={busy}>Обновить</Button>}>
  {error&&<Alert type="error" showIcon message={error} style={{marginBottom:16}}/>}
  <Typography.Paragraph>Размер общей базы данных: <Typography.Text strong>{state?size(state.database_bytes):"—"}</Typography.Text></Typography.Paragraph>
  <Typography.Paragraph type="secondary">Включает статистику, журнал событий, уведомления и служебные файлы SQLite.</Typography.Paragraph>
  <Form form={form} layout="vertical" disabled={busy||!state} onFinish={(values:Options)=>{
   if(state&&values.retention_days<state.retention_days){Modal.confirm({title:"Уменьшить срок хранения?",content:"Статистика старше нового срока будет удалена без возможности восстановления.",okText:"Сохранить",cancelText:"Отмена",onOk:()=>save(values)})}
   else void save(values);
  }} style={{maxWidth:480}}>
   <Form.Item name="enabled" label="Сбор исторической статистики" valuePropName="checked"><Switch checkedChildren="Вкл." unCheckedChildren="Выкл."/></Form.Item>
   <Form.Item name="retention_days" label="Срок хранения (дней)" extra="От 1 до 90 дней. Устаревшие данные удаляются автоматически, даже если сбор отключён." rules={[{required:true,message:"Укажите срок"},{type:"integer",min:1,max:90,message:"Введите целое число от 1 до 90"}]}>
    <InputNumber min={1} max={90} precision={0} style={{width:160}}/>
   </Form.Item>
   <Space wrap><Button type="primary" htmlType="submit" loading={busy}>Сохранить</Button>
    <Button danger disabled={busy||!state} onClick={()=>Modal.confirm({title:"Очистить историческую статистику?",content:"Все накопленные графики и история трафика будут удалены. Текущие счётчики пользователей, журнал и уведомления сохранятся.",okText:"Очистить",okButtonProps:{danger:true},cancelText:"Отмена",onOk:clear})}>Очистить статистику</Button></Space>
  </Form>
  <Alert type="info" showIcon style={{marginTop:16}} message="Сбор по умолчанию выключен. Мониторинг в реальном времени, лимиты пользователей, аудит и уведомления работают независимо."/>
 </Card>
}
