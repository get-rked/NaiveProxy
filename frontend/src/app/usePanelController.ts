import { applyActivity, watchActivity } from "../features/users/activity";
import { useCallback, useEffect, useState, useRef } from "react";
import { message, Modal } from "antd";
import { $, post } from "../shared/api";
import { waitForOperation } from "../shared/operations";
import type {
  AccountUpdate,
  AcceptedOperation,
  Bundle,
  Conn,
  ConnectionDiagnostics,
  ConnectionUpdate,
  Status,
  UserMutation,
  UsersResponse,
  ConnectionsResponse,
  PanelUser,
} from "../shared/models";

export function usePanelController() {
  const [status, setStatus] = useState<Status>();
  const [users, setUsers] = useState<PanelUser[]>([]);
  const [connections, setConnections] = useState<Conn[]>([]);
  const [loading, setLoading] = useState(false);
  const [diagnostic, setDiagnostic] = useState<ConnectionDiagnostics>();
  const [toast, holder] = message.useMessage();

  const userRequest = useRef(0),
    pending = useRef(false),
    mutating = useRef(false);
  const reloadUsers = useCallback(async () => {
    const id = ++userRequest.current;
    const { users = [] } = await $<UsersResponse>("api/users/activity");
    if (id !== userRequest.current) return;
    setUsers(users);
    setStatus((old) =>
      old
        ? {
            ...old,
            user_count: users.length,
            users_configured: users.length > 0,
          }
        : old,
    );
  }, []);
  const refresh = useCallback(async () => {
    const id = ++userRequest.current;
    setLoading(true);
    try {
      const [nextStatus, userResult, connectionResult] = await Promise.all([
        $<Status>("api/status"),
        $<UsersResponse>(location.hash==="#users"?"api/users/activity?initial=1":"api/users/activity"),
        $<ConnectionsResponse>("api/connections"),
      ]);
      setStatus(nextStatus);
      if (id === userRequest.current) setUsers(userResult.users || []);
      setConnections(connectionResult.connections || []);
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : "Не удалось обновить данные",
      );
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    const url = new URL(location.href);
    const op = url.searchParams.get("pending_connection");
    if (op && /^[0-9a-f]{64}$/.test(op)) {
      url.searchParams.delete("pending_connection");
      history.replaceState(null, "", url);
      void (async () => {
        await $("api/users/activity");
        for (let i=0;i<120;i++) {
          try { await post("api/connection/confirm",{id:op}); break; }
          catch { await new Promise(resolve=>setTimeout(resolve,750)); }
        }
        await waitForOperation(op);
      })()
        .then(
          () => toast.success("Подключение обновлено"),
          () =>
            toast.warning(
              "Не удалось подтвердить смену порта. Проверьте прежний адрес и журнал операций.",
            ),
        )
        .finally(refresh);
    } else void refresh();
  }, [refresh, toast]);
  useEffect(() => {
    const poll = () => {
      if (
        document.hidden ||
        pending.current ||
        mutating.current ||
        !["#users", "#overview", "#security", ""].includes(location.hash)
      )
        return;
      pending.current = true;
      void reloadUsers()
        .catch(() => {})
        .finally(() => {
          pending.current = false;
        });
    };
    let stop = () => {};
    const bind = () => {
      stop();
      if (document.hidden) return;
      if (location.hash === "#users") {
        let rows: PanelUser[] = [];
        stop = watchActivity((delta) => {
          rows = applyActivity(rows, delta);
          if (mutating.current) return;
          ++userRequest.current;
          setUsers(rows);
          setStatus((old) =>
            old
              ? {
                  ...old,
                  user_count: rows.length,
                  users_configured: rows.length > 0,
                }
              : old,
          );
        }, poll);
      } else if (["#overview", "#security", ""].includes(location.hash)) {
        const timer = window.setInterval(poll, 30000);
        stop = () => window.clearInterval(timer);
      }
    };
    bind();
    document.addEventListener("visibilitychange", bind);
    window.addEventListener("hashchange", bind);
    return () => {
      stop();
      document.removeEventListener("visibilitychange", bind);
      window.removeEventListener("hashchange", bind);
    };
  }, [reloadUsers]);

  const mutateUser = useCallback(
    async (
      { action, payload }: UserMutation,
      progress?: (label: string) => void,
    ) => {
      if (mutating.current) {
        toast.warning("Дождитесь завершения операции");
        throw new Error("busy");
      }
      mutating.current = true;
      ++userRequest.current;
      try {
        if (action === "update") {
          await post("api/users/update", payload);
        } else {
          const accepted = await post<
            AcceptedOperation,
            UserMutation["payload"]
          >("api/users/" + action, payload);
          await waitForOperation(accepted.operation_id, undefined, progress);
        }
        toast.success("Изменения применены");
        void reloadUsers().catch(() =>
          toast.warning("Обновите список пользователей"),
        );
      } catch (error) {
        toast.error(
          error instanceof Error ? error.message : "Операция не выполнена",
        );
        throw error;
      } finally {
        mutating.current = false;
      }
    },
    [reloadUsers, toast],
  );

  const loadUserLinks = useCallback(
    async (username: string): Promise<Bundle> => {
      return await $("api/users/" + encodeURIComponent(username) + "/clients");
    },
    [],
  );

  const loadUserSubscription = useCallback(
    async (username: string): Promise<string> => {
      const result = await $<{ url: string }>(
        "api/users/" + encodeURIComponent(username) + "/subscription",
      );
      return window.location.origin + result.url;
    },
    [],
  );

  const checkTLS = useCallback(async () => {
    try {
      setDiagnostic(await $("api/connection/diagnostics"));
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : "Проверка не выполнена",
      );
    }
  }, [toast]);

  const updateConnection = useCallback(
    async (values: ConnectionUpdate, progress: (label: string) => void) => {
      try {
        const changedPort =
          values.listen_port !==
          (status?.listen_port || connections[0]?.port || 443);
        const accepted = await post<AcceptedOperation, ConnectionUpdate & { confirm_port:boolean }>(
          "api/connection/update",
          { ...values, confirm_port: true },
        );
        let disconnected = false,confirmed = false;
        await waitForOperation(
          accepted.operation_id,
          changedPort
            ? () => {
                disconnected = true;
              }
            : undefined,
          progress,
          async () => {
            if (changedPort) {
              disconnected = true;
              return true;
            }
            if(!confirmed){await post("api/connection/confirm", {id:accepted.operation_id});confirmed=true;}
            return false;
          },
        );
        if (changedPort) {
          const next = new URL(window.location.href);
          next.port = String(values.listen_port);
          if (disconnected)
            next.searchParams.set("pending_connection", accepted.operation_id);
          Modal.info({
            title: disconnected
              ? "Результат смены порта ещё не подтверждён"
              : "Порт изменён",
            content:
              (disconnected
                ? "Для подтверждения откройте панель по адресу "
                : "Новый адрес панели — ") +
              next.origin +
              ". Откройте панель в течение 120 секунд. Без подтверждения доступа сервер вернёт прежний порт.",
            okText: "Открыть панель",
            closable: true,
            onOk: () => window.location.assign(next.href),
          });
          return !disconnected;
        }
        toast.success("Подключение обновлено");
        setStatus((old) => (old ? { ...old, ...values } : old));
        if (
          values.http3 !== status?.http3 ||
          values.domain !== status?.domain
        ) {
          void $<ConnectionsResponse>("api/connections")
            .then((r) => setConnections(r.connections || []))
            .catch(() => toast.warning("Обновите список подключений"));
          void checkTLS();
        }
        return true;
      } catch (error) {
        toast.error(
          error instanceof Error
            ? error.message
            : "Ошибка изменения подключения",
        );
        return false;
      }
    },
    [checkTLS, toast, status, connections],
  );

  const saveAccount = useCallback(async (values: AccountUpdate) => {
    try {
      const { kind, ...payload } = values;
      await post("api/account/" + kind, payload);
      sessionStorage.removeItem("np-csrf-token");
      message.success(
        values.kind === "username"
          ? "Логин изменён. Войдите заново."
          : "Пароль изменён. Войдите заново.",
      );
      location.replace("login");
    } catch (error) {
      message.error(
        error instanceof Error
          ? error.message
          : "Не удалось обновить учётные данные",
      );
    }
  }, []);

  const logout = useCallback(async () => {
    try {
      await post("api/logout", {});
    } catch {}
    sessionStorage.removeItem("np-csrf-token");
    location.replace("login");
  }, []);

  return {
    status,
    users,
    connections,
    loading,
    diagnostic,
    holder,
    refresh,
    mutateUser,
    loadUserLinks,
    loadUserSubscription,
    checkTLS,
    updateConnection,
    saveAccount,
    logout,
  };
}
