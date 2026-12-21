package main

import (
 "encoding/base64"
 "naiveproxy-panel/internal/clientconfig"
 "encoding/json"
 "errors"
 "html/template"
 "net/http"
 "net/url"
 "strings"
)

// Explicit formats always win. Auto is an experimental convenience, not
// an authentication mechanism. Every request still validates its token.
func autoSubscriptionFormat(r *http.Request) string {
 ua:=strings.ToLower(r.UserAgent())
 switch {
 case strings.Contains(ua,"shadowrocket"): return "shadowrocket"
 case strings.Contains(ua,"sing-box") || strings.Contains(ua,"singbox"): return "sing-box"
 case strings.Contains(ua,"naiveproxy"): return "naive"
 case strings.Contains(strings.ToLower(r.Header.Get("Accept")),"text/html"): return "page"
 default: return "shadowrocket"
 }
}

func subscriptionExports(content string)(naive *url.URL,shadow string,err error) {
 for _,line:=range strings.Split(strings.TrimSpace(content),"\n"){
  line=strings.TrimSpace(line)
  parsed,e:=url.Parse(line)
  if e!=nil || parsed.Hostname()=="" {continue}
  switch parsed.Scheme{
  case "naive+https":
   if parsed.User!=nil {if password,ok:=parsed.User.Password();ok&&password!=""&&parsed.User.Username()!=""{naive=parsed}}
  case "http2":
   shadow=line
  }
 }
 if naive==nil||shadow=="" {return nil,"",errors.New("invalid subscription export")}
 return
}

var subscriptionPage=template.Must(template.New("subscription").Parse(`<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="referrer" content="no-referrer"><title>NaiveProxy — подключение</title></head>
<body><main><h1>Подключение NaiveProxy</h1><p>Выберите приложение. Ссылка подписки содержит персональный токен; не передавайте её посторонним.</p>
<h2>sing-box 1.14</h2><p><a href="{{.SingImport}}">Открыть в sing-box</a> · <a href="?format=sing-box" download="sing-box.json">Скачать JSON</a></p>
<h2>Shadowrocket</h2><p><a href="{{.ShadowLink}}">Открыть подключение</a> · <a href="?format=shadowrocket" download="shadowrocket.txt">Скачать список подписки</a></p>
<h2>NaiveProxy</h2><p><a href="?format=naive" download="naive.json">Скачать config.json</a></p>
<p>Если общий QR не распознаётся, используйте отдельную ссылку или QR приложения.</p></main></body></html>`))

func (s *server) serveSubscriptionExport(w http.ResponseWriter,r *http.Request,format,content string) {
 naive,shadow,err:=subscriptionExports(content)
 if err!=nil {http.Error(w,"subscription unavailable",http.StatusServiceUnavailable);return}
 w.Header().Set("Vary","User-Agent, Accept")
 switch format{
 case "naive":
  profile,err:=clientconfig.Parse(naive.String());if err!=nil{http.Error(w,"subscription unavailable",503);return}
  w.Header().Set("Content-Type","application/json; charset=utf-8")
  w.Header().Set("Content-Disposition",`attachment; filename="naive.json"`)
  _=json.NewEncoder(w).Encode(profile.Native(false))
 case "shadowrocket":
  w.Header().Set("Content-Type","text/plain; charset=utf-8")
  _,_=w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(shadow+"\n"))))
 case "page":
  // Build the profile link using the configured proxy host, not arbitrary
  // request Host or the nested url supplied by the caller.
  profile:=url.URL{Scheme:"https",Host:naive.Host,Path:strings.TrimSuffix(s.auth.cookiePath(),"/")+"/sub/"+r.PathValue("token"),RawQuery:"format=sing-box"}
  importURL:=url.URL{Scheme:"sing-box",Host:"import-remote-profile",RawQuery:url.Values{"url":{profile.String()}}.Encode(),Fragment:"NaiveProxy"}
  w.Header().Set("Content-Type","text/html; charset=utf-8")
  // Only the two validated/generated custom schemes are allowed through
  // html/template's scheme filter; other values are never trusted.
  _=subscriptionPage.Execute(w,struct{SingImport,ShadowLink template.URL}{template.URL(importURL.String()),template.URL(shadow)})
 }
}
