package caddy

import (
 "bytes"
 "context"
 "crypto/ecdsa"
 "crypto/elliptic"
 "crypto/rand"
 "crypto/tls"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/base64"
 "encoding/pem"
 "io"
 "math/big"
 "net"
 "net/http"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/caddyserver/forwardproxy/sessions"
)

// TestGeneratedCaddyfileHTTP2Connect exercises the production Caddyfile,
// TLS ALPN, authenticated CONNECT and session visibility across processes.
func TestGeneratedCaddyfileHTTP2Connect(t *testing.T) {
 binary:=os.Getenv("CADDY_BIN")
 if binary=="" { t.Skip("CADDY_BIN is not set; run through the Caddy integration workflow") }
 target,err:=net.Listen("tcp","8.8.8.8:8444")
 if err!=nil { t.Fatalf("listen on test alias 8.8.8.8:8444 (CI must add the loopback alias): %v",err) }
 defer target.Close()
 targetAddr:=target.Addr().String()
 go func(){ conn,e:=target.Accept();if e!=nil{return};defer conn.Close();_,_=io.Copy(conn,conn) }()

 dir:=t.TempDir()
 certPath,keyPath:=writeGeneratedProxyCertificate(t,dir)
 sessionsPath:=filepath.Join(dir,"online-sessions.json")
 t.Setenv("NAIVEPROXY_SESSIONS_PATH",sessionsPath)
 rendered,err:=Render(Config{
  Domain:"proxy.example.test",ProbeDomain:"gate.example.test",Port:8443,AdminPort:2019,
  TLSCertPath:certPath,TLSKeyPath:keyPath,
  Users:[]Credential{{Username:"ci-user",Password:"ci-test-password-not-for-production"}},
 })
 if err!=nil { t.Fatal(err) }
 rendered=strings.Replace(rendered,"{\n\tadmin ","{\n\thttp_port 18080\n\thttps_port 8443\n\tadmin ",1)
 rendered=strings.ReplaceAll(rendered,"ports 80 443","ports 80 443 8444")
 configPath:=filepath.Join(dir,"Caddyfile")
 if err:=os.WriteFile(configPath,[]byte(rendered),0600);err!=nil{t.Fatal(err)}

 var caddyLog bytes.Buffer
 cmd:=exec.Command(binary,"run","--config",configPath,"--adapter","caddyfile")
 cmd.Env=os.Environ()
 cmd.Stdout=&caddyLog;cmd.Stderr=&caddyLog
 if err:=cmd.Start();err!=nil{t.Fatalf("start generated Caddy: %v",err)}
 defer func(){_ = cmd.Process.Kill();_ = cmd.Wait()}()

 ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second)
 defer cancel()
 ready:=false
 deadline:=time.Now().Add(10*time.Second)
 for time.Now().Before(deadline) {
  conn,dialErr:=net.DialTimeout("tcp","127.0.0.1:8443",250*time.Millisecond)
  if dialErr==nil {
   tlsConn:=tls.Client(conn,&tls.Config{InsecureSkipVerify:true,ServerName:"proxy.example.test",NextProtos:[]string{"h2"}})
   if handshakeErr:=tlsConn.Handshake();handshakeErr==nil&&tlsConn.ConnectionState().NegotiatedProtocol=="h2" {
    ready=true;_ = tlsConn.Close();break
   }
   _ = conn.Close()
  }
  select { case <-ctx.Done():t.Fatalf("generated Caddy did not negotiate h2: %v\n%s",ctx.Err(),caddyLog.String());case <-time.After(100*time.Millisecond): }
 }
 if !ready { t.Fatalf("generated Caddy did not negotiate TLS ALPN h2\n%s",caddyLog.String()) }

 transport:=&http.Transport{
  ForceAttemptHTTP2:true,
  TLSClientConfig:&tls.Config{InsecureSkipVerify:true,ServerName:"proxy.example.test"},
  DialContext:func(ctx context.Context,network,_ string)(net.Conn,error){return (&net.Dialer{}).DialContext(ctx,network,"127.0.0.1:8443")},
 }
 defer transport.CloseIdleConnections()
 reader,writer:=io.Pipe()
 request:=&http.Request{Method:http.MethodConnect,URL:&url.URL{Scheme:"https",Host:targetAddr},Host:targetAddr,Header:make(http.Header),Body:reader,ContentLength:-1}
 request.Header.Set("Proxy-Authorization","Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
 type result struct{response *http.Response;err error}
 resultCh:=make(chan result,1)
 go func(){response,roundTripErr:=transport.RoundTrip(request.WithContext(ctx));resultCh<-result{response,roundTripErr}}()
 var response *http.Response
 select {
 case got:=<-resultCh:
  if got.err!=nil{_ = writer.Close();t.Fatalf("generated HTTP/2 CONNECT failed: %v\n%s",got.err,caddyLog.String())}
  response=got.response
 case <-ctx.Done():
  _ = writer.Close();t.Fatalf("generated HTTP/2 CONNECT timed out: %v\n%s",ctx.Err(),caddyLog.String())
 }
 if response.StatusCode!=http.StatusOK{body,_:=io.ReadAll(response.Body);_ = response.Body.Close();_ = writer.Close();t.Fatalf("generated HTTP/2 CONNECT returned %d: %s\n%s",response.StatusCode,body,caddyLog.String())}
 if response.ProtoMajor!=2{t.Fatalf("generated CONNECT used HTTP/%d, want HTTP/2",response.ProtoMajor)}
 if !sessions.UserOnline("ci-user"){t.Fatal("Caddy process established HTTP/2 CONNECT but the separate process cannot see its active session")}

 payload:=[]byte("production-generated-http2-connect")
 writeDone:=make(chan error,1)
 go func(){_,writeErr:=writer.Write(payload);closeErr:=writer.Close();if writeErr!=nil{writeDone<-writeErr}else{writeDone<-closeErr}}()
 echoed:=make([]byte,len(payload))
 if _,err:=io.ReadFull(response.Body,echoed);err!=nil{_ = response.Body.Close();t.Fatalf("read generated HTTP/2 tunnel: %v\n%s",err,caddyLog.String())}
 _ = response.Body.Close()
 if err:=<-writeDone;err!=nil{t.Fatalf("write generated HTTP/2 tunnel: %v",err)}
 if !bytes.Equal(echoed,payload){t.Fatalf("HTTP/2 tunnel echo mismatch: got %q want %q",echoed,payload)}
}

func writeGeneratedProxyCertificate(t *testing.T,dir string)(string,string){
 t.Helper()
 key,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{t.Fatal(err)}
 serial,err:=rand.Int(rand.Reader,new(big.Int).Lsh(big.NewInt(1),120));if err!=nil{t.Fatal(err)}
 tmpl:=x509.Certificate{SerialNumber:serial,Subject:pkix.Name{CommonName:"proxy.example.test"},DNSNames:[]string{"proxy.example.test","gate.example.test"},NotBefore:time.Now().Add(-time.Minute),NotAfter:time.Now().Add(time.Hour),KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},BasicConstraintsValid:true}
 der,err:=x509.CreateCertificate(rand.Reader,&tmpl,&tmpl,&key.PublicKey,key);if err!=nil{t.Fatal(err)}
 keyDER,err:=x509.MarshalECPrivateKey(key);if err!=nil{t.Fatal(err)}
 certPath:=filepath.Join(dir,"cert.pem");keyPath:=filepath.Join(dir,"key.pem")
 if err:=os.WriteFile(certPath,pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der}),0600);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(keyPath,pem.EncodeToMemory(&pem.Block{Type:"EC PRIVATE KEY",Bytes:keyDER}),0600);err!=nil{t.Fatal(err)}
 return certPath,keyPath
}
