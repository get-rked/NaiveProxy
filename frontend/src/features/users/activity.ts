import type { PanelUser } from "../../shared/models";

export type ActivityDelta = {
  full: boolean;
  users: PanelUser[];
  removed: string[];
};

export function applyActivity(
  prev: PanelUser[],
  event: ActivityDelta,
): PanelUser[] {
  if (event.full) return event.users;
  const rows = new Map(prev.map((row) => [row.username, row]));
  for (const name of event.removed) rows.delete(name);
  for (const user of event.users) rows.set(user.username, user);
  return Array.from(rows.values());
}

// Reopen after normal server rotation. When SSE cannot be used (old panel,
// buffering intermediary or exhausted stream budget), switch to bounded polling.
export function watchActivity(
  update: (delta: ActivityDelta) => void,
  poll: () => void,
): () => void {
  let stream: EventSource | undefined;
  let timer: number | undefined;
  let stopped = false;
  function close() {
    window.clearTimeout(timer);
    stream?.close();
    stream = undefined;
  }
  function fallback() {
    close();
    if (stopped) return;
    poll();
    timer = window.setTimeout(fallback, 5000);
  }
  function start() {
    if (stopped) return;
    if (!window.EventSource) return fallback();
    try {
      const current = new EventSource("api/events");
      stream = current;
      timer = window.setTimeout(fallback, 10000);
      current.onmessage = (event) => {
        if (stream !== current) return;
        try {
          const delta: ActivityDelta = JSON.parse(event.data);
          if (!Array.isArray(delta.users) || !Array.isArray(delta.removed))
            return fallback();
          window.clearTimeout(timer);
          timer = window.setTimeout(fallback, 45000);
          update(delta);
        } catch {
          fallback();
        }
      };
      current.addEventListener("renew", () => {
        if (stream !== current) return;
        close();
        timer = window.setTimeout(start, 250);
      });
      current.onerror = () => {
        if (stream === current) fallback();
      };
    } catch {
      fallback();
    }
  }
  start();
  return () => {
    stopped = true;
    close();
  };
}
