import RoutingTools from "./RoutingTools";
import {RuleTable,RuleDialog} from "./RuleControls";
import React,{useEffect,useState,useMemo} from "react";
import {Alert,Button,Card,Input,Popconfirm,Select,Space,Switch,Tabs,Tag,Tooltip,Typography,message} from "antd";
import {PlusOutlined,ReloadOutlined} from "@ant-design/icons";
import {actions,kinds,defaultRules,normalizeRouting,moveRule,ruleLabel,ruleKey,preset,type Action,type Kind,type Rule,type Routing,type EditorRouting} from "./routingRules";
import {$,post} from "../../shared/api";
type GeoStatus={refreshing:boolean;countries?:string[];geo_named?:string[];geosites?:string[];databases:{name:string;ready:boolean;updated_at?:string;database_at?:string;size:number;error?:string}[]};
const base="https://cdn.jsdelivr.net/gh/misha-tgshv/shadowrocket-configuration-file@main/";
const sources=[
 {name:"Основная конфигурация sr_ru_geo.conf",url:base+"conf/sr_ru_geo.conf"},
 {name:"Дополнительная конфигурация sr_ru_extended.conf",url:base+"conf/sr_ru_extended.conf"},
 {name:"Исключения custom-proxy.list",url:base+"rules/custom-proxy.list"},
 {name:"Проверка IP domains_ipchecker.list",url:base+"rules/domains_ipchecker.list"},
 {name:"Country (GeoLite2)",url:"https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/Country-without-asn.mmdb"},
 {name:"ASN (GeoLite2)",url:"https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/GeoLite2-ASN.mmdb"}];
function Shadowrocket(){
 return <Space direction="vertical" size="middle" style={{width:"100%"}}>
  <Alert type="info" showIcon message="Shadowrocket — отдельная конфигурация" description="Правила sing-box не применяются к Shadowrocket. Ниже предоставлены исходные файлы и базы GeoLite2. Они обновляются у внешних авторов; перед использованием проверьте содержимое."/>
  <Card title="Инструкция по настройке">
   <ol><li>В разделе «Пользователи» скопируйте персональную ссылку Shadowrocket и добавьте подключение.</li><li>В Shadowrocket откройте Config → + → Download from URL, вставьте URL основной конфигурации. При необходимости импортируйте sr_ru_extended.conf (зависимость основного файла).</li><li>Откройте Settings → GeoLite2 Database. Укажите адрес Country и ASN из таблицы ниже, загрузите базы.</li><li>Выберите загруженную конфигурацию и режим Global Routing → Config. Выберите свой NaiveProxy и проверьте соединение.</li><li>Для обновления используйте Update выбранной конфигурации; исходный файл содержит update-url. Автообновление зависит от версии клиента.</li></ol>
   <Typography.Text type="secondary">HTTPS-декрипция и установка дополнительных CA-сертификатов для маршрутизации не требуются. Файлы не содержат персональных данных подключения нашего сервера.</Typography.Text>
  </Card>
  <Card title="Файлы и ссылки">
   <Space direction="vertical" size="middle" style={{width:"100%"}}>{sources.map(s=><div key={s.url}><Typography.Text strong>{s.name}</Typography.Text><Space.Compact style={{width:"100%",marginTop:6}}><Input readOnly value={s.url}/><Button onClick={()=>void navigator.clipboard.writeText(s.url).then(()=>message.success("Ссылка скопирована")).catch(()=>message.error("Не удалось скопировать ссылку"))}>Копировать</Button><Button href={s.url} target="_blank" rel="noopener noreferrer" download>Скачать / открыть</Button></Space.Compact></div>)}</Space>
   <Typography.Paragraph style={{marginTop:12}}><Typography.Link href="https://github.com/misha-tgshv/shadowrocket-configuration-file/blob/main/conf/sr_ru_geo.conf" target="_blank" rel="noopener noreferrer">Исходный проект конфигурации</Typography.Link></Typography.Paragraph>
  </Card>
 </Space>
}
type Editor={index:number;rule:Rule};

export default function RoutingPage(){
 const [cfg,setCfg]=useState<EditorRouting>();const [loading,setLoading]=useState(false);const [saving,setSaving]=useState(false);const [error,setError]=useState("");
 const [geo,setGeo]=useState<GeoStatus>();const [geoError,setGeoError]=useState("");
 const [editor,setEditor]=useState<Editor>();const [editError,setEditError]=useState("");
 const [previous,setPrevious]=useState<EditorRouting>();
 const [dirty,setDirty]=useState(false);
 const loadGeo=async()=>{try{const latest=await $<GeoStatus>("api/routing/geo");setGeo(old=>old&&JSON.stringify(old)===JSON.stringify(latest)?old:latest);setGeoError("")}catch{setGeoError("Не удалось получить состояние GeoIP/ASN")}};
 const refreshGeo=async()=>{try{await post("api/routing/geo/refresh",{});await loadGeo();message.success("Обновление баз запущено")}catch{message.error("Не удалось запустить обновление баз")}};
 const assign=(p:Routing)=>{setCfg(normalizeRouting(p));setDirty(false);setPrevious(undefined)};
 const load=async()=>{setLoading(true);setError("");try{assign(await $<Routing>("api/routing"))}catch{setError("Не удалось загрузить параметры маршрутизации")}finally{setLoading(false)}};
 useEffect(()=>{void load();void loadGeo();const timer=window.setInterval(()=>{if(!document.hidden)void loadGeo()},60000);return()=>window.clearInterval(timer)},[]);
 useEffect(()=>{if(!geo?.refreshing)return;const id=window.setInterval(()=>void loadGeo(),4000);return()=>window.clearInterval(id)},[geo?.refreshing]);
 const rows=cfg?.rules||[];
 const hasTorrent=!!cfg?.block_torrent||rows.some(r=>!r.disabled&&r.kind==="torrent");
 const {countryOptions,geositeOptions}=useMemo(()=>{
 const countryNames=new Intl.DisplayNames(["ru"],{type:"region"});
 const countryOptions=[{value:"private",label:"geo:private — локальная сеть"},...(geo?.countries||["ru","by"]).map(code=>({value:code,label:"geo:"+code+" — "+(countryNames.of(code.toUpperCase())||code)})),...(geo?.geo_named||[]).filter(code=>code!=="private").map(code=>({value:code,label:"geo:"+code}))];
 const geositeOptions=(geo?.geosites||["apple","category-ads-all"]).map(code=>({value:code,label:"geosite:"+code}));
 return {countryOptions,geositeOptions};
 },[geo]);
 const patch=(p:Partial<EditorRouting>)=>{setPrevious(cfg);setCfg(old=>old?{...old,...p}:old);setDirty(true)};
 const setRows=(next:Rule[])=>patch({rules:next});
 const reset=()=>patch({enabled:true,block_torrent:true,routing_version:2,split_dns:true,sniff:true,interval:"24h",direct_dns:"77.88.8.8",proxy_dns:"1.1.1.1",proxy_dns_tls_name:"",direct_dns_ipv6:"2a02:6b8::feed:ff",proxy_dns_ipv6:"2606:4700:4700::1111",proxy_dns_ipv6_tls_name:"",use_direct_ipv6:false,prefer_proxy_ipv6:false,rules:defaultRules()});
 const openEditor=(index:number)=>{setEditError("");setEditor({index,rule:index<0?preset("direct","domain"): {...rows[index]}})};
 const edit=(changes:Partial<Rule>)=>{setEditError("");setEditor(old=>old?{...old,rule:{...old.rule,...changes}}:old)};
 const commitRule=()=>{
  if(!editor)return;
  const r={...editor.rule,value:editor.rule.value.trim()};
  if(r.kind!=="torrent"&&!r.value){setEditError("Укажите значение правила");return}
  if(r.kind==="asn"&&/^\d+$/.test(r.value))r.value="AS"+r.value;
  if(r.kind==="torrent"&&r.action==="block"){setEditError("Для блокировки используйте отдельный переключатель BitTorrent");return}
  if(rows.some((other,i)=>i!==editor.index&&ruleKey(other)===ruleKey(r))){setEditError("Такое правило уже есть в таблице");return}
  if(editor.index<0&&rows.length>=100){setEditError("Допустимо не более 100 правил");return}
  setRows(editor.index<0?[...rows,r]:rows.map((old,i)=>i===editor.index?r:old));setEditor(undefined)
 };
 const save=async()=>{
  if(!cfg)return;
  if(!cfg.direct_dns?.trim()||!cfg.proxy_dns?.trim()){setError("Укажите оба DNS-адреса");return}
  if(cfg.direct_dns.includes(":")||cfg.proxy_dns.includes(":")){setError("Введите IPv6-адреса в строке IPv6");return}
  if(!cfg.direct_dns_ipv6?.trim()||((cfg.prefer_proxy_ipv6||cfg.proxy_dns_ipv6_tls_name)&&!cfg.proxy_dns_ipv6?.trim())){setError("Укажите IPv6-адрес DNS");return}
  setSaving(true);setError("");
  try{assign(await post<Routing>("api/routing",{...cfg,sniff:cfg.sniff||hasTorrent,rules:rows}));message.success("Настройки сохранены. Обновите удалённый профиль sing-box.")}
  catch(e){setError(e instanceof Error?e.message:"Не удалось сохранить. Проверьте правила, DNS и наличие ASN в базе.")}
  finally{setSaving(false)}
 };
 return <><div className="page-heading"><div><Typography.Title level={3}>Маршрутизация</Typography.Title><Typography.Text type="secondary">Клиентские правила подключения</Typography.Text></div></div>
 <Tabs items={[{key:"sing-box",label:"sing-box",children:<Space direction="vertical" size="middle" style={{width:"100%"}}>
 <Alert type="info" showIcon message="Только для sing-box" description="Таблица применяется к удалённым JSON-подпискам sing-box 1.14. Она не изменяет Shadowrocket и серверный ACL."/>
 {error&&<Alert type="error" showIcon message={error}/>}
 <Card title="Клиентская маршрутизация" loading={loading} extra={<Space wrap>
  <Popconfirm title="Загрузить сохранённые настройки?" description="Несохранённые изменения будут потеряны." disabled={!dirty} onConfirm={()=>void load()}><Button icon={<ReloadOutlined/>} disabled={saving} onClick={()=>{if(!dirty)void load()}}>Обновить</Button></Popconfirm>
  <Button disabled={saving||!previous} onClick={()=>{if(previous){setCfg(previous);setPrevious(cfg);setDirty(true)}}}>Вернуть предыдущий вариант</Button>
  <Button type="primary" loading={saving} disabled={!cfg||!dirty} onClick={()=>void save()}>Сохранить</Button>
 </Space>}>{cfg&&<Space direction="vertical" size="middle" style={{width:"100%"}}>
  <Space wrap><Switch checked={cfg.enabled} disabled={saving} onChange={enabled=>patch({enabled})}/><Typography.Text strong>Включить клиентскую маршрутизацию</Typography.Text>{dirty&&<Tag color="gold">Не сохранено</Tag>}</Space>
  <Space wrap><Switch checked={cfg.block_torrent} disabled={saving} onChange={block_torrent=>patch({block_torrent,...(block_torrent?{sniff:true}:{})})}/><Typography.Text strong>Заблокировать BitTorrent</Typography.Text></Space>
  <Space wrap><Switch checked={cfg.sniff||hasTorrent} disabled={saving||hasTorrent} onChange={sniff=>patch({sniff})}/><Typography.Text>Определение домена и протокола (Sniffing)</Typography.Text>{hasTorrent&&<Typography.Text type="secondary">Требуется для BitTorrent</Typography.Text>}</Space>
  <Space wrap><Typography.Text>Обновление наборов правил</Typography.Text><Select style={{width:130}} value={cfg.interval} disabled={saving} onChange={interval=>patch({interval})} options={["1h","6h","12h","24h","48h"].map(v=>({value:v,label:v.replace("h"," ч")}))}/></Space>
 </Space>}</Card>
 <Card title="Правила маршрутизации" extra={cfg&&<Space wrap><Popconfirm title="Восстановить настройки по умолчанию?" description="Текущая таблица и DNS будут заменены. Сохраните изменения для применения." onConfirm={reset}><Button disabled={saving}>По умолчанию</Button></Popconfirm><Button type="primary" icon={<PlusOutlined/>} disabled={saving||rows.length>=100} onClick={()=>openEditor(-1)}>Добавить правило</Button></Space>}>
 {cfg&&<>
  <Typography.Paragraph type="secondary">Правила проверяются сверху вниз. geo: — доменные зоны страны и GeoIP (или именованный сетевой набор), geosite: — домены сервиса и IP, если есть соответствующий набор, domain: — домен и поддомены, ip: — IP/CIDR, asn: — номер автономной системы. DNS сначала сопоставляет домены, затем IP/ASN по ответу резолвера. Блокировка BitTorrent имеет приоритет над правилами таблицы и применяется только к распознанному протоколу, без автоматической блокировки сайтов и DNS.</Typography.Paragraph>
  <RoutingTools cfg={cfg} busy={saving||loading} onDraft={draft=>{patch(draft);message.success("Черновик загружен. Проверьте правила перед сохранением.")}}/>
  <RuleTable rows={rows.map(r=>({...r,label:ruleLabel(r)}))} fallback="proxy" saving={saving} openEditor={openEditor} onMove={(from,to)=>setRows(moveRule(rows,from,to))} onToggle={(index,disabled)=>setRows(rows.map((v,i)=>i===index?{...v,disabled}:v))} onDelete={index=>setRows(rows.filter((_,i)=>i!==index))}/>
  <Typography.Paragraph type="secondary" style={{marginTop:8,marginBottom:0}}>Для UDP через прокси включите UoT v2 в разделе «Подключения». При выключенном UoT такие пакеты отклоняются. Для Direct UDP разрешён. Блокировка по протоколу не гарантирует обнаружение зашифрованного или замаскированного трафика.</Typography.Paragraph>
 </>}
 </Card>
 <Card title="Двойной DNS">{cfg&&<Space direction="vertical" size="middle" style={{width:"100%"}}>
  <Space wrap><Switch checked={cfg.split_dns} disabled={saving} onChange={split_dns=>patch({split_dns})}/><Typography.Text strong>Раздельный DNS для Direct и Proxy</Typography.Text></Space>
  <div style={{display:"grid",gridTemplateColumns:"repeat(auto-fit,minmax(210px,1fr))",gap:16}}>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>Direct DNS · IPv4</Typography.Text><Input value={cfg.direct_dns} disabled={saving} placeholder="77.88.8.8" onChange={e=>patch({direct_dns:e.target.value})}/><Typography.Text type="secondary">UDP / 53, напрямую</Typography.Text></label>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>Proxy DNS · IPv4</Typography.Text><Input value={cfg.proxy_dns} disabled={saving} placeholder="1.1.1.1" onChange={e=>patch({proxy_dns:e.target.value})}/><Typography.Text type="secondary">DoH / 443, через NaiveProxy</Typography.Text></label>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>TLS-имя Proxy DNS · IPv4</Typography.Text><Input value={cfg.proxy_dns_tls_name} disabled={saving} placeholder="Автоматически" onChange={e=>patch({proxy_dns_tls_name:e.target.value})}/><Typography.Text type="secondary">Для собственного DoH-сервера</Typography.Text></label>
  </div>
  <div style={{display:"grid",gridTemplateColumns:"repeat(auto-fit,minmax(210px,1fr))",gap:16}}>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>Direct DNS · IPv6</Typography.Text><Input value={cfg.direct_dns_ipv6} disabled={saving} placeholder="2a02:6b8::feed:ff" onChange={e=>patch({direct_dns_ipv6:e.target.value})}/><Typography.Text type="secondary">UDP / 53, напрямую</Typography.Text></label>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>Proxy DNS · IPv6</Typography.Text><Input value={cfg.proxy_dns_ipv6} disabled={saving} placeholder="2606:4700:4700::1111" onChange={e=>patch({proxy_dns_ipv6:e.target.value})}/><Typography.Text type="secondary">DoH / 443, через NaiveProxy</Typography.Text></label>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>TLS-имя Proxy DNS · IPv6</Typography.Text><Input value={cfg.proxy_dns_ipv6_tls_name} disabled={saving} placeholder="Автоматически" onChange={e=>patch({proxy_dns_ipv6_tls_name:e.target.value})}/><Typography.Text type="secondary">Для собственного DoH-сервера</Typography.Text></label>
  </div>
  <Space wrap><Switch checked={cfg.use_direct_ipv6} disabled={saving} onChange={use_direct_ipv6=>patch({use_direct_ipv6})}/><Typography.Text>Direct DNS через IPv6 (нужен IPv6 на устройстве)</Typography.Text></Space>
  <Space wrap><Switch checked={cfg.prefer_proxy_ipv6} disabled={saving} onChange={prefer_proxy_ipv6=>patch({prefer_proxy_ipv6})}/><Typography.Text>Предпочитать IPv6 для Proxy DNS, если доступны оба протокола</Typography.Text></Space>
  <Typography.Paragraph type="secondary" style={{marginBottom:0}}>Для прямого выхода Proxy DNS учитывает отключённые протоколы сервера. Для каскада выбирайте DNS по доступности интернета на последнем сервере. По умолчанию используется IPv4. TLS-имя необязательно. Proxy DNS должен поддерживать HTTPS по пути /dns-query и иметь действительный TLS-сертификат. Системный DNS сохраняется для запуска прокси и локальных имён при включённом прямом правиле LAN и раздельном DNS. При отключении раздельного DNS неизвестные и обычные имена используют Proxy DNS.</Typography.Paragraph>
 </Space>}</Card>
 <Card title="Географические базы Loyalsoldier" extra={<Button disabled={geo?.refreshing} onClick={()=>void refreshGeo()}>Обновить базы</Button>}>
 {geoError&&<Alert type="error" message={geoError}/>}{geo?.refreshing&&<Typography.Paragraph type="secondary">Выполняется обновление…</Typography.Paragraph>}
 <Space direction="vertical" style={{width:"100%"}}>{geo?.databases.map(db=><div key={db.name}><Typography.Text strong>{db.name}</Typography.Text><div>{db.ready?"Кеш готов":"Кеш ещё недоступен"}{db.updated_at?" · Последнее успешное обновление: "+new Date(db.updated_at).toLocaleString(): ""}{db.size?" · "+(db.size/1048576).toFixed(1)+" МБ":""}</div>{db.error&&<Typography.Text type="danger">{db.error}</Typography.Text>}</div>)}</Space>
 <Typography.Paragraph type="secondary" style={{marginTop:12}}>Сервер проверяет SHA-256 и обновляет базы каждые 24 часа. Country поддерживает все доступные страны, ASN — явно указанные AS-номера из MMDB. До загрузки MMDB используются доступные готовые SRS Loyalsoldier. Доменные наборы сервисов обновляются клиентом из MetaCubeX; IP добавляются при наличии соответствующего набора или известных диапазонов Apple.</Typography.Paragraph></Card>
 <Card title="Обновление профиля"><Typography.Paragraph>В разделе «Пользователи» импортируйте удалённую JSON-подписку. После сохранения правил обновите профиль на клиенте. Автообновление профиля и загрузка наборов правил зависят от клиента.</Typography.Paragraph></Card>
 </Space>},{key:"shadowrocket",label:"Shadowrocket",children:<Shadowrocket/>}]}/>
 <RuleDialog editor={editor} editError={editError} actions={actions} kinds={kinds} countryOptions={countryOptions} geositeOptions={geositeOptions} edit={edit} close={()=>setEditor(undefined)} commitRule={commitRule}/></>
}
