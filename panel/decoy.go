package main

import (
 "encoding/json"
 "errors"
 "mime"
 "io"
 "log"
 "net/http"
 "regexp"
 "strings"
 "unicode/utf8"
)

const decoyHTMLLimit = 2 * 1024 * 1024
// JSON can escape a single input byte as six bytes. Allow framing overhead.
const decoyRequestLimit = 6 * decoyHTMLLimit + 64 * 1024
const decoyMultipartLimit = decoyHTMLLimit + 64 * 1024

func decoyBodyLimit(r *http.Request) int64 {
 mediaType,_,_:=mime.ParseMediaType(r.Header.Get("Content-Type"))
 if mediaType=="multipart/form-data"{return decoyMultipartLimit}
 return decoyRequestLimit
}

var decoyDomainPattern=regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$")

func validDecoyDomain(domain string)bool{
 if len(domain)<4||len(domain)>253||!decoyDomainPattern.MatchString(domain){return false}
 for _,label:=range strings.Split(domain,"."){if len(label)>63{return false}}
 return true
}

func (s *server) decoyConfig(w http.ResponseWriter,r *http.Request){
 value,err:=(panelServices{manager:s.manager}).DecoyConfig(r.Context())
 if err!=nil{log.Printf("read decoy configuration: %v",err);writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"Не удалось прочитать HTML-заглушки"});return}
 writeJSON(w,http.StatusOK,value)
}
func (s *server) updateDecoy(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,decoyBodyLimit(r))
 var input panelDecoyUpdate
 mediaType,_,_:=mime.ParseMediaType(r.Header.Get("Content-Type"))
 if mediaType=="multipart/form-data"{
  var err error
  input,err=readDecoyUpload(r)
  if err!=nil{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"Нужен один файл index.html (UTF-8, до 2 МБ) и домен"});return}
 }else{
  // Preserve compatibility with previously installed frontends.
  d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
  if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid decoy configuration"});return}
 }
 input.Domain=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(input.Domain),"."))
 if !validDecoyDomain(input.Domain)||!utf8.ValidString(input.HTML)||strings.TrimSpace(input.HTML)==""||len(input.HTML)>decoyHTMLLimit||strings.ContainsRune(input.HTML,0){writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid domain or HTML content"});return}
 result,err:=(panelServices{manager:s.manager}).UpdateDecoy(r.Context(),input)
 if err!=nil{log.Printf("start decoy change: %v",err);writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"Не удалось запустить применение HTML-заглушки"});return}
 writeJSON(w,http.StatusAccepted,result)
}

 // Stream the upload into bounded memory. Never use client filenames as paths
 // and never write temporary multipart files on the panel host.
func readDecoyUpload(r *http.Request)(panelDecoyUpdate,error){
 var input panelDecoyUpdate
 invalid:=errors.New("invalid decoy upload")
 reader,err:=r.MultipartReader();if err!=nil{return input,invalid}
 seenDomain,seenFile:=false,false
 for {
  part,err:=reader.NextPart()
  if err==io.EOF{break}
  if err!=nil{return input,invalid}
  switch part.FormName(){
  case "domain":
   if seenDomain||part.FileName()!=""{return input,invalid}
   b,err:=io.ReadAll(io.LimitReader(part,254));if err!=nil||len(b)>253{return input,invalid}
   input.Domain=string(b);seenDomain=true
  case "file":
   if seenFile||part.FileName()!="index.html"{return input,invalid}
   b,err:=io.ReadAll(io.LimitReader(part,decoyHTMLLimit+1));if err!=nil||len(b)>decoyHTMLLimit||!utf8.Valid(b){return input,invalid}
   input.HTML=string(b);seenFile=true
  default:return input,invalid
  }
  if err:=part.Close();err!=nil{return input,invalid}
 }
 if !seenDomain||!seenFile{return input,invalid}
 return input,nil
}
