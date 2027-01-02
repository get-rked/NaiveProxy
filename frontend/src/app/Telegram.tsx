import React,{useState} from "react";
import {Button,Collapse,Form,Input,Modal,Switch} from "antd";
import type {Config,SaveSettings} from "./AutomationSettings";

type Connection=Pick<Config,"Owner"|"Control"|"Token">;
type Credentials={AdminPassword:string;AdminCode?:string};

export default function Telegram({settings,busy,onSave}:{settings:Config;busy:boolean;onSave:SaveSettings}){
 const [form]=Form.useForm<Connection>();
 const [auth]=Form.useForm<Credentials>();
 const [pending,confirm]=useState<Connection>();
 const enabled=Form.useWatch("Control",form);
 const close=()=>{auth.resetFields();confirm(undefined)};

 async function commit(values:Connection,credentials?:Credentials){
  const saved=await onSave({...values,...credentials},"Настройки Telegram сохранены");
  if(credentials)auth.resetFields();
  if(saved){
   confirm(undefined);
   form.setFieldsValue({Control:saved.Control,Owner:saved.Owner,Token:""});
  }
 }
 function submit(values:Connection){
  const next={Control:values.Control,Owner:values.Owner?.trim()||"",Token:values.Token?.trim()||""};
  if(next.Control&&(!settings.Control||next.Owner!==settings.Owner||next.Token)){
   confirm(next);
  }else void commit(next);
 }
 return <>
  <section className="atlas-form-section">
   <h3>Управление сервером</h3>
   <p>Бот принимает команды только в личном чате владельца. Для каждого сервера нужен отдельный бот.</p>
   <Form form={form} layout="vertical" disabled={busy} initialValues={{Control:settings.Control,Owner:settings.Owner}} onFinish={submit}>
    <Form.Item name="Control" label="Разрешить команды через Telegram" valuePropName="checked"><Switch/></Form.Item>
    {enabled&&<div className="atlas-settings-grid">
     <Form.Item name="Owner" label="Telegram ID владельца" rules={[{required:true,pattern:/^[1-9][0-9]{0,15}$/,message:"Укажите свой числовой ID"}]}>
      <Input inputMode="numeric" autoComplete="off" maxLength={16}/>
     </Form.Item>
     <Form.Item name="Token" label="Токен бота" rules={[{required:!settings.Control,pattern:/^[0-9]{5,20}:[A-Za-z0-9_-]{20,128}$/,message:"Проверьте токен от BotFather"}]}>
      <Input.Password autoComplete="new-password" placeholder={settings.Control?"Оставьте пустым, чтобы сохранить токен":"Токен от BotFather"}/>
     </Form.Item>
    </div>}
    {!enabled&&settings.Control&&<p>После сохранения бот отключится, а его токен будет удалён из настроек.</p>}
    <Button type="primary" htmlType="submit" loading={busy&&!pending}>Сохранить</Button>
   </Form>
  </section>
  <Collapse style={{marginTop:16}} items={[{key:"commands",label:"Команды бота",children:<>
   <p>Откройте личный чат и отправьте <code>/start</code>. На подтверждение изменения даётся 60 секунд.</p>
   <ul>
    <li><code>/status</code> — состояние служб</li>
    <li><code>/selftest</code> — самодиагностика</li>
    <li><code>/create alice 30 10</code> — создать пользователя на 30 дней с лимитом 10 ГиБ</li>
    <li><code>/disable alice</code> и <code>/enable alice</code> — изменить доступ</li>
    <li><code>/backup</code> — резервная копия</li>
    <li><code>/restart caddy</code> — перезапустить Caddy. Также доступны panel, bridge и fail2ban.</li>
    <li><code>/cancel</code> — отменить действие</li>
   </ul>
  </>}]} />
  <Modal centered title="Подтвердите доступ к серверу" open={!!pending} maskClosable={false}
    closable={!busy} keyboard={!busy} cancelButtonProps={{disabled:busy}} confirmLoading={busy}
    onCancel={close} okText="Подтвердить" cancelText="Отмена" onOk={()=>auth.submit()}>
   <p>Команды сможет выполнять владелец Telegram ID <strong>{pending?.Owner}</strong>.</p>
   <Form form={auth} layout="vertical" disabled={busy} onFinish={credentials=>pending&&commit(pending,credentials)}>
    <Form.Item name="AdminPassword" label="Пароль владельца панели" rules={[{required:true,message:"Введите пароль"}]}><Input.Password autoComplete="current-password"/></Form.Item>
    <Form.Item name="AdminCode" label="Код TOTP, если включён"><Input autoComplete="one-time-code" inputMode="numeric" maxLength={6}/></Form.Item>
   </Form>
  </Modal>
 </>;
}
