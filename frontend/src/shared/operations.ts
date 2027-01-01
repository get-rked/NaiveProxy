import {ApiError, $} from "./api";

type OperationSnapshot = {
  operation_id:string;
  status:string;
  error?:string;
  phase?:string;
  elapsed_ms?:string;
};

const labels: Record<string,string> = {
  validate:"Проверка настроек…",prepare:"Подготовка конфигурации…",
  export:"Обновление профилей…",reload:"Применение настроек Caddy…",
  restart:"Перезапуск Caddy…",check:"Проверка доступности…",
  apply:"Применение изменений…",firewall:"Обновление правил доступа…",
  rollback:"Восстановление прежних настроек…",
};
const transientStatusCodes = new Set([502,503,504]);

export async function waitForOperation(operationID:string,onDisconnect?:()=>void,progress?:(label:string)=>void,confirmAccess?:()=>Promise<boolean>):Promise<void>{
  const deadline=Date.now()+450000;
  let delay=200,unreachableSince=0;
  while(Date.now()<deadline){
    await new Promise<void>(resolve=>setTimeout(resolve,delay));
    delay=Math.min(1500,Math.ceil(delay*1.5));
    let snapshot:OperationSnapshot;
    const controller=new AbortController();
    const timeout=setTimeout(()=>controller.abort(),Math.max(1,Math.min(8000,deadline-Date.now())));
    try{
      snapshot=await $<OperationSnapshot>("api/operations/"+encodeURIComponent(operationID),{signal:controller.signal});
    }catch(error){
      if(error instanceof ApiError){
        if(!transientStatusCodes.has(error.status))throw error;
      }else if(!(error instanceof TypeError)&&!controller.signal.aborted)throw error;
      if(!unreachableSince)unreachableSince=Date.now();
      progress?.("Ожидание связи с панелью…");
      if(onDisconnect && Date.now()-unreachableSince>=5000){onDisconnect();return}
      continue;
    }finally{clearTimeout(timeout)}
    unreachableSince=0;
    if(snapshot.operation_id!==operationID)throw new Error("Сервер вернул другую операцию");
    if(snapshot.status==="succeeded")return;
    if(snapshot.status==="failed")throw new Error(snapshot.error||"Операция завершилась с ошибкой");
    if(snapshot.phase==="confirm" && confirmAccess){
      progress?.("Подтверждение доступа к панели…");
      if(await confirmAccess())return;
    }
    progress?.(labels[snapshot.phase||""]||"Применение изменений…");
  }
  throw new Error("Сервер не подтвердил результат. Проверьте состояние операции перед повтором.");
}
