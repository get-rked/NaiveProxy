export type Action="direct"|"proxy"|"block";
export type Kind="domain"|"ip"|"asn"|"geo"|"geosite"|"torrent";
export type Rule={action:Action;kind:Kind;value:string};
type LegacyRule={action:Action;kind:Kind|"country"|"lan"|"ads"|"apple";value:string};
export type Routing={
 enabled:boolean;direct_ru:boolean;direct_by:boolean;direct_lan:boolean;block_ads:boolean;direct_apple?:boolean;block_torrent?:boolean;routing_version?:number;
 split_dns:boolean;sniff:boolean;interval:string;direct_dns?:string;proxy_dns?:string;proxy_dns_tls_name?:string;
 direct:string[];proxy:string[];reject:string[];rules?:LegacyRule[]|null;
};
export type EditorRouting=Omit<Routing,"rules">&{rules:Rule[];routing_version:number;block_torrent:boolean};
export const actions:{value:Action;label:string;color:string}[]=[
 {value:"proxy",label:"Proxy",color:"blue"},{value:"direct",label:"Direct",color:"green"},{value:"block",label:"Block",color:"red"}
];
export const kinds:{value:Kind;label:string}[]=[
 {value:"geo",label:"geo: — GeoIP"},{value:"geosite",label:"geosite: — доменные наборы"},
 {value:"domain",label:"domain: — домен и поддомены"},{value:"ip",label:"ip: — IP / CIDR"},{value:"asn",label:"asn: — ASN из MMDB"}
];
export const preset=(action:Action,kind:Kind,value=""):Rule=>({action,kind,value});
const appleRanges=["17.0.0.0/8","2403:300::/32","2620:149::/32","2a01:b740::/32"];
function expand(r:LegacyRule):Rule[]{
 const a=r.action;
 switch(r.kind){
 case "country":return [...(r.value==="ru"?["ru","su","xn--p1ai"]:["by","xn--90ais"]).map(v=>preset(a,"domain",v)),preset(a,"geo",r.value)];
 case "lan":return [preset(a,"geo","private")];
 case "ads":return [preset(a,"geosite","category-ads-all")];
 case "apple":return [preset(a,"geosite","apple"),...appleRanges.map(v=>preset(a,"ip",v))];
 default:return [preset(a,r.kind,r.value)];
 }
}
export const defaultRules=():Rule[]=>[
 ...expand({action:"block",kind:"ads",value:""}),
 ...expand({action:"direct",kind:"lan",value:""}),
 ...expand({action:"direct",kind:"apple",value:""}),
 ...expand({action:"direct",kind:"country",value:"ru"}),
 ...expand({action:"direct",kind:"country",value:"by"})
];
function legacyKind(value:string):Kind{
 if(/^as\d+$/i.test(value))return "asn";
 if(value.includes("/")||value.includes(":")||/^\d+\.\d+\.\d+\.\d+$/.test(value))return "ip";
 return "domain";
}
export function normalizeRouting(p:Routing):EditorRouting{
 const legacy:LegacyRule[]=[];
 let block_torrent=p.block_torrent!==false;
 if(Array.isArray(p.rules)){
  if((p.routing_version||0)<2)block_torrent=p.rules.some(r=>r.kind==="torrent"&&r.action==="block");
  legacy.push(...p.rules.filter(r=>r.kind!=="torrent"||r.action!=="block"));
 }else{
  for(const [action,values] of [["block",p.reject],["proxy",p.proxy],["direct",p.direct]] as const){
   for(const value of values||[])legacy.push(preset(action,legacyKind(value),value));
  }
  if(p.block_ads)legacy.push({action:"block",kind:"ads",value:""});
  if(p.direct_lan)legacy.push({action:"direct",kind:"lan",value:""});
  if(p.direct_apple!==false)legacy.push({action:"direct",kind:"apple",value:""});
  if(p.direct_ru)legacy.push({action:"direct",kind:"country",value:"ru"});
  if(p.direct_by)legacy.push({action:"direct",kind:"country",value:"by"});
 }
 const seen=new Set<string>();
 const rules=legacy.flatMap(expand).filter(r=>{const key=ruleKey(r);if(seen.has(key))return false;seen.add(key);return true});
 return {...p,routing_version:2,block_torrent,rules,direct_dns:p.direct_dns||"77.88.8.8",proxy_dns:p.proxy_dns||"1.1.1.1",proxy_dns_tls_name:p.proxy_dns_tls_name||""};
}
export function moveRule(rows:Rule[],from:number,to:number):Rule[]{
 if(from<0||to<0||from>=rows.length||to>=rows.length||from===to)return rows;
 const result=[...rows];const [row]=result.splice(from,1);result.splice(to,0,row);return result;
}
export function ruleLabel(r:Rule):string{
 if(r.kind==="torrent")return "protocol:bittorrent (legacy)";
 return r.kind+":"+(r.kind==="asn"?r.value.toLowerCase().replace(/^as/,""):r.value);
}
export function ruleKey(r:Rule):string{return ruleLabel({...r,value:r.value.trim().toLowerCase().replace(/^\./,"")})}
