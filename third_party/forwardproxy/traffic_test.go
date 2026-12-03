package forwardproxy
import (
 "bytes"
 "encoding/json"
 "net"
 "net/http/httptest"
 "encoding/base64"
 "os"
 "path/filepath"
 "sync/atomic"
 "testing"
)
func TestTrafficLogRecordsPerUserBytes(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"private","events.jsonl")
 recordTraffic(path,"alice","user-id-123",123,456,nil)
 data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 var event map[string]any
 if err:=json.Unmarshal(bytes.TrimSpace(data),&event);err!=nil{t.Fatal(err)}
 if event["username"]!="alice"||event["user_id"]!="user-id-123"||event["upload_bytes"].(float64)!=123||event["download_bytes"].(float64)!=456{t.Fatalf("unexpected event: %#v",event)}
 info,err:=os.Stat(path);if err!=nil{t.Fatal(err)};if info.Mode().Perm()!=0600{t.Fatalf("log permissions: %o",info.Mode().Perm())}
 dir,err:=os.Stat(filepath.Dir(path));if err!=nil{t.Fatal(err)};if dir.Mode().Perm()!=0700{t.Fatalf("directory permissions: %o",dir.Mode().Perm())}
}
func TestCountingConnTracksReadAndWrite(t *testing.T) {
 a,b:=net.Pipe();defer a.Close();defer b.Close()
 readCount,writeCount:=&atomic.Int64{},&atomic.Int64{}
 c:=&countingConn{Conn:a,readCounter:readCount,writeCounter:writeCount}
 go func(){_,_=b.Write([]byte("upload"))}()
 buf:=make([]byte,6);if _,err:=c.Read(buf);err!=nil{t.Fatal(err)}
 go func(){r:=make([]byte,8);_,_=b.Read(r)}()
 if _,err:=c.Write([]byte("download"));err!=nil{t.Fatal(err)}
 if readCount.Load()!=6||writeCount.Load()!=8{t.Fatalf("read=%d write=%d",readCount.Load(),writeCount.Load())}
}
func TestProxyUsernameExtractsOnlyUsername(t *testing.T) {
 req:=httptest.NewRequest("CONNECT","https://example.com:443",nil)
 req.Header.Set("Proxy-Authorization","Basic "+base64.StdEncoding.EncodeToString([]byte("alice:private-password")))
 if got:=proxyUsername(req);got!="alice"{t.Fatalf("got %q",got)}
}
type partialWriter struct{max int;data []byte}
func(p *partialWriter)Write(b []byte)(int,error){n:=len(b);if n>p.max{n=p.max};p.data=append(p.data,b[:n]...);return n,nil}
func TestWriteFullHandlesPartialWrites(t *testing.T){
 w:=&partialWriter{max:2};input:=[]byte("abcdef");n,err:=writeFull(w,input)
 if err!=nil||n!=len(input)||string(w.data)!="abcdef"{t.Fatalf("n=%d err=%v data=%q",n,err,w.data)}
}

func TestTrafficLogRotatesAtBoundedSize(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"traffic.jsonl")
 old:=bytes.Repeat([]byte("x"),int(trafficLogMaxBytes))
 if err:=os.WriteFile(path,old,0600);err!=nil{t.Fatal(err)}
 recordTraffic(path,"alice","id",1,2,nil)
 rotated,err:=os.Stat(path+".1");if err!=nil{t.Fatalf("expected rotated file: %v",err)}
 if rotated.Size()!=trafficLogMaxBytes{t.Fatalf("rotated size=%d",rotated.Size())}
 current,err:=os.Stat(path);if err!=nil{t.Fatal(err)}
 if current.Size()>=trafficLogMaxBytes{t.Fatalf("current log was not bounded: %d",current.Size())}
}
