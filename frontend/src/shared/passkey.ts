import {$,post} from "./api";

interface OptionsJSON {
 parseCreationOptionsFromJSON:(data:unknown)=>PublicKeyCredentialCreationOptions;
 parseRequestOptionsFromJSON:(data:unknown)=>PublicKeyCredentialRequestOptions;
}
export async function useKey(register:boolean,credentials:Record<string,string>={}){
 const keys=window.PublicKeyCredential as unknown as OptionsJSON;
 if(!keys?.parseCreationOptionsFromJSON||!keys.parseRequestOptionsFromJSON)throw Error("Этот браузер не поддерживает вход по ключу. Обновите браузер или войдите с паролем.");
 const path="api/key/"+(register?"register":"login");
 const start=await post<{token:string;options:{publicKey:unknown}}>(path+"/start",credentials);
 const data=start.options.publicKey;
 const credential=register?await navigator.credentials.create({publicKey:keys.parseCreationOptionsFromJSON(data)}):await navigator.credentials.get({publicKey:keys.parseRequestOptionsFromJSON(data)});
 if(!credential)throw Error("Подтверждение отменено");
 const result=await $<{csrf_token?:string}>(path+"/finish",{method:"POST",
  headers:{"Content-Type":"application/json","X-NP-Challenge":start.token,"X-CSRF-Token":sessionStorage.getItem("np-csrf-token")||""},
  body:JSON.stringify(credential)});
 if(!register){
  if(!result.csrf_token)throw Error("Сессия не создана");
  sessionStorage.setItem("np-csrf-token",result.csrf_token);
  location.replace("./");
 }
}
