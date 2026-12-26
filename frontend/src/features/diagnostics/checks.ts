export type Check={key:string;label:string;status:"ok"|"error"|"skipped"|"warning";detail:string;checked_at:string;duration_ms:number};
export function mergeResults(old:Check[],fresh:Check[]){
 const byKey=new Map(fresh.map(c=>[c.key,c]));
 return old.map(c=>byKey.get(c.key)??c);
}
export const needsAttention=(c:Check)=>c.status==="error"||c.status==="warning";
// Explicit allowlist. Details may include addresses or environment-specific data.
export function safeReport(checks:Check[]){
 return JSON.stringify({version:1,checks:checks.map(({key,status,checked_at,duration_ms})=>({key,status,checked_at,duration_ms}))},null,2);
}

const sections = [
 ["Защита панели", ["fail2ban","panel_jail"]],
 ["Домены и сертификаты", ["domain","probe","local_domain","local_probe","tls","renewal"]],
 ["Службы и конфигурация", ["manager","panel","bridge","caddy","config","caddy_config","integrity","control"]],
 ["Транспорт и маршрутизация", ["h2","h3","outbounds","routing","profile","geo","upstream"]],
 ["Данные и пользователи", ["storage","traffic","policies","subscriptions","backups"]]
] as const;
export function groupChecks(checks:Check[]){
 const groups=new Map<string,Check[]>();
 for(const c of checks){
  const name=sections.find(([,keys])=>(keys as readonly string[]).includes(c.key))?.[0]??"Другие проверки";
  if(!groups.has(name))groups.set(name,[]);
  groups.get(name)!.push(c);
 }
 return [...groups].sort((a,b)=>{
  const rank=(items:Check[])=>items.some(c=>c.status==="error")?0:items.some(needsAttention)?1:2;
  return rank(a[1])-rank(b[1]);
 });
}
export function retryKeys(keys:string[]){
 const selected=new Set(keys);
 if(selected.has("domain")||selected.has("probe")){selected.add("domain");selected.add("probe")}
 if(selected.has("fail2ban")||selected.has("panel_jail")){selected.add("fail2ban");selected.add("panel_jail")}
 return [...selected];
}
