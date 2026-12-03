import {$} from "./api";

type OperationSnapshot = {
  operation_id: string;
  status: "accepted" | "running" | "succeeded" | "failed" | string;
};

export async function waitForOperation(operationID: string): Promise<void> {
  for (let attempt = 0; attempt < 300; attempt++) {
    await new Promise<void>(resolve => setTimeout(resolve, 1500));
    const snapshot = await $<OperationSnapshot>("api/v1/operations/" + encodeURIComponent(operationID));
    if (snapshot.status === "succeeded") return;
    if (snapshot.status === "failed") throw new Error("Операция завершилась с ошибкой");
  }
  throw new Error("Истекло время ожидания операции");
}
