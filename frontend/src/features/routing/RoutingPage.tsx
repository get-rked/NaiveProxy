import React,{useEffect,useState} from "react";
import {Alert,Button,Card,Checkbox,Input,Select,Space,Tabs,Typography,message} from "antd";
import {$,post} from "../../shared/api";
type GeoStatus={refreshing:boolean;databases:{name:string;ready:boolean;updated_at?:string;database_at?:string;size:number;error?:string}[]};
type Routing={enabled:boolean;direct_ru:boolean;direct_by:boolean;direct_lan:boolean;block_ads:boolean;split_dns:boolean;sniff:boolean;interval:string;direct:string[];proxy:string[];reject:string[]};
const flags:{key:"direct_ru"|"direct_by"|"direct_lan"|"block_ads"|"split_dns"|"sniff";label:string}[]=[
 {key:"direct_ru",label:"Россия: домены и GeoIP напрямую"},{key:"direct_by",label:"Беларусь: домены и GeoIP напрямую"},{key:"direct_lan",label:"Локальная сеть напрямую"},{key:"block_ads",label:"Блокировка рекламы и известных рекламных трекеров"},{key:"split_dns",label:"Раздельный DNS для Direct (77.88.8.8) и Proxy (1.1.1.1)"},{key:"sniff",label:"Определение домена и протокола (Sniffing)"}];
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
export default function RoutingPage(){
 const [cfg,setCfg]=useState<Routing>();const [loading,setLoading]=useState(false);const [saving,setSaving]=useState(false);const [error,setError]=useState("");
 const [geo,setGeo]=useState<GeoStatus>();const [geoError,setGeoError]=useState("");
 const loadGeo=async()=>{try{setGeo(await $<GeoStatus>("api/routing/geo"));setGeoError("")}catch{setGeoError("Не удалось получить состояние GeoIP/ASN")}};
 const refreshGeo=async()=>{try{await post("api/routing/geo/refresh",{});await loadGeo();message.success("Обновление баз запущено")}catch{message.error("Не удалось запустить обновление баз")}};
 const [direct,setDirect]=useState("");const [proxy,setProxy]=useState("");const [reject,setReject]=useState("");
 const assign=(p:Routing)=>{setCfg(p);setDirect(p.direct.join("\n"));setProxy(p.proxy.join("\n"));setReject(p.reject.join("\n"))};
 const load=async()=>{setLoading(true);setError("");try{assign(await $<Routing>("api/routing"))}catch{setError("Не удалось загрузить параметры маршрутизации")}finally{setLoading(false)}};
 useEffect(()=>{void load();void loadGeo();const timer=window.setInterval(()=>void loadGeo(),10000);return()=>window.clearInterval(timer)},[]);
 const split=(s:string)=>s.split(/\r?\n/).map(x=>x.trim()).filter(Boolean);
 const save=async()=>{if(!cfg)return;setSaving(true);setError("");try{assign(await post<Routing>("api/routing",{...cfg,direct:split(direct),proxy:split(proxy),reject:split(reject)}));message.success("Настройки сохранены. Обновите удалённый профиль sing-box.")}catch{setError("Не удалось сохранить. Проверьте домены, IP/CIDR, номера ASN и отсутствие дубликатов.")}finally{setSaving(false)}};
 return <><div className="page-heading"><div><Typography.Title level={3}>Маршрутизация</Typography.Title><Typography.Text type="secondary">Клиентские правила подключения</Typography.Text></div></div>
 <Tabs items={[{key:"sing-box",label:"sing-box",children:<Space direction="vertical" size="middle" style={{width:"100%"}}>
 <Alert type="info" showIcon message="Только для sing-box" description="Настройки глобальные для JSON-подписок sing-box. На Shadowrocket и серверный ACL они не влияют. Маршрутизация включена по умолчанию. Поддерживается sing-box 1.14."/>
 {error&&<Alert type="error" showIcon message={error}/>}
 <Card title="Основные правила" loading={loading} extra={<Button onClick={()=>void load()}>Обновить</Button>}>{cfg&&<Space direction="vertical" style={{width:"100%"}}>
 <Checkbox checked={cfg.enabled} onChange={e=>setCfg({...cfg,enabled:e.target.checked})}>Включить клиентскую маршрутизацию</Checkbox>
 {flags.map(f=><Checkbox key={f.key} disabled={!cfg.enabled} checked={cfg[f.key]} onChange={e=>setCfg({...cfg,[f.key]:e.target.checked})}>{f.label}</Checkbox>)}
 <Typography.Text type="secondary">Direct: Яндекс DNS 77.88.8.8 напрямую (UDP/53). Proxy: Cloudflare 1.1.1.1 (DNS-over-HTTPS через NaiveProxy). Для GeoIP/ASN неизвестные домены сначала проверяются через Cloudflare; при совпадении с Direct выполняется запрос к Яндексу. Системный DNS используется для запуска прокси и локальных имён.</Typography.Text>
 <Typography.Text>Обновление удалённых наборов правил средствами клиента</Typography.Text><Select style={{width:200}} value={cfg.interval} disabled={!cfg.enabled} onChange={interval=>setCfg({...cfg,interval})} options={["1h","6h","12h","24h","48h"].map(v=>({value:v,label:v.replace("h"," ч")}))}/>
 <Alert type="warning" message="UDP через NaiveProxy не поддерживается" description="UDP для прямых правил разрешён; остальные UDP-пакеты отклоняются. Режимы Rule, Global и Direct доступны в совместимых клиентах. В режиме Direct весь трафик идёт напрямую."/>
 </Space>}</Card>
 <Card title="Географические базы Loyalsoldier" extra={<Button disabled={geo?.refreshing} onClick={()=>void refreshGeo()}>Обновить базы</Button>}>
 {geoError&&<Alert type="error" message={geoError}/>}{geo?.refreshing&&<Typography.Paragraph type="secondary">Выполняется обновление…</Typography.Paragraph>}
 <Space direction="vertical" style={{width:"100%"}}>{geo?.databases.map(db=><div key={db.name}><Typography.Text strong>{db.name}</Typography.Text><div>{db.ready?"Кеш готов":"Кеш ещё недоступен"}{db.updated_at?" · Последнее успешное обновление: "+new Date(db.updated_at).toLocaleString(): ""}{db.size?" · "+(db.size/1048576).toFixed(1)+" МБ":""}</div>{db.error&&<Typography.Text type="danger">{db.error}</Typography.Text>}</div>)}</Space>
 <Typography.Paragraph type="secondary" style={{marginTop:12}}>Сервер проверяет SHA-256 и обновляет базы каждые 24 часа. Country применяется к RU/BY, ASN — к явно указанным AS-номерам. sing-box получает преобразованные JSON-наборы правил по HTTPS и хранит свой кеш. До первой загрузки Country используется готовый SRS Loyalsoldier.</Typography.Paragraph></Card>
 <Card title="Пользовательские правила">{cfg&&<Space direction="vertical" style={{width:"100%"}}>
 <Typography.Text type="secondary">По одному домену (включая поддомены), IP/CIDR или ASN (например, AS13335) на строку, суммарно до 60 записей. Международные домены вводятся в punycode. Приоритет: блокировка, прокси, прямое соединение, встроенные правила.</Typography.Text>
 <Typography.Text strong>Напрямую</Typography.Text><Input.TextArea rows={3} disabled={!cfg.enabled} value={direct} onChange={e=>setDirect(e.target.value)}/>
 <Typography.Text strong>Через прокси</Typography.Text><Input.TextArea rows={3} disabled={!cfg.enabled} value={proxy} onChange={e=>setProxy(e.target.value)}/>
 <Typography.Text strong>Блокировка</Typography.Text><Input.TextArea rows={3} disabled={!cfg.enabled} value={reject} onChange={e=>setReject(e.target.value)}/>
 <Button type="primary" loading={saving} onClick={()=>void save()}>Сохранить</Button>
 </Space>}</Card>
 <Card title="Обновление профиля"><Typography.Paragraph>В разделе «Пользователи» импортируйте удалённую JSON-подписку. Профиль для sing-box 1.14 использует новый HTTP-клиент для наборов правил. Включите автообновление удалённого профиля в приложении; интервал и применение конфигурации определяет клиент. Наборы правил обновляются отдельно и кешируются на устройстве.</Typography.Paragraph></Card>
 </Space>},{key:"shadowrocket",label:"Shadowrocket",children:<Shadowrocket/>}]}/></>
}
