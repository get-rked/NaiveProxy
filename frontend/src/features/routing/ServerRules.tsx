import { useEffect, useState } from "react";
import { Input, Alert, Button, Card, Form, Select, Space, Typography, Modal, message } from "antd";
import { PlusOutlined } from "@ant-design/icons";
import { $ } from "../../shared/api";
import { RuleDialog, RuleTable } from "./RuleControls";
import { moveRule } from "./routingRules";
import { targets, type Config } from "./outboundModel";
import { serverMatch, splitMatch } from "./serverMatch";

type Draft = { action: string; kind: string; value: string; comment: string };
const kinds = [
  { value: "geo", label: "geo: — страна по IP" },
  { value: "service", label: "service: — сервис" },
  { value: "domain", label: "domain: — домен и поддомены" },
  { value: "cidr", label: "cidr: — сеть IPv4 или IPv6" },
];
const services = ["apple", "google", "youtube", "telegram"].map((value) => ({
  value,
  label: "service:" + value,
}));
const regions = new Intl.DisplayNames(["ru"], { type: "region" });
export default function ServerRules({
  config,hits,
  update,
  busy,
}: {
  config: Config;hits?:number[];
  update: (p: Partial<Config>) => void;
  busy: boolean;
}) {
  const [editor, setEditor] = useState<{ index: number; rule: Draft }>(),
    [error, fail] = useState(""),
    [countries, setCountries] = useState<string[]>([]);
  useEffect(() => {
    if (editor?.rule.kind !== "geo") return;
    let active = true;
    $<{ countries?: string[] }>("api/routing/geo")
      .then((v) => {
        if (active) setCountries(v.countries || []);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [editor?.rule.kind]);
  const [pick,setPick]=useState<number>();
  const [setName,nameSet]=useState(""),[windowValue,windowSet]=useState("");
  const rows = config.Rules;
  const validTime=(value:string)=>!value||/^([01][0-9]|2[0-3]):[0-5][0-9]-([01][0-9]|2[0-3]):[0-5][0-9]$/.test(value)&&value.slice(0,5)!==value.slice(-5);
  const sets=Array.from(new Set(rows.map(r=>r.Set||"").filter(Boolean)));
  const actions = targets(config).map((value) => ({
    value,
    label: value === "direct" ? "Direct" : value === "block" ? "Block" : value,
  }));
  const countryOptions = Array.from(
    new Set([
      ...countries,
      ...rows
        .filter((r) => r.Match.startsWith("geo:"))
        .map((r) => r.Match.slice(4)),
    ]),
  )
    .filter((code) => /^[a-z]{2}$/.test(code))
    .map((value) => ({
      value,
      label: "geo:" + value + " — " + regions.of(value.toUpperCase()),
    }));
  const setRows = (Rules: Config["Rules"]) => {setPick(undefined);update({ Rules })};
  const conflicts = rows.flatMap((row,i)=>{
    if(row.Disabled||row.Window||!row.Match.startsWith("domain:"))return [];
    const j=rows.findIndex((prev,index)=>index<i&&!prev.Disabled&&!prev.Window&&prev.Match.startsWith("domain:")&&row.Match.endsWith("."+prev.Match.slice(7)));
    return j<0?[]:[(i+1)+" → "+(j+1)];
  });
  function exportRules(){
    const blob=new Blob([JSON.stringify({version:1,rules:rows},null,2)],{type:"application/json"});
    const link=document.createElement("a");
    link.href=URL.createObjectURL(blob);
    link.download="server-rules.json";
    link.click();
    setTimeout(()=>URL.revokeObjectURL(link.href),1000);
  }
  async function importRules(file:File){
    try{
      if(file.size>512*1024)throw Error();
      const data=JSON.parse(await file.text());
      if(data?.version!==1||!Array.isArray(data.rules)||data.rules.length>512)throw Error();
      const seen=new Set<string>();
      const next:Config["Rules"]=data.rules.map((r:Config["Rules"][number])=>{
        const {kind,value}=splitMatch(r.Match);
        const Match=serverMatch(kind,value);
        if(!kinds.some(k=>k.value===kind)||seen.has(Match)||!actions.some(a=>a.value===r.Target)||
           kind==="geo"&&!/^[a-z]{2}$/.test(value)||kind==="service"&&!services.some(s=>s.value===value)||
           r.Disabled!=null&&typeof r.Disabled!=="boolean"||
           r.Comment!=null&&(typeof r.Comment!=="string"||r.Comment.length>120))throw Error();
        seen.add(Match);
        if(typeof (r.Window??"")!=="string"||!validTime(r.Window||"")||typeof (r.Set??"")!=="string"||(r.Set?.length||0)>32)throw Error();
        return {Match,Target:r.Target,Comment:r.Comment||"",Disabled:!!r.Disabled,Set:r.Set||"",Window:r.Window||""};
      });
      Modal.confirm({title:"Заменить правила в черновике?",content:"Сейчас "+rows.length+", после импорта "+next.length+". Чтобы включить их, примените черновик.",okText:"Заменить",cancelText:"Отмена",onOk:()=>setRows(next)});
    }catch{message.error("Проверьте формат, дубли и доступность маршрутов. Допускается до 512 правил.")}
  }
  function openEditor(index: number,copy=false) {
    const row = rows[index];
    fail("");
    setEditor({
      index:copy?-1:index,
      rule: {
        action: row?.Target ?? "direct",
        comment: row?.Comment ?? "",
        ...splitMatch(row?.Match ?? "domain:"),
      },
    });
  }
  function commitRule() {
    if (!editor) return;
    const { rule, index } = editor;
    try {
      const Match = serverMatch(rule.kind, rule.value);
      if (rows.some((r, i) => i !== index && r.Match === Match))
        return fail("Такое правило уже есть в таблице");
      const next = {
        ...rows[index],
        Match,
        Target: rule.action,
        Comment: rule.comment.trim(),
      };
      setRows(
        index < 0
          ? [...rows, next]
          : rows.map((r, i) => (i === index ? next : r)),
      );
      setEditor(undefined);
    } catch (e) {
      fail((e as Error).message);
    }
  }
  return (
    <Space direction="vertical" style={{ width: "100%" }}>
      <Form.Item
        label="Действие при аварии"
        extra="Выход для трафика, который не совпал с правилами. Резервный выход при сбое настраивается в группах."
      >
        <Select
          style={{ minWidth: 200 }}
          value={config.Default}
          options={actions}
          disabled={busy}
          onChange={(Default) => update({ Default })}
        />
      </Form.Item>
      <Card
        title="Правила маршрутизации"
        extra={
          <Button
            type="primary"
            icon={<PlusOutlined />}
            disabled={busy || rows.length >= 512}
            onClick={() => openEditor(-1)}
          >
            Добавить правило
          </Button>
        }
      >
        <Typography.Paragraph type="secondary">
          Правила проверяются сверху вниз. Для geo обновите базу стран в
          клиентской маршрутизации.
        </Typography.Paragraph>
        <Space wrap style={{marginBottom:12}}>
          <Button disabled={busy} onClick={exportRules}>Экспорт правил</Button>
          <label>Импорт JSON <input type="file" accept=".json" disabled={busy} onChange={event=>{
            const file=event.target.files?.[0];event.target.value="";if(file)void importRules(file)
          }}/></label>
          <Select placeholder="Создать по образцу" style={{width:240}} value={undefined} disabled={busy||rows.length>=512}
            options={rows.map((r,value)=>({value,label:(value+1)+" · "+r.Match}))}
            onChange={(i:number)=>openEditor(i,true)}/>
        </Space>
        {!!conflicts.length&&<Alert type="warning" message={"Более общее правило выше в таблице уже охватывает домен. Номера строк · "+conflicts.slice(0,12).join(", ")}/>}
        <Space direction="vertical" style={{width:"100%",marginBottom:12}}>
          <Space wrap>
           <Select style={{width:240}} placeholder="Набор и время для правила" value={pick} options={rows.map((r,value)=>({value,label:(value+1)+" · "+r.Match}))} onChange={i=>{setPick(i);nameSet(rows[i].Set||"");windowSet(rows[i].Window||"")}}/>
           {pick!=null&&rows[pick]&&<>
            <Input placeholder="Название набора" maxLength={32} value={setName} onChange={e=>nameSet(e.target.value)}/>
            <Input placeholder="UTC 22:00-07:00" maxLength={11} value={windowValue} onChange={e=>windowSet(e.target.value)}/>
            <Button disabled={busy} onClick={()=>{
             if(!validTime(windowValue)){message.error("Нужен интервал ЧЧ:ММ-ЧЧ:ММ по UTC. Пустое поле означает весь день.");return}
             setRows(rows.map((r,i)=>i===pick?{...r,Set:setName.trim(),Window:windowValue}:r))
            }}>В черновик</Button>
           </>}
          </Space>
          {sets.map(name=><Space key={name}>{name}{[false,true].map(disabled=><Button key={String(disabled)} size="small" disabled={busy} onClick={()=>setRows(rows.map(r=>r.Set===name?{...r,Disabled:disabled}:r))}>{disabled?"Выключить набор":"Включить набор"}</Button>)}</Space>)}
        </Space>
        <RuleTable
          rows={rows.map((r,i) => ({
            action: r.Target,
            kind: splitMatch(r.Match).kind,
            label: r.Match,
            comment: [r.Comment,r.Set,r.Window&&r.Window+" UTC",hits?.[i]!=null?"Срабатывания · "+hits[i]:""].filter(Boolean).join(" · "),
            disabled: r.Disabled,
          }))}
          saving={busy}
          fallback={config.Default}
          openEditor={i=>openEditor(i)}
          onMove={(from, to) => setRows(moveRule(rows, from, to))}
          onToggle={(index, Disabled) =>
            setRows(rows.map((r, i) => (i === index ? { ...r, Disabled } : r)))
          }
          onDelete={(index) => setRows(rows.filter((_, i) => i !== index))}
        />
      </Card>
      <RuleDialog
        editor={editor}
        editError={error}
        actions={actions}
        kinds={kinds}
        countryOptions={countryOptions}
        geositeOptions={services}
        close={() => setEditor(undefined)}
        edit={(patch) => {
          fail("");
          if (editor)
            setEditor({ ...editor, rule: { ...editor.rule, ...patch } });
        }}
        commitRule={commitRule}
      />
    </Space>
  );
}
