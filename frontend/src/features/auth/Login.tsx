import React,{useState} from "react";
import {Alert,Button,Card,Form,Input,Typography} from "antd";
import {LockOutlined,UserOutlined,KeyOutlined} from "@ant-design/icons";
import {loginRequest} from "./loginRequest";

import "../../style.css";
import {ThemeControl} from "../../app/PanelTheme";
import BrandLogo from "../../app/BrandLogo";

function Login() {
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState("");
 async function submit(event:React.FormEvent<HTMLFormElement>) {
  event.preventDefault();
  if (busy) return;
  setBusy(true);
  setError("");
  const controller = new AbortController();
  const timer = window.setTimeout(()=>controller.abort(), 15000);
  try {
   const token = await loginRequest(new FormData(event.currentTarget), controller.signal);
   try { sessionStorage.setItem("np-csrf-token",token); }
   catch { setError("Браузер заблокировал хранение данных сайта. Разрешите его и повторите вход."); return; }
   location.replace("./");
  } catch (e) {
   setError(controller.signal.aborted ? "Сервер не ответил за 15 секунд. Повторите вход." :
    e instanceof TypeError ? "Не удалось связаться с панелью. Проверьте подключение и адрес." :
    e instanceof SyntaxError ? "Панель вернула некорректный ответ." :
    e instanceof Error ? e.message : "Не удалось войти.");
  } finally { window.clearTimeout(timer); setBusy(false); }
 }
 return <div className="login-shell"><div className="login-theme"><ThemeControl/></div><div className="atlas-login-frame"><aside className="atlas-login-brand"><div className="atlas-login-logo"><BrandLogo/></div><div className="atlas-login-secure"><LockOutlined/> Защищённая авторизация</div></aside><Card className="login-card"><div className="atlas-login-heading"><Typography.Title level={3}>Вход в панель</Typography.Title><Typography.Paragraph type="secondary">Введите данные администратора.</Typography.Paragraph></div><form method="post" onSubmit={submit} noValidate>
  <Form component={false} layout="vertical">
   <Form.Item label="Логин" htmlFor="username" required>
    <Input id="username" name="username" prefix={<UserOutlined/>} autoComplete="username"/>
   </Form.Item>
   <Form.Item label="Пароль" htmlFor="password" required>
    <Input.Password id="password" name="password" prefix={<LockOutlined/>} autoComplete="current-password"/>
   </Form.Item>
   <Form.Item label="Код TOTP (если включён)" htmlFor="code">
    <Input id="code" name="code" prefix={<KeyOutlined/>} inputMode="numeric" autoComplete="one-time-code" maxLength={6}/>
   </Form.Item>
   {error && <Alert role="alert" type="error" showIcon message={error}/>}
   <Button type="primary" htmlType="submit" block loading={busy} icon={<LockOutlined/>}>{busy?"Выполняется вход…":"Войти"}</Button>
  </Form>
 </form>
 <Typography.Text type="secondary" className="login-hint">Сессия защищена HttpOnly-cookie и автоматически завершается через 12 часов.</Typography.Text></Card></div></div>}
export default Login;
