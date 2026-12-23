import type {PanelUser} from "../../shared/models";
export type UserFilter="all"|"online"|"offline"|"disabled";
export function filterUsers(users:PanelUser[],query:string,filter:UserFilter):PanelUser[]{
 const term=query.trim().toLowerCase();
 return users.filter(user=>(!term||user.username.toLowerCase().includes(term))&&(filter==="all"||(filter==="online"&&user.online)||(filter==="offline"&&!user.online)||(filter==="disabled"&&user.disabled)));
}
export function summarizeUsers(users:PanelUser[]){
 return {total:users.length,online:users.filter(u=>u.online).length,enabled:users.filter(u=>!u.disabled).length,devices:users.reduce((n,u)=>n+(u.active_devices??0),0)};
}

export function currentProxyPassword(link:string,username:string){
 const url=new URL(link);
 if(url.protocol!=="naive+https:"||decodeURIComponent(url.username)!==username||!url.password)throw Error("Проверьте профиль пользователя");
 return decodeURIComponent(url.password);
}
