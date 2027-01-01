import React from "react";
import ReactDOM from "react-dom/client";
import { PanelTheme } from "./app/PanelTheme";
import "antd/dist/reset.css";
import "./style.css";

let layout:string|null=null;
try { layout=localStorage.getItem("np-layout"); } catch { /* Storage is optional. */ }
const mobile = (window.matchMedia("(display-mode: standalone)").matches && layout !== "desktop") || layout === "mobile";
if (mobile) {
  document.querySelector('meta[name=viewport]')?.setAttribute("content","width=device-width, initial-scale=1, viewport-fit=cover");
}
const login = location.pathname.endsWith("/login");
if (!login && !location.pathname.endsWith("/")) {
  history.replaceState(
    null,
    "",
    location.pathname + "/" + location.search + location.hash,
  );
}

// Only download the controller, navigation and dashboard after sign-in.
const Page = login
  ? React.lazy(() => import("./features/auth/Login"))
  : React.lazy(() => import("./app/PanelApp"));

// Open tabs can still reference old hashed chunks after an upgrade.
// Offer a manual reload so an unreachable server cannot cause a reload loop.
class PageBoundary extends React.Component<React.PropsWithChildren> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <main className="content" role="alert">
        <p>Не удалось открыть страницу. Проверьте соединение и обновите панель.</p>
        <button type="button" onClick={() => location.reload()}>
          Обновить страницу
        </button>
      </main>
    );
  }
}

const nonce =
  document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content ||
  "";
ReactDOM.createRoot(document.getElementById("root")!).render(
  <PageBoundary>
    <PanelTheme nonce={nonce}>
      <React.Suspense fallback={<div role="status">Загрузка…</div>}>
        <Page />
      </React.Suspense>
    </PanelTheme>
  </PageBoundary>,
);
