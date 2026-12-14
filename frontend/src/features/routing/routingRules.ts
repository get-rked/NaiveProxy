export type Action="direct"|"proxy"|"block";
export type Kind="domain"|"ip"|"asn"|"country"|"lan"|"ads"|"apple"|"torrent";
export type Rule={action:Action;kind:Kind;value:string};
export type Routing={
 enabled:boolean;direct_ru:boolean;direct_by:boolean;direct_lan:boolean;block_ads:boolean;direct_apple?:boolean;block_torrent?:boolean;
 split_dns:boolean;sniff:boolean;interval:string;direct_dns?:string;proxy_dns?:string;proxy_dns_tls_name?:string;
 direct:string[];proxy:string[];reject:string[];rules?:Rule[]|null;
};
export const actions:{value:Action;label:string;color:string}[]=[
 {value:"proxy",label:"Proxy",color:"blue"},{value:"direct",label:"Direct",color:"green"},{value:"block",label:"Block",color:"red"}
];
export const kinds:{value:Kind;label:string}[]=[
 {value:"domain",label:"Домен / поддомены"},{value:"ip",label:"IP / CIDR"},{value:"asn",label:"ASN (MMDB)"},
 {value:"country",label:"Страна: домены и GeoIP"},{value:"lan",label:"Локальная сеть"},{value:"ads",label:"Реклама и трекеры"},
 {value:"apple",label:"Сервисы Apple"},{value:"torrent",label:"BitTorrent и торрент-трекеры"}
];
export const preset=(action:Action,kind:Kind,value=""):Rule=>({action,kind,value});
export const defaultRules=():Rule[]=>[
 preset("block","torrent"),preset("block","ads"),preset("direct","lan"),preset("direct","apple"),
 preset("direct","country","ru"),preset("direct","country","by")
];
function legacyKind(value:string):Kind{
 if(/^as\d+$/i.test(value))return "asn";
 if(value.includes("/")||value.includes(":")||/^\d+\.\d+\.\d+\.\d+$/.test(value))return "ip";
 return "domain";
}
export const isPinned=(r:Rule):boolean=>r.kind==="torrent"&&r.action==="block";
export const prioritizeRules=(rows:Rule[]):Rule[]=>[...rows.filter(isPinned),...rows.filter(r=>!isPinned(r))];
export function normalizeRouting(p:Routing):Routing{
 if(Array.isArray(p.rules))return {...p,rules:prioritizeRules(p.rules),direct_dns:p.direct_dns||"77.88.8.8",proxy_dns:p.proxy_dns||"1.1.1.1",proxy_dns_tls_name:p.proxy_dns_tls_name||""};
 const rules:Rule[]=[];
 if(p.block_torrent!==false)rules.push(preset("block","torrent"));
 for(const [action,values] of [["block",p.reject],["proxy",p.proxy],["direct",p.direct]] as const){
  for(const value of values||[])rules.push(preset(action,legacyKind(value),value));
 }
 if(p.block_ads)rules.push(preset("block","ads"));
 if(p.direct_lan)rules.push(preset("direct","lan"));
 if(p.direct_apple!==false)rules.push(preset("direct","apple"));
 if(p.direct_ru)rules.push(preset("direct","country","ru"));
 if(p.direct_by)rules.push(preset("direct","country","by"));
 return {...p,rules,direct_dns:p.direct_dns||"77.88.8.8",proxy_dns:p.proxy_dns||"1.1.1.1",proxy_dns_tls_name:p.proxy_dns_tls_name||""};
}
export function moveRule(rows:Rule[],from:number,to:number):Rule[]{
 if(from<0||to<0||from>=rows.length||to>=rows.length||from===to||isPinned(rows[from])||isPinned(rows[to]))return rows;
 const result=[...rows];const [row]=result.splice(from,1);result.splice(to,0,row);return result;
}
export function ruleLabel(r:Rule):string{
 if(r.kind==="country")return r.value==="ru"?"Россия — домены и GeoIP":"Беларусь — домены и GeoIP";
 if(r.kind==="domain"||r.kind==="ip"||r.kind==="asn")return r.kind==="asn"?r.value.toUpperCase():r.value;
 return kinds.find(k=>k.value===r.kind)?.label||r.kind;
}
export function ruleKey(r:Rule):string{return r.kind+":"+r.value.trim().toLowerCase().replace(/^\./,"")}
