package main

import (
 "context"
 "crypto/sha256"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "strconv"
 "strings"
 "time"
)

func selectedNotice(categories []string,key string)bool{
 if len(categories)==0{return true}
 prefix,_,_:=strings.Cut(key,":")
 category:="system"
 switch prefix{
 case "expiry","quota":category="accounts"
 case "admin-ip","login","ban","fail2ban":category="security"
 case "peer","tls","exit","failover":category="network"
 case "update","update-failed":category="updates"
 case "job","operation":category="tasks"
 }
 for _,v:=range categories{if category==v{return true}}
 return false
}

type botMessage struct{
 Date int64
 Text string
 Chat struct{ID int64;Type string}
 From struct{ID int64;Bot bool `json:"is_bot"`}
 Via json.RawMessage `json:"via_bot"`
 Forward json.RawMessage `json:"forward_origin"`
 Sender json.RawMessage `json:"sender_chat"`
}
type botUpdate struct{
 ID int64 `json:"update_id"`
 Message botMessage
}
type botReply struct{
 OK bool
 Result json.RawMessage
 Parameters struct{Retry int `json:"retry_after"`}
}

func (m botMessage) authorized(c automationConfig,now int64)bool{
 return c.Telegram&&c.Control&&m.Chat.Type=="private"&&m.Chat.ID==m.From.ID&&m.From.ID>0&&
  strconv.FormatInt(m.From.ID,10)==c.Owner&&!m.From.Bot&&len(m.Forward)==0&&len(m.Via)==0&&len(m.Sender)==0&&
  m.Date>=now-90&&m.Date<=now+10&&len(m.Text)<=256&&strings.HasPrefix(m.Text,"/")
}

var botTransport=&http.Client{Timeout:32*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}

func telegramCall(ctx context.Context,token,method string,form url.Values)(botReply,bool){
 var reply botReply
 if method!="sendMessage"&&method!="getUpdates"{return reply,false}
 req,err:=http.NewRequestWithContext(ctx,"POST","https://api.telegram.org/bot"+token+"/"+method,strings.NewReader(form.Encode()))
 if err!=nil{return reply,false}
 req.Header.Set("Content-Type","application/x-www-form-urlencoded")
 res,err:=botTransport.Do(req)
 if err!=nil{return reply,false}
 defer res.Body.Close()
 if json.NewDecoder(io.LimitReader(res.Body,4<<20)).Decode(&reply)!=nil{return reply,false}
 return reply,reply.OK&&res.StatusCode==200
}

func botKeyboard(text string)string{
 rows:=[][]string{{"/status","/selftest"},{"/help","/backup"}}
 once:=false
 for _,line:=range strings.Split(text,"\n"){
  if strings.HasPrefix(line,"/confirm ")&&len(line)<64{
   rows=[][]string{{line},{"/cancel"}}
   once=true
   break
  }
 }
 data,_:=json.Marshal(map[string]any{"keyboard":rows,"resize_keyboard":true,"one_time_keyboard":once})
 return string(data)
}

func botSend(parent context.Context,c automationConfig,text string)bool{
 ctx,cancel:=context.WithTimeout(parent,6*time.Second)
 defer cancel()
 _,ok:=telegramCall(ctx,c.Token,"sendMessage",url.Values{"chat_id":{c.Owner},"text":{text},"protect_content":{"true"},"reply_markup":{botKeyboard(text)}})
 return ok
}

type botAction struct{
 Op,Target string
 Days,GiB int
}
type botSession struct{
 revision int
 pending botAction
 nonce string
 expires,diagnosticsAfter,mutationAfter time.Time
}

func parseBotAction(fields []string)(botAction,bool){
 if len(fields)==1&&fields[0]=="/backup"{return botAction{Op:"backup",Target:"local"},true}
 if len(fields)==2&&(fields[0]=="/disable"||fields[0]=="/enable")&&panelUsernamePattern.MatchString(fields[1]){
  return botAction{Op:fields[0][1:],Target:fields[1]},true
 }
 if len(fields)==2&&fields[0]=="/restart"{
  switch fields[1]{case "panel","caddy","bridge","fail2ban":return botAction{Op:"restart",Target:fields[1]},true}
 }
 if len(fields)==4&&fields[0]=="/create"&&panelUsernamePattern.MatchString(fields[1]){
  days,e:=strconv.Atoi(fields[2]);limit,f:=strconv.Atoi(fields[3])
  if e==nil&&f==nil&&days>=0&&days<=3650&&limit>=0&&limit<=100000{
   return botAction{Op:"create",Target:fields[1],Days:days,GiB:limit},true
  }
 }
 return botAction{},false
}

func (b *botSession) consume(code string,now time.Time)(botAction,bool){
 a,ok:=b.pending,b.nonce!=""&&code==b.nonce&&now.Before(b.expires)
 b.pending=botAction{};b.nonce=""
 if !ok{return botAction{},false}
 return a,true
}

const botHelp="/status — состояние служб и пользователи\n/selftest — самодиагностика\n/create имя дни ГиБ — создать пользователя, 0 означает без ограничения\n/restart caddy|panel|bridge|fail2ban — перезапуск одной службы\n/disable имя · /enable имя — изменить доступ\n/backup — сделать локальную копию\n/cancel — отменить подтверждение"

func(s *server) botCommand(ctx context.Context,c automationConfig,b *botSession,raw string)string{
 fields:=strings.Fields(raw)
 if len(fields)==0{return botHelp}
 now:=time.Now()
 if b.revision!=c.Revision{*b=botSession{revision:c.Revision}}
 switch fields[0]{
 case "/start","/help":return botHelp
 case "/cancel":b.consume("",now);return "Ожидающая команда отменена."
 case "/status":
  var lines []string
  for _,unit:=range []string{"naiveproxy-caddy","naiveproxy-panel","naiveproxy-manager-bridge","fail2ban"}{
   lines=append(lines,unit+" · "+systemdUnitState(ctx,unit+".service"))
  }
  e:=s.localEntry(ctx)
  if e.Reachable{lines=append(lines,fmt.Sprintf("В сети %d из %d",e.Online,e.Users))}
  return strings.Join(lines,"\n")
 case "/selftest":
  if now.Before(b.diagnosticsAfter){return "Повторная диагностика доступна через минуту."}
  b.diagnosticsAfter=now.Add(time.Minute)
  result,status:=s.diagnose(ctx,"")
  if status!=200{return "Диагностика занята. Повторите позже."}
  items,_:=result["checks"].([]selfCheckItem)
  var issues []string
  for _,item:=range items{
   if item.Status!="ok"{issues=append(issues,item.Label+" · "+item.Status)}
  }
  s.history.appendPanelAudit(auditEntry{now.Unix(),"telegram","selftest","local","ok"})
  return fmt.Sprintf("Самодиагностика · %d проверок, замечаний %d\n%s",len(items),len(issues),strings.Join(issues,"\n"))
 case "/confirm":
  if len(fields)!=2{return "Введите /confirm и одноразовый код."}
  a,ok:=b.consume(fields[1],now)
  if !ok{return "Подтверждение неверно или устарело. Запросите действие заново."}
  if now.Before(b.mutationAfter){return "Слишком частые изменения. Повторите позже."}
  b.mutationAfter=now.Add(15*time.Second)
  return s.executeBot(ctx,c,a)
 }
 action,ok:=parseBotAction(fields)
 if !ok{return botHelp}
 nonce,err:=randomToken(9)
 if err!=nil{return "Подтверждение недоступно."}
 b.pending=action;b.nonce=nonce;b.expires=now.Add(60*time.Second)
 description:="Перезапустить "+action.Target+"? Возможен разрыв подключений."
 switch action.Op{
 case "backup":description="Создать резервную копию на сервере?"
 case "disable":description="Отключить пользователя "+action.Target+"?"
 case "enable":description="Включить пользователя "+action.Target+"?"
 }
 if action.Op=="create"{description=fmt.Sprintf("Создать %s · %d дней · %d ГиБ? 0 означает без ограничения.",action.Target,action.Days,action.GiB)}
 return description+"\nПодтвердите за 60 секунд\n/confirm "+nonce+"\n/cancel"
}

func(s *server) executeBot(ctx context.Context,c automationConfig,a botAction)string{
 if current,ok:=s.loadAutomation();!ok||!current.Control||current.Revision!=c.Revision{return "Настройки изменились. Повторите запрос."}
 svc:=panelServices{manager:s.manager}
 audit:=func(result string){s.history.appendPanelAudit(auditEntry{time.Now().Unix(),"telegram",a.Op,a.Target,result})}
 audit("requested")
 switch a.Op{
 case "backup":
  op,err:=svc.StartBackup(ctx,"backups.create","")
  if err!=nil{break}
  audit("accepted")
  return "Задание принято. Проверьте раздел резервных копий. Номер операции "+op.OperationID
 case "enable","disable":
  users,err:=svc.directory(ctx,"users.activity")
  if err!=nil{break}
  for _,u:=range users{
   if u.Username!=a.Target||u.Revision==""{continue}
   disabled:=a.Op=="disable"
   if u.Disabled==disabled{audit("unchanged");return "Состояние уже установлено."}
   if s.manager.call(ctx,"users.update",map[string]any{"username":a.Target,"policy_revision":u.Revision,"disabled":disabled},nil)!=nil{break}
   audit("ok")
   if disabled{return "Пользователь "+a.Target+" отключён."}
   return "Пользователь "+a.Target+" включён. Ограничения срока и трафика сохранены."
  }
 case "restart":
  if !botSend(ctx,c,"Подтверждение принято. Запрашиваю перезапуск "+a.Target+". Для проверки используйте /status."){return "Не удалось подтвердить связь. Команда отменена."}
  var accepted bool
  if svc.call(ctx,"maintenance.restart",map[string]string{"unit":a.Target},&accepted)==nil&&accepted{
   audit("accepted")
   return "systemd принял запрос. Проверьте /status."
  }
 case "create":
  password,err:=randomToken(24)
  if err!=nil{break}
  expiry:=""
  if a.Days>0{expiry=time.Now().UTC().AddDate(0,0,a.Days).Format(time.RFC3339)}
  op,err:=svc.MutateUser(ctx,"users.create",a.Target,&password,expiry,int64(a.GiB)<<30,false)
  if err!=nil{break}
  audit("accepted")
  for i:=0;i<30;i++{
   select{case <-ctx.Done():return "Проверьте результат в панели.";case <-time.After(time.Second):}
   state,err:=svc.OperationStatus(ctx,op.OperationID)
   if err!=nil{break}
   if state.Status=="succeeded"{audit("ok");return "Создан пользователь "+a.Target+". Пароль и профиль доступны в панели."}
   if state.Status=="failed"{audit("error");return "Ошибка создания. Проверьте журнал панели."}
  }
  return "Запрос принят. Проверьте результат в панели перед повтором."
 }
 audit("error")
 return "Запуск не подтверждён. Проверьте состояние и журнал панели."
}

// Persist the cursor before dispatch. An ambiguous command is never
// automatically replayed after a service restart.
func(s *server) claimBot(identity string,id,at int64)bool{
 if id<1{return false}
 res,err:=s.history.db.Exec(`INSERT INTO bot_cursor VALUES(1,?,?,?) ON CONFLICT(id) DO UPDATE SET
 identity=excluded.identity,offset_id=excluded.offset_id,at=excluded.at
 WHERE identity<>excluded.identity OR offset_id<excluded.offset_id OR at<excluded.at-604800`,identity,id+1,at)
 if err!=nil{return false}
 n,err:=res.RowsAffected()
 return err==nil&&n==1
}

func(s *server) pollTelegram(ctx context.Context){
 var session botSession
 delay:=time.Second
 for{
  select{case <-ctx.Done():return;case <-time.After(delay):}
  delay=5*time.Second
  c,ok:=s.loadAutomation()
  if !ok||!c.Control{session=botSession{};continue}
  key:=fmt.Sprintf("%x",sha256.Sum256([]byte(c.Token)))
  var offset int64
  s.history.db.QueryRow("SELECT offset_id FROM bot_cursor WHERE id=1 AND identity=? AND at>=?",key,time.Now().Unix()-604800).Scan(&offset)
  response,ok:=telegramCall(ctx,c.Token,"getUpdates",url.Values{"offset":{strconv.FormatInt(offset,10)},"timeout":{"20"},"limit":{"20"},"allowed_updates":{`["message"]`}})
  if !ok{
   delay=time.Duration(max(15,min(response.Parameters.Retry,3600)))*time.Second
   s.history.notice("bot:poll","Ошибка Telegram","Проверьте токен, доступ к Telegram и отсутствие другого получателя команд или webhook.","warning")
   continue
  }
  delay=250*time.Millisecond
  var updates []botUpdate
  if json.Unmarshal(response.Result,&updates)!=nil{continue}
  s.history.resolve("bot:poll")
  for _,u:=range updates{
   current,ok:=s.loadAutomation()
   if !ok||current.Revision!=c.Revision||!current.Control{break}
   now:=time.Now().Unix()
   if !s.claimBot(key,u.ID,now)||!u.Message.authorized(current,now){continue}
   result:=s.botCommand(ctx,c,&session,u.Message.Text)
   if latest,ok:=s.loadAutomation();ok&&latest.Control&&latest.Revision==c.Revision{botSend(ctx,c,result)}
  }
 }
}
