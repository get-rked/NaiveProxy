import React from "react";
import AppShell from "./AppShell";
import { usePanelController } from "./usePanelController";

export default function PanelApp() {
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
