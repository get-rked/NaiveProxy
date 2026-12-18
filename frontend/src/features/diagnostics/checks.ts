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
