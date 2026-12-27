import {ApiError, $} from "./api";

type OperationSnapshot = {
  operation_id: string;
  status: "accepted" | "running" | "succeeded" | "failed" | string;
  error?: string;
};

const transientStatusCodes = new Set([502, 503, 504]);

export async function waitForOperation(operationID: string, onDisconnect?: () => void): Promise<void> {
  let disconnected = 0;
  let lastTransientError: unknown;
  for (let attempt = 0; attempt < 300; attempt++) {
    await new Promise<void>(resolve => setTimeout(resolve, 1500));
    let snapshot: OperationSnapshot;
    try {
      snapshot = await $<OperationSnapshot>("api/operations/" + encodeURIComponent(operationID));
    } catch (error) {
      if (error instanceof ApiError) {
        if (!transientStatusCodes.has(error.status)) throw error;
      } else if (!(error instanceof TypeError)) {
        throw error;
      }
      if (onDisconnect && ++disconnected === 3) { onDisconnect(); return; }
      lastTransientError = error;
      continue;
    }
    disconnected = 0;
    if (snapshot.status === "succeeded") return;
    if (snapshot.status === "failed") throw new Error(snapshot.error || "Операция завершилась с ошибкой");
  }
  if (lastTransientError) {
    throw new Error("Панель временно недоступна во время операции. Обновите страницу и проверьте состояние операции.");
  }
  throw new Error("Истекло время ожидания операции");
}
