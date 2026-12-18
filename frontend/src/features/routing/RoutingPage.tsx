import RoutingTools from "./RoutingTools";
import React,{useEffect,useState,useMemo} from "react";
import {Alert,Button,Card,Input,Modal,Popconfirm,Select,Space,Switch,Table,Tabs,Tag,Tooltip,Typography,message} from "antd";
import {ArrowDownOutlined,ArrowUpOutlined,DeleteOutlined,EditOutlined,PlusOutlined,ReloadOutlined} from "@ant-design/icons";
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
type TableRule=Rule&{index:number;fallback?:boolean};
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
 const reset=()=>patch({enabled:true,block_torrent:true,routing_version:2,split_dns:true,sniff:true,interval:"24h",direct_dns:"77.88.8.8",proxy_dns:"1.1.1.1",proxy_dns_tls_name:"",rules:defaultRules()});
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
  setSaving(true);setError("");
  try{assign(await post<Routing>("api/routing",{...cfg,sniff:cfg.sniff||hasTorrent,rules:rows}));message.success("Настройки сохранены. Обновите удалённый профиль sing-box.")}
  catch(e){setError(e instanceof Error?e.message:"Не удалось сохранить. Проверьте правила, DNS и наличие ASN в базе.")}
  finally{setSaving(false)}
 };
 const cols=[
  {title:"№",width:56,render:(_:unknown,r:TableRule)=>r.index+1},
  {title:"Действие",width:110,render:(_:unknown,r:TableRule)=>{const a=actions.find(a=>a.value===r.action)!;return <Tag color={a.color}>{a.label}</Tag>}},
  {title:"Вкл.",width:68,render:(_:unknown,r:TableRule)=>r.fallback?null:<Switch size="small" aria-label={"Правило "+(r.index+1)} checked={!r.disabled} disabled={saving} onChange={enabled=>setRows(rows.map((v,i)=>i===r.index?{...v,disabled:!enabled}:v))}/>},
  {title:"Тип",width:120,render:(_:unknown,r:TableRule)=>r.fallback?"По умолчанию":r.kind==="torrent"?"protocol:":r.kind},
  {title:"Правило",render:(_:unknown,r:TableRule)=><><Typography.Text disabled={r.disabled} code={!r.fallback} style={{overflowWrap:"anywhere"}}>{r.fallback?"Весь остальной трафик (TCP)":ruleLabel(r)}</Typography.Text>{r.comment&&<div style={{overflowWrap:"anywhere"}}><Typography.Text type="secondary">{r.comment}</Typography.Text></div>}</>},
  {title:"Управление",width:176,render:(_:unknown,r:TableRule)=>r.fallback?<Typography.Text type="secondary">Последнее правило</Typography.Text>:<Space size={2}>
   <Tooltip title="Выше"><Button aria-label="Поднять правило" type="text" size="small" icon={<ArrowUpOutlined/>} disabled={saving||r.index===0} onClick={()=>setRows(moveRule(rows,r.index,r.index-1))}/></Tooltip>
   <Tooltip title="Ниже"><Button aria-label="Опустить правило" type="text" size="small" icon={<ArrowDownOutlined/>} disabled={saving||r.index===rows.length-1} onClick={()=>setRows(moveRule(rows,r.index,r.index+1))}/></Tooltip>
   <Tooltip title="Редактировать"><Button aria-label="Редактировать правило" type="text" size="small" icon={<EditOutlined/>} disabled={saving} onClick={()=>openEditor(r.index)}/></Tooltip>
   <Tooltip title="Удалить"><Button aria-label="Удалить правило" type="text" size="small" danger icon={<DeleteOutlined/>} disabled={saving} onClick={()=>setRows(rows.filter((_,i)=>i!==r.index))}/></Tooltip>
  </Space>}
 ];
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
  <Table<TableRule> style={{marginTop:16}} onRow={row=>row.fallback||saving?{}:{
    draggable:true,
    onDragStart:e=>e.dataTransfer.setData("application/x-route-index",String(row.index)),
    onDragOver:e=>e.preventDefault(),
    onDrop:e=>{e.preventDefault();const index=e.dataTransfer.getData("application/x-route-index");if(/^\d+$/.test(index))setRows(moveRule(rows,Number(index),row.index))}
  }} size="middle" pagination={false} scroll={{x:760}} rowKey={r=>r.fallback?"fallback":ruleKey(r)} columns={cols} dataSource={[...rows.map((r,index)=>({...r,index})),{action:"proxy",kind:"domain",value:"*",index:rows.length,fallback:true}]}/>
  <Typography.Paragraph type="secondary" style={{marginTop:8,marginBottom:0}}>Не поддерживаемый NaiveProxy UDP отклоняется. Для Direct UDP разрешён. Блокировка по протоколу не гарантирует обнаружение зашифрованного или замаскированного трафика.</Typography.Paragraph>
 </>}
 </Card>
 <Card title="Двойной DNS">{cfg&&<Space direction="vertical" size="middle" style={{width:"100%"}}>
  <Space wrap><Switch checked={cfg.split_dns} disabled={saving} onChange={split_dns=>patch({split_dns})}/><Typography.Text strong>Раздельный DNS для Direct и Proxy</Typography.Text></Space>
  <div style={{display:"grid",gridTemplateColumns:"repeat(auto-fit,minmax(210px,1fr))",gap:16}}>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>Direct DNS</Typography.Text><Input value={cfg.direct_dns} disabled={saving} placeholder="77.88.8.8" onChange={e=>patch({direct_dns:e.target.value})}/><Typography.Text type="secondary">UDP / 53, напрямую</Typography.Text></label>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>Proxy DNS</Typography.Text><Input value={cfg.proxy_dns} disabled={saving} placeholder="1.1.1.1" onChange={e=>patch({proxy_dns:e.target.value})}/><Typography.Text type="secondary">DoH / 443, через NaiveProxy</Typography.Text></label>
   <label style={{display:"grid",gap:6}}><Typography.Text strong>TLS-имя Proxy DNS (необязательно)</Typography.Text><Input value={cfg.proxy_dns_tls_name} disabled={saving} placeholder="Автоматически" onChange={e=>patch({proxy_dns_tls_name:e.target.value})}/><Typography.Text type="secondary">Для собственного DoH-сервера</Typography.Text></label>
  </div>
  <Typography.Paragraph type="secondary" style={{marginBottom:0}}>Введите IPv4 или IPv6. Proxy DNS должен поддерживать HTTPS по пути /dns-query и иметь действительный TLS-сертификат. Системный DNS сохраняется для запуска прокси и локальных имён при включённом прямом правиле LAN и раздельном DNS. При отключении раздельного DNS неизвестные и обычные имена используют Proxy DNS.</Typography.Paragraph>
 </Space>}</Card>
 <Card title="Географические базы Loyalsoldier" extra={<Button disabled={geo?.refreshing} onClick={()=>void refreshGeo()}>Обновить базы</Button>}>
 {geoError&&<Alert type="error" message={geoError}/>}{geo?.refreshing&&<Typography.Paragraph type="secondary">Выполняется обновление…</Typography.Paragraph>}
 <Space direction="vertical" style={{width:"100%"}}>{geo?.databases.map(db=><div key={db.name}><Typography.Text strong>{db.name}</Typography.Text><div>{db.ready?"Кеш готов":"Кеш ещё недоступен"}{db.updated_at?" · Последнее успешное обновление: "+new Date(db.updated_at).toLocaleString(): ""}{db.size?" · "+(db.size/1048576).toFixed(1)+" МБ":""}</div>{db.error&&<Typography.Text type="danger">{db.error}</Typography.Text>}</div>)}</Space>
 <Typography.Paragraph type="secondary" style={{marginTop:12}}>Сервер проверяет SHA-256 и обновляет базы каждые 24 часа. Country поддерживает все доступные страны, ASN — явно указанные AS-номера из MMDB. До загрузки MMDB используются доступные готовые SRS Loyalsoldier. Доменные наборы сервисов обновляются клиентом из MetaCubeX; IP добавляются при наличии соответствующего набора или известных диапазонов Apple.</Typography.Paragraph></Card>
 <Card title="Обновление профиля"><Typography.Paragraph>В разделе «Пользователи» импортируйте удалённую JSON-подписку. После сохранения правил обновите профиль на клиенте. Автообновление профиля и загрузка наборов правил зависят от клиента.</Typography.Paragraph></Card>
 </Space>},{key:"shadowrocket",label:"Shadowrocket",children:<Shadowrocket/>}]}/>
 <Modal title={editor&&editor.index>=0?"Редактировать правило":"Добавить правило"} open={!!editor} onCancel={()=>setEditor(undefined)} onOk={commitRule} okText="Применить" cancelText="Отмена">
 {editor&&<Space direction="vertical" size="middle" style={{width:"100%"}}>
  <label style={{display:"grid",gap:6}}>Действие<Select<Action> value={editor.rule.action} options={actions.map(({value,label})=>({value,label}))} onChange={action=>edit({action})}/></label>
  <label style={{display:"grid",gap:6}}>Тип правила<Select<Kind> value={editor.rule.kind} options={kinds} onChange={kind=>edit({kind,value:""})}/></label>
  {editor.rule.kind==="geo"||editor.rule.kind==="geosite"?<label style={{display:"grid",gap:6}}>Набор правил<Select showSearch optionFilterProp="label" placeholder="Поиск по коду или названию" value={editor.rule.value||undefined} options={editor.rule.kind==="geo"?countryOptions:geositeOptions} onChange={value=>edit({value})}/><Typography.Text type="secondary">{editor.rule.kind==="geo"?countryOptions.length+" доступных наборов":geositeOptions.length+" доступных наборов"}</Typography.Text></label>:
  ["domain","ip","asn"].includes(editor.rule.kind)?<label style={{display:"grid",gap:6}}>Значение<Input value={editor.rule.value} placeholder={editor.rule.kind==="asn"?"13335 или AS13335":editor.rule.kind==="ip"?"192.0.2.0/24":"example.org"} onChange={e=>edit({value:e.target.value})}/></label>:<Typography.Text type="secondary">Унаследованное правило BitTorrent. Для блокировки используйте переключатель.</Typography.Text>}
  <label style={{display:"grid",gap:6}}>Комментарий<Input maxLength={120} value={editor.rule.comment||""} onChange={e=>edit({comment:e.target.value})}/></label>
  {editError&&<Alert type="error" message={editError}/>}
 </Space>}
 </Modal></>
}
