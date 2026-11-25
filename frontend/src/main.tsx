import React from "react";
import ReactDOM from "react-dom/client";
import { ConfigProvider, Layout, Menu, Card, Statistic, Row, Col, Typography, theme } from "antd";
import { AppstoreOutlined, TeamOutlined, GlobalOutlined, SafetyCertificateOutlined, CloudServerOutlined } from "@ant-design/icons";
import "antd/dist/reset.css";
import "./style.css";
const {Header,Sider,Content}=Layout;
function App(){
 return <ConfigProvider theme={{algorithm:theme.defaultAlgorithm}}>
  <Layout className="shell">
   <Sider breakpoint="lg" collapsedWidth="0" theme="light">
    <div className="brand">NaiveProxy Manager</div>
    <Menu mode="inline" defaultSelectedKeys={["overview"]} items={[
     {key:"overview",icon:<AppstoreOutlined/>,label:"Обзор"},
     {key:"users",icon:<TeamOutlined/>,label:"Пользователи"},
     {key:"domains",icon:<GlobalOutlined/>,label:"Домены и Self-SNI"},
     {key:"instances",icon:<CloudServerOutlined/>,label:"Экземпляры"},
     {key:"tls",icon:<SafetyCertificateOutlined/>,label:"TLS и сертификаты"}
    ]}/>
   </Sider>
   <Layout><Header className="topbar">Панель управления</Header><Content className="content">
    <Typography.Title level={3}>Обзор системы</Typography.Title>
    <Row gutter={[16,16]}>
     <Col xs={24} sm={12} xl={6}><Card><Statistic title="Пользователи" value="—"/></Card></Col>
     <Col xs={24} sm={12} xl={6}><Card><Statistic title="Домены" value="—"/></Card></Col>
     <Col xs={24} sm={12} xl={6}><Card><Statistic title="Экземпляры" value="—"/></Card></Col>
     <Col xs={24} sm={12} xl={6}><Card><Statistic title="Состояние TLS" value="Не настроено"/></Card></Col>
    </Row>
    <Card className="welcome"><Typography.Title level={4}>NaiveProxy Manager</Typography.Title><Typography.Paragraph>Базовый интерфейс готов. Подключение экранов к API будет добавляться по мере реализации модулей.</Typography.Paragraph></Card>
   </Content></Layout>
  </Layout>
 </ConfigProvider>
}
ReactDOM.createRoot(document.getElementById("root")!).render(<React.StrictMode><App/></React.StrictMode>);
