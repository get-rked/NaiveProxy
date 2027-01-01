import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Form,Input,Popconfirm,Select,Space,Table,Tag,Typography,message} from "antd";
import QRCode from "qrcode";
import {$,post} from "../../shared/api";
import type {PanelUser} from "../../shared/models";
type Session={id:string;current:boolean;ip:string;agent:string;created_at:string;expires_at:string};
type State={totp_enabled:boolean;sessions:Session[];blocked:{ip:string;until:string}[]};
export default function SecurityPage({users}:{users:PanelUser[]}){
 const [state,setState]=useState<State>(),[busy,setBusy]=useState(false),[err,setErr]=useState(""),[pending,setPending]=useState<{secret:string;uri:string}>(),[qr,setQR]=useState(""),[selected,setSelected]=useState("");
 const [bans,setBans]=useState<string[]|null>(),[checking,setChecking]=useState(false);
 const refreshBans=async()=>{
   setChecking(true);
   try{setBans((await $<{IPs:string[]}>("api/security/fail2ban")).IPs)}
   catch{setBans(null)}finally{setChecking(false)}
 };
 const [form]=Form.useForm(),[verifyForm]=Form.useForm();
 const load=async()=>{try{setState(await $<State>("api/security"));setErr("")}catch(e){setErr(e instanceof Error?e.message:"Не удалось загрузить настройки")}};
 useEffect(()=>{void load();void refreshBans()},[]);
 useEffect(()=>{let alive=true;setQR("");if(pending)QRCode.toDataURL(pending.uri,{width:240,margin:4,errorCorrectionLevel:"M"}).then(v=>{if(alive)setQR(v)}).catch(()=>undefined);return()=>{alive=false}},[pending]);
 const act=async(fn:()=>Promise<void>)=>{setBusy(true);try{await fn();await load()}catch(e){message.error(e instanceof Error?e.message:"Ошибка безопасности")}finally{setBusy(false)}};
 const start=(v:{password:string})=>void act(async()=>{setPending(await post<{secret:string;uri:string}>("api/security/totp/setup",v));form.resetFields()});
 const enable=(v:{code:string})=>void act(async()=>{await post("api/security/totp/enable",v);setPending(undefined);verifyForm.resetFields();message.success("TOTP включён")});
 const disable=(v:{password:string;code:string})=>void act(async()=>{await post("api/security/totp/disable",v);form.resetFields();message.success("TOTP отключён")});
 return <><div className="page-heading"><div><Typography.Title level={3}>Безопасность</Typography.Title><Typography.Text type="secondary">Защита учётной записи, сессии и токены подписок</Typography.Text></div><Button onClick={()=>{void load();void refreshBans()}}>Обновить</Button></div>
 {err&&<Alert type="error" showIcon message={err}/>}
 <Card title="Двухфакторная авторизация (TOTP)" extra={<Tag color={state?.totp_enabled?"green":"default"}>{state?state.totp_enabled?"Включена":"Отключена":"Загрузка"}</Tag>}>
 <Typography.Paragraph>По умолчанию отключена. После включения при входе потребуется шестизначный код из приложения-аутентификатора.</Typography.Paragraph>
 <Alert type="info" showIcon message="При потере аутентификатора root может отключить TOTP командой sudo naiveproxy-manager panel reset-totp --yes." style={{marginBottom:16}}/>
 {state&&!pending&&<Form form={form} layout="vertical" onFinish={state.totp_enabled?disable:start} style={{maxWidth:420}}><Form.Item name="password" label="Текущий пароль администратора" rules={[{required:true}]}><Input.Password autoComplete="current-password"/></Form.Item>{state.totp_enabled&&<Form.Item name="code" label="Код TOTP или неиспользованный резервный код" rules={[{required:true,pattern:/^(\d{6}|[0-9a-f]{32})$/}]}><Input maxLength={32}/></Form.Item>}<Button type="primary" danger={state.totp_enabled} loading={busy} htmlType="submit">{state.totp_enabled?"Отключить TOTP":"Настроить TOTP"}</Button></Form>}
 {pending&&<><Typography.Paragraph>Отсканируйте QR-код или добавьте ключ вручную. Настройка действительна 5 минут.</Typography.Paragraph>{qr&&<img src={qr} alt="QR TOTP" width={240} height={240}/>}<Typography.Paragraph copyable>{pending.secret}</Typography.Paragraph><Form form={verifyForm} layout="vertical" onFinish={enable} style={{maxWidth:420}}><Form.Item name="code" label="Код из приложения" rules={[{required:true,pattern:/^\d{6}$/}]}><Input inputMode="numeric" maxLength={6}/></Form.Item><Space><Button type="primary" htmlType="submit" loading={busy}>Подтвердить включение</Button><Button onClick={()=>{setPending(undefined);verifyForm.resetFields()}}>Отмена</Button></Space></Form></>}
 </Card>
 <Card title="Активные сессии администратора" style={{marginTop:16}} extra={<Popconfirm title="Завершить все другие сессии?" onConfirm={()=>act(async()=>{await post("api/security/sessions/revoke",{id:"others"})})}><Button disabled={busy}>Завершить остальные</Button></Popconfirm>}>
 <Table rowKey="id" dataSource={state?.sessions||[]} scroll={{x:750}} columns={[{title:"IP",dataIndex:"ip"},{title:"Устройство",dataIndex:"agent",ellipsis:true},{title:"Вход",dataIndex:"created_at",render:(v:string)=>new Date(v).toLocaleString()},{title:"Истекает",dataIndex:"expires_at",render:(v:string)=>new Date(v).toLocaleString()},{title:"Действие",render:(_,r)=>r.current?<Tag color="green">Текущая</Tag>:<Popconfirm title="Завершить сессию?" onConfirm={()=>act(async()=>{await post("api/security/sessions/revoke",{id:r.id})})}><Button size="small" danger>Завершить</Button></Popconfirm>}]} pagination={{pageSize:8}}/>
 </Card>
 <Card title="Fail2ban" style={{marginTop:16}} extra={<Button onClick={()=>void refreshBans()} loading={checking} disabled={busy}>Обновить</Button>}>
  {bans===null ? <Alert type="warning" showIcon message="Не удалось проверить защиту входа" description={<span>Для восстановления выполните на сервере <Typography.Text code copyable>sudo naiveproxy-manager --repair-fail2ban</Typography.Text></span>}/> :
    bans===undefined ? "Проверяем защиту…" : <>
    <Typography.Paragraph><Tag color="green">Активен</Tag>После 5 ошибок входа за 10 минут IP блокируется на час. При повторных нарушениях срок увеличивается до суток. Прокси продолжает работать.</Typography.Paragraph>
    <Table rowKey="ip" size="small" dataSource={bans.map(ip=>({ip}))} pagination={{pageSize:8,hideOnSinglePage:true}} locale={{emptyText:"Заблокированных IP нет"}}
      columns={[{title:"IP",dataIndex:"ip",render:(ip:string)=><span style={{overflowWrap:"anywhere"}}>{ip}</span>},
      {title:"Действие",render:(_,row)=><Popconfirm title={"Разблокировать "+row.ip+"?"} onConfirm={()=>act(async()=>{
        const result=await post<{IPs:string[]}>("api/security/fail2ban/unban",{IP:row.ip});
        setBans(result.IPs);
        if(result.IPs.includes(row.ip))throw Error("IP всё ещё заблокирован");
        message.success("IP разблокирован");
      })}><Button size="small" disabled={busy||checking}>Разблокировать</Button></Popconfirm>}]}/>
    </>}
 </Card>
 <Card title="Временные блокировки входа" style={{marginTop:16}}><Table rowKey="ip" dataSource={state?.blocked||[]} columns={[{title:"IP",dataIndex:"ip"},{title:"До",dataIndex:"until",render:(v:string)=>new Date(v).toLocaleString()}]} locale={{emptyText:"Заблокированных IP нет"}} pagination={false}/></Card>
 <Card title="Токены подписок" style={{marginTop:16}}><Typography.Paragraph>Перевыпуск аннулирует старую ссылку подписки, но не меняет пароль прокси. Уже импортированный пароль остаётся действительным.</Typography.Paragraph><Space wrap><Select showSearch placeholder="Выберите пользователя" value={selected||undefined} onChange={setSelected} style={{minWidth:220}} options={users.map(u=>({value:u.username,label:u.username}))}/><Popconfirm title="Аннулировать старую подписку?" onConfirm={()=>act(async()=>{await post("api/security/subscription/rotate",{username:selected});message.success("Токен перевыпущен. Новая ссылка доступна в разделе пользователей.")})}><Button danger disabled={!selected||busy}>Перевыпустить токен</Button></Popconfirm></Space></Card></>;
}