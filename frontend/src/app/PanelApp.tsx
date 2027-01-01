import React from "react";
import {TeamHome} from "./Team";
import {$} from "../shared/api";
import AppShell from "./AppShell";
import { usePanelController } from "./usePanelController";

export default function PanelApp() {
  const [role,set]=React.useState<string>();
  const [failed,fail]=React.useState(false);
  React.useEffect(()=>{void $<{role?:string}>("api/account").then(v=>set(v.role||"")).catch(()=>fail(true))},[]);
  if(failed)return <button onClick={()=>location.reload()}>Повторить подключение</button>;
  if(role===undefined)return <div role="status">Загрузка…</div>;
  return role?<TeamHome role={role}/>:<Owner/>;
}
function Owner(){
  const panel = usePanelController();
  return (
    <AppShell
      status={panel.status}
      users={panel.users}
      connections={panel.connections}
      loading={panel.loading}
      diagnostic={panel.diagnostic}
      holder={panel.holder}
      onRefresh={panel.refresh}
      onMutateUser={panel.mutateUser}
      onLoadUserLinks={panel.loadUserLinks}
      onLoadUserSubscription={panel.loadUserSubscription}
      onCheckTLS={() => void panel.checkTLS()}
      onUpdateConnection={panel.updateConnection}
      onSaveAccount={panel.saveAccount}
      onLogout={() => void panel.logout()}
    />
  );
}
