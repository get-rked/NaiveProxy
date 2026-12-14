import React from "react";
import ReactDOM from "react-dom/client";
import {PanelTheme} from "./app/PanelTheme";
import "antd/dist/reset.css";
import "./style.css";
import Login from "./features/auth/Login";
import AppShell from "./app/AppShell";
import {usePanelController} from "./app/usePanelController";
function App(){
 const panel=usePanelController();
 return <AppShell status={panel.status} users={panel.users} connections={panel.connections} loading={panel.loading} diagnostic={panel.diagnostic} holder={panel.holder} onRefresh={panel.refresh} onMutateUser={panel.mutateUser} onLoadUserLinks={panel.loadUserLinks} onLoadUserSubscription={panel.loadUserSubscription} onCheckTLS={()=>void panel.checkTLS()} onUpdateConnection={panel.updateConnection} onSaveAccount={panel.saveAccount} onLogout={()=>void panel.logout()}/>;
}
if(!location.pathname.endsWith("/")&&!location.pathname.endsWith("/login")){history.replaceState(null,"",location.pathname+"/"+location.search+location.hash);}
const nonce=document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content||"";
const page=location.pathname.endsWith("/login")?<Login/>:<App/>;
ReactDOM.createRoot(document.getElementById("root")!).render(<PanelTheme nonce={nonce}>{page}</PanelTheme>);
