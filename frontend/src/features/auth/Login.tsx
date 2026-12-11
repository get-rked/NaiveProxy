import React,{useState} from "react";
import {Button,Card,Form,Input,Typography,message} from "antd";
import {LockOutlined,SafetyCertificateOutlined} from "@ant-design/icons";
import {post} from "../../shared/api";
import type {LoginResponse} from "../../shared/models";
import "../../style.css";
import {ThemeControl} from "../../app/PanelTheme";

function Login(){const [busy,setBusy]=useState(false);const [form]=Form.useForm();async function submit(v:{username:string;password:string;code?:string}){setBusy(true);try{const d=await post<LoginResponse,typeof v>("api/login",v);sessionStorage.setItem("np-csrf-token",d.csrf_token);location.replace("./")}catch(e){message.error(e instanceof Error?e.message:"Не удалось войти")}finally{setBusy(false)}}return <div className="login-shell"><div className="login-theme"><ThemeControl/></div><Card className="login-card"><div className="login-mark"><SafetyCertificateOutlined/></div><Typography.Title level={3}>NaiveProxy Manager</Typography.Title><Typography.Paragraph type="secondary">Войдите с логином и паролем администратора, созданными при установке.</Typography.Paragraph><Form form={form} layout="vertical" onFinish={submit}><Form.Item name="username" label="Логин" rules={[{required:true}]}><Input autoComplete="username"/></Form.Item><Form.Item name="password" label="Пароль" rules={[{required:true}]}><Input.Password autoComplete="current-password"/></Form.Item><Form.Item name="code" label="Код TOTP (если включён)"><Input inputMode="numeric" autoComplete="one-time-code" maxLength={6}/></Form.Item><Button type="primary" htmlType="submit" block loading={busy} icon={<LockOutlined/>}>Войти</Button></Form><Typography.Text type="secondary" className="login-hint">Сессия защищена HttpOnly-cookie и автоматически завершается через 12 часов.</Typography.Text></Card></div>}
export default Login;
