package main

import(
 "bufio"
 "context"
 "encoding/json"
 "flag"
 "fmt"
 "net/http"
 "os"
 "path/filepath"
 "strings"
 "strconv"
 "github.com/get-rked/NaiveProxy/internal/upstreams"
 "github.com/get-rked/NaiveProxy/internal/legacyconfig"
 "time"
 "github.com/get-rked/NaiveProxy/internal/api"
 "github.com/get-rked/NaiveProxy/internal/backup"
 "github.com/get-rked/NaiveProxy/internal/app"
 "golang.org/x/term"
)
func main(){if err:=run(os.Args[1:]);err!=nil{fmt.Fprintln(os.Stderr,"ошибка:",err);os.Exit(1)}}
func readPassword()(string,error){
 fmt.Fprint(os.Stderr,"Пароль: ")
 if term.IsTerminal(int(os.Stdin.Fd())){b,e:=term.ReadPassword(int(os.Stdin.Fd()));fmt.Fprintln(os.Stderr);return string(b),e}
 v,e:=bufio.NewReader(os.Stdin).ReadString('\n');if e!=nil&&len(v)==0{return "",e};return strings.TrimRight(v,"\r\n"),nil
}
func run(args []string)error{
 fs:=flag.NewFlagSet("npmgr",flag.ContinueOnError)
 dbDefault:=strings.TrimSpace(os.Getenv("NAIVEPROXY_DB_PATH"));if dbDefault==""{dbDefault="/opt/NaiveProxy/data/manager.db"}
 dbPath:=fs.String("db",dbDefault,"путь к SQLite")
 if err:=fs.Parse(args);err!=nil{return err}
 if fs.NArg()==0{return fmt.Errorf("команды: init-db, domain-add, serve, apply, runtime-validate, status, traffic-process, caddy-config, caddy-prepare, caddy-reload, backup, backup-list, backup-delete, restore, user-create, user-list, user-show, user-disable, user-enable, user-password, user-delete, upstream-scan, upstream-list, upstream-add, upstream-delete")}
 if fs.Arg(0)=="restore"{
  cmd:=flag.NewFlagSet("restore",flag.ContinueOnError);archive:=cmd.String("file","","путь к архиву резервной копии")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};if *archive==""{return fmt.Errorf("укажите -file")}
  absDB,err:=filepath.Abs(*dbPath);if err!=nil{return err}
  return backup.Restore(*archive,absDB,filepath.Dir(absDB))
 }
 var a *app.App;var err error;if fs.Arg(0)=="serve"{a,err=app.OpenLocked(*dbPath)}else{a,err=app.Open(*dbPath)};if err!=nil{return err};defer a.Close()
 apply:=func()error{ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();return a.Caddy.Apply(ctx)}
 switch fs.Arg(0){
 case "init-db":fmt.Println("База данных и ключ шифрования готовы");return nil
 case "import-legacy-settings":
  cmd:=flag.NewFlagSet("import-legacy-settings",flag.ContinueOnError);settingsPath:=cmd.String("settings","/opt/NaiveProxy/config/settings.json","путь к settings.json");usersPath:=cmd.String("users","/opt/NaiveProxy/config/users.tsv","путь к users.tsv")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  settings,err:=legacyconfig.ReadSettings(*settingsPath);if err!=nil{return err}
  legacyUsers,err:=legacyconfig.ReadUsers(*usersPath);if err!=nil{return err}
  if len(legacyUsers)==0{return fmt.Errorf("legacy users file is empty; refusing to import an installation without proxy users")}
  if err=a.ImportLegacy(settings,legacyUsers);err!=nil{return err}
  fmt.Printf("Настройки установщика и учетные записи импортированы атомарно. Пользователей: %d. Пароли не выводились.\n",len(legacyUsers))
  return nil
 case "domain-add":
  cmd:=flag.NewFlagSet("domain-add",flag.ContinueOnError)
  hostname:=cmd.String("hostname","","домен подключения")
  probe:=cmd.String("probe-domain","","probe-домен")
  carrierMode:=cmd.String("carrier-mode","https","carrier mode: https, quic, both")
  ips:=cmd.String("expected-ips","","ожидаемые IPv4/IPv6 адреса сервера через запятую")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  if *hostname==""||*probe==""||strings.TrimSpace(*ips)==""{return fmt.Errorf("укажите -hostname, -probe-domain и -expected-ips")}
  expected:=strings.Fields(strings.ReplaceAll(*ips,","," "))
  ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
  profile,err:=a.Domains.EnsureWithCarrier(ctx,*hostname,*probe,expected,*carrierMode);if err!=nil{return err}
  fmt.Printf("Доменный профиль создан: %s\nПодключение: %s\nProbe: %s\nCarrier: %s\nDNS A/AAAA: %s\n",profile.ID,profile.Hostname,profile.ProbeDomain,profile.CarrierMode,strings.Join(profile.ResolvedIPs,", "))
  return nil
 case "backup":
  cmd:=flag.NewFlagSet("backup",flag.ContinueOnError);file:=cmd.String("file","","путь для архива; пусто — каталог backups в data dir")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};ctx,cancel:=context.WithTimeout(context.Background(),10*time.Minute);defer cancel()
  if *file!=""{if err:=a.Backups.Create(ctx,*file);err!=nil{return err};fmt.Println(*file);return nil}
  path,err:=a.Backups.CreateDefault(ctx);if err!=nil{return err};fmt.Println(path);return nil
 case "backup-list":
  list,err:=a.Backups.List();if err!=nil{return err};for _,item:=range list{fmt.Printf("%s\t%d bytes\t%s\n",item.Name,item.Size,item.ModifiedAt.Format(time.RFC3339))};return nil
 case "backup-delete":
  cmd:=flag.NewFlagSet("backup-delete",flag.ContinueOnError);name:=cmd.String("name","","имя архива")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};return a.Backups.Delete(*name)
 case "upstream-scan":
  ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
  candidates,err:=a.Upstreams.Discover(ctx);if err!=nil{return err}
  if len(candidates)==0{fmt.Println("Локальные HTTP-порты не обнаружены");return nil}
  for i,c:=range candidates{if c.HTTPStatus>0{fmt.Printf("[%d] %s — HTTP %d\n",i+1,c.URL,c.HTTPStatus)}else{fmt.Printf("[%d] %s — HTTP не отвечает (%s)\n",i+1,c.URL,c.Error)}}
  return nil
 case "upstream-list":
  items,err:=a.Upstreams.List();if err!=nil{return err}
  for _,item:=range items{fmt.Printf("%s\t%s\t%s\tHTTP %d\t%s\n",item.ID,item.Hostname,item.TargetURL,item.HTTPStatus,item.Status)}
  return nil
 case "upstream-add":
  cmd:=flag.NewFlagSet("upstream-add",flag.ContinueOnError)
  hostname:=cmd.String("hostname","","публичный домен")
  port:=cmd.Int("port",0,"локальный HTTP-порт; 0 — выбрать из обнаруженных")
  ips:=cmd.String("expected-ips","","IPv4/IPv6 сервера через запятую")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  reader:=bufio.NewReader(os.Stdin)
  host:=strings.TrimSpace(*hostname);if host==""{value,err:=promptLine(reader,"Публичный домен: ");if err!=nil{return err};host=value}
  expectedRaw:=strings.TrimSpace(*ips);if expectedRaw==""{value,err:=promptLine(reader,"Публичные IP сервера через запятую: ");if err!=nil{return err};expectedRaw=value}
  selectedPort:=*port
  if selectedPort==0{ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);var err error;selectedPort,err=selectUpstreamPort(ctx,a.Upstreams,reader);cancel();if err!=nil{return err}}
  expected:=strings.Fields(strings.ReplaceAll(expectedRaw,","," "))
  ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second);item,err:=a.Upstreams.Add(ctx,host,selectedPort,expected);cancel();if err!=nil{return err}
  if err=apply();err!=nil{_,_ = a.Upstreams.Delete(item.ID);return fmt.Errorf("upstream сохранён не был: %w",err)}
  fmt.Printf("Публичный домен %s направлен на %s — HTTP %d\n",item.Hostname,item.TargetURL,item.HTTPStatus)
  return nil
 case "upstream-delete":
  cmd:=flag.NewFlagSet("upstream-delete",flag.ContinueOnError);id:=cmd.String("id","","ID upstream")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  item,err:=a.Upstreams.Delete(*id);if err!=nil{return err}
  if err=apply();err!=nil{if restoreErr:=a.Upstreams.Restore(item);restoreErr!=nil{return fmt.Errorf("Caddy не обновлён (%v), восстановить upstream не удалось: %w",err,restoreErr)};return err}
  fmt.Println("Удалён public_upstream:",item.Hostname);return nil
 case "serve":
  cmd:=flag.NewFlagSet("serve",flag.ContinueOnError)
  listenDefault:=strings.TrimSpace(os.Getenv("NAIVEPROXY_PANEL_LISTEN"));if listenDefault==""{listenDefault="127.0.0.1:8787"}
  webDefault:=strings.TrimSpace(os.Getenv("NAIVEPROXY_PANEL_WEB_DIR"));if webDefault==""{webDefault="/opt/NaiveProxy/panel-web"}
  addr:=cmd.String("listen",listenDefault,"адрес API");webDir:=cmd.String("web-dir",webDefault,"каталог web UI")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  var h *api.Server
  if hashPath:=strings.TrimSpace(os.Getenv("NAIVEPROXY_ADMIN_TOKEN_HASH_FILE"));hashPath!="" {
   raw,readErr:=os.ReadFile(hashPath);if readErr!=nil{return fmt.Errorf("прочитать хеш административного токена: %w",readErr)}
   h,err=api.NewWithTokenHash(a.Users,string(raw))
  } else {
   h,err=api.New(a.Users,os.Getenv("NAIVEPROXY_ADMIN_TOKEN"))
  }
  if err!=nil{return err}
  h.WithDomains(a.Domains).WithTLS(a.TLS).WithRuntime(a.Caddy).WithBackups(a.Backups).WithUpstreams(a.Upstreams).WithWebDir(*webDir).WithMutationLock(&a.MutationMu)
  srv:=&http.Server{Addr:*addr,Handler:h.Handler(),ReadHeaderTimeout:5*time.Second,ReadTimeout:15*time.Second,WriteTimeout:10*time.Minute,IdleTimeout:60*time.Second,MaxHeaderBytes:16*1024}
  ctx,cancel:=context.WithCancel(context.Background());defer cancel()
  if _,err:=a.Users.ExpireDue();err!=nil{return err}
  if _,err:=a.Traffic.ProcessAvailable();err!=nil{return err}
  if err:=a.Caddy.Apply(ctx);err!=nil{return fmt.Errorf("применить стартовую конфигурацию Caddy: %w",err)}
  go trafficWorker(ctx,a)
  fmt.Println("API и web UI слушают",*addr);err=srv.ListenAndServe();if err==http.ErrServerClosed{return nil};return err
 case "apply":return apply()
 case "panel-info":
  domains,err:=a.Domains.List();if err!=nil{return err}
  if len(domains)==0{return fmt.Errorf("домен подключения не настроен")}
  port:=443
  if a.LegacySettings!=nil&&a.LegacySettings.Server.ListenPort>0{port=a.LegacySettings.Server.ListenPort}
  http3:=false
  for _,domain:=range domains{if domain.CarrierMode=="quic"||domain.CarrierMode=="both"{http3=true}}
  return json.NewEncoder(os.Stdout).Encode(map[string]any{"domain":domains[0].Hostname,"port":port,"http3":http3})
 case "status":
  ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
  if err:=a.Caddy.HealthCheck(ctx);err!=nil{return fmt.Errorf("Caddy health-check: %w",err)}
  userList,err:=a.Users.List();if err!=nil{return err}
  domainList,err:=a.Domains.List();if err!=nil{return err}
  activeUsers,readyDomains:=0,0
  for _,u:=range userList{if u.Status=="active"{activeUsers++}}
  for _,d:=range domainList{if d.Status=="ready"{readyDomains++}}
  fmt.Printf("Database: healthy\nCaddy: healthy\nUsers: %d (%d active)\nDomains: %d (%d ready)\n",len(userList),activeUsers,len(domainList),readyDomains)
  return nil
 case "runtime-validate":ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();return a.Caddy.Validate(ctx)
 case "traffic-process":
  expired,err:=a.Users.ExpireDue();if err!=nil{return err}
  changed,err:=a.Traffic.ProcessAvailable();if err!=nil{return err}
  if changed||expired>0{fmt.Println("Обработаны трафик и сроки действия; применяю обновлённые статусы");return apply()}
  fmt.Println("Журнал обработан; изменений доступа нет");return nil
 case "caddy-prepare":
  if _,err:=a.Users.ExpireDue();err!=nil{return err}
  if _,err:=a.Traffic.ProcessAvailable();err!=nil{return err}
  ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();path,err:=a.Caddy.Prepare(ctx);if err!=nil{return err};fmt.Println("Стартовый Caddyfile подготовлен:",path);return nil
 case "caddy-config":ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();path,err:=a.Caddy.Prepare(ctx);if err!=nil{return err};fmt.Println("Caddyfile проверен:",path);return nil
 case "caddy-reload":return apply()
 case "user-list":
  list,err:=a.Users.List();if err!=nil{return err};for _,u:=range list{fmt.Printf("%s\t%s\t%s\t%s\t%d/%d\n",u.ID,u.Username,u.Status,u.ExpiresAt,u.TrafficUsedBytes,u.TrafficLimitBytes)};return nil
 case "user-show":
  cmd:=flag.NewFlagSet("user-show",flag.ContinueOnError);id:=cmd.String("id","","ID");if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};u,err:=a.Users.Get(*id);if err!=nil{return err}
  fmt.Printf("ID: %s\nЛогин: %s\nСтатус: %s\nСрок: %s\nТрафик: %d/%d\n",u.ID,u.Username,u.Status,u.ExpiresAt,u.TrafficUsedBytes,u.TrafficLimitBytes);return nil
 case "user-create":
  cmd:=flag.NewFlagSet("user-create",flag.ContinueOnError);name:=cmd.String("username","","логин");expiry:=cmd.String("expires-at","","RFC3339");limit:=cmd.Int64("traffic-limit-bytes",0,"лимит байт, 0 — без лимита")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};password,err:=readPassword();if err!=nil{return err};u,err:=a.Users.Create(*name,password,*expiry,*limit);if err!=nil{return err};if err=apply();err!=nil{return err};fmt.Println(u.ID);return nil
 case "user-disable","user-enable":
  cmd:=flag.NewFlagSet(fs.Arg(0),flag.ContinueOnError);id:=cmd.String("id","","ID");if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};status:="disabled";if fs.Arg(0)=="user-enable"{status="active"};if err:=a.Users.SetStatus(*id,status);err!=nil{return err};return apply()
 case "user-password":
  cmd:=flag.NewFlagSet("user-password",flag.ContinueOnError);id:=cmd.String("id","","ID");if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};password,err:=readPassword();if err!=nil{return err};if err=a.Users.ChangePassword(*id,password);err!=nil{return err};return apply()
 case "user-delete":
  cmd:=flag.NewFlagSet("user-delete",flag.ContinueOnError);id:=cmd.String("id","","ID");if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err};if err:=a.Users.Delete(*id);err!=nil{return err};return apply()
 default:return fmt.Errorf("неизвестная команда %q",fs.Arg(0))
 }
}

func trafficWorker(ctx context.Context,a *app.App){
 ticker:=time.NewTicker(2*time.Second);defer ticker.Stop()
 for{select{case <-ctx.Done():return;case <-ticker.C:
  a.MutationMu.Lock()
  expired,expireErr:=a.Users.ExpireDue()
  if expireErr!=nil{fmt.Fprintln(os.Stderr,"ошибка проверки сроков пользователей:",expireErr)}
  changed,trafficErr:=a.Traffic.ProcessAvailable()
  if trafficErr!=nil{fmt.Fprintln(os.Stderr,"ошибка обработки трафика:",trafficErr)}
  if expired>0||changed{fmt.Fprintln(os.Stderr,"обнаружено изменение состояния пользователей/трафика; синхронизирую Caddy")}
  // Always reconcile desired DB state with the effective Caddy config. Manager.Apply
  // is idempotent for a healthy, unchanged config and keeps proxy access fail-closed
  // after a failed update until a later retry succeeds.
  applyCtx,cancel:=context.WithTimeout(ctx,30*time.Second)
  if err:=a.Caddy.Apply(applyCtx);err!=nil{fmt.Fprintln(os.Stderr,"ошибка синхронизации Caddy:",err)}
  cancel()
  a.MutationMu.Unlock()
 }}
}

func promptLine(reader *bufio.Reader,label string)(string,error){
 fmt.Print(label);value,err:=reader.ReadString('\n');if err!=nil&&len(value)==0{return "",err};return strings.TrimSpace(value),nil
}
func selectUpstreamPort(ctx context.Context,svc *upstreams.Service,reader *bufio.Reader)(int,error){
 for{
  candidates,err:=svc.Discover(ctx);if err!=nil{return 0,err}
  usable:=make([]upstreams.Candidate,0,len(candidates))
  for _,c:=range candidates{if c.HTTPStatus>0{usable=append(usable,c)}}
  if len(usable)==0{fmt.Println("HTTP-приложения не найдены")}
  for i,c:=range usable{fmt.Printf("[%d] %s — HTTP %d\n",i+1,c.URL,c.HTTPStatus)}
  value,err:=promptLine(reader,"Выберите номер или r для повторного сканирования: ");if err!=nil{return 0,err}
  if strings.EqualFold(value,"r"){continue}
  n,err:=strconv.Atoi(value);if err!=nil||n<1||n>len(usable){fmt.Println("Некорректный номер, попробуйте ещё раз");continue}
  return usable[n-1].Port,nil
 }
}
