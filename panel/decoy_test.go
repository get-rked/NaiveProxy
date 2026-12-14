package main

import (
 "encoding/json"
 "bytes"
 "mime/multipart"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
)

func TestDecoyHTTPThroughManagerSocket(t *testing.T) {
 // Both pages can contain the maximum allowed HTML with characters that
 // encoding/json escapes, including <, >, and &.
 html:=strings.Repeat("<",decoyHTMLLimit)
 domains:=[]string{"proxy.example.com","probe.example.com"}
 path:=startManagerTestSocket(t,func(req managerRequest)managerResponse{
  switch req.Operation{
  case "decoy.get":
   data,err:=json.Marshal(panelDecoyConfig{Domains:domains,Sites:map[string]string{domains[0]:html,domains[1]:html}})
   if err!=nil{t.Error(err)}
   return managerResponse{OK:true,Data:data}
  case "decoy.update":
   var payload map[string]string
   if err:=json.Unmarshal(req.Payload,&payload);err!=nil||len(payload)!=2||payload["domain"]!=domains[0]||payload["html"]!=html{t.Errorf("invalid update payload: keys=%d error=%v",len(payload),err)}
   return managerResponse{OK:true,Data:json.RawMessage(`{"operation_id":"`+strings.Repeat("a",64)+`","status":"accepted"}`)}
  default:t.Errorf("unexpected operation %q",req.Operation);return managerResponse{Error:"unexpected operation"}
  }
 })
 s:=&server{manager:newManagerClient(path)}
 w:=httptest.NewRecorder()
 s.decoyConfig(w,httptest.NewRequest(http.MethodGet,"/api/decoy",nil))
 if w.Code!=200{t.Fatalf("GET: %d %s",w.Code,w.Body.String())}
 var cfg panelDecoyConfig
 if err:=json.Unmarshal(w.Body.Bytes(),&cfg);err!=nil||cfg.Sites[domains[0]]!=html||cfg.Sites[domains[1]]!=html{t.Fatal("decoy read did not preserve both pages")}
 body,err:=json.Marshal(panelDecoyUpdate{Domain:domains[0],HTML:html});if err!=nil{t.Fatal(err)}
 w=httptest.NewRecorder();s.updateDecoy(w,httptest.NewRequest(http.MethodPost,"/api/decoy/update",strings.NewReader(string(body))))
 if w.Code!=202{t.Fatalf("POST: %d %s",w.Code,w.Body.String())}
 for _,bad:=range []string{`{"domain":"proxy.example.com","html":"hello","sites":null}`,`{"domain":"proxy.example.com","html":""}`,`{"domain":"../etc","html":"hello"}`}{
  w=httptest.NewRecorder();s.updateDecoy(w,httptest.NewRequest(http.MethodPost,"/api/decoy/update",strings.NewReader(bad)))
  if w.Code!=400{t.Fatalf("invalid request accepted: %d",w.Code)}
 }
}

func TestDecoyMultipartUpload(t *testing.T){
 html:="\ufeff<!doctype html>\r\n<h1>Привет</h1>\r\n"
 var calls atomic.Int32
 maxHTML:=strings.Repeat("&",decoyHTMLLimit)
 path:=startManagerTestSocket(t,func(req managerRequest)managerResponse{
  calls.Add(1)
  var p panelDecoyUpdate
  if req.Operation!="decoy.update"||json.Unmarshal(req.Payload,&p)!=nil||p.Domain!="proxy.example.com"||(p.HTML!=html&&p.HTML!=maxHTML){t.Errorf("upload was changed: domain=%q size=%d",p.Domain,len(p.HTML))}
  return managerResponse{OK:true,Data:json.RawMessage(`{"operation_id":"`+strings.Repeat("a",64)+`","status":"accepted"}`)}
 })
 s:=&server{manager:newManagerClient(path)}
 submit:=func(name,content string,duplicate bool)int{
  var b bytes.Buffer;form:=multipart.NewWriter(&b)
  if err:=form.WriteField("domain","proxy.example.com");err!=nil{t.Fatal(err)}
  file,err:=form.CreateFormFile("file",name);if err!=nil{t.Fatal(err)}
  if _,err=file.Write([]byte(content));err!=nil{t.Fatal(err)}
  if duplicate{if err=form.WriteField("domain","probe.example.com");err!=nil{t.Fatal(err)}}
  if err=form.Close();err!=nil{t.Fatal(err)}
  r:=httptest.NewRequest(http.MethodPost,"/api/decoy/update",&b);r.Header.Set("Content-Type",form.FormDataContentType())
  w:=httptest.NewRecorder();s.updateDecoy(w,r);return w.Code
 }
 if code:=submit("index.html",html,false);code!=202{t.Fatalf("upload failed: %d",code)}
 if code:=submit("index.html",maxHTML,false);code!=202{t.Fatalf("maximum upload failed: %d",code)}
 for _,item:=range []struct{name,content string;duplicate bool}{{"wrong.html",html,false},{"index.html","",false},{"index.html","\xff",false},{"index.html",strings.Repeat("x",decoyHTMLLimit+1),false},{"index.html",html,true}}{
  if code:=submit(item.name,item.content,item.duplicate);code!=400{t.Fatalf("invalid upload accepted: %d",code)}
 }
 if calls.Load()!=2{t.Fatalf("invalid upload reached manager: %d",calls.Load())}
}
