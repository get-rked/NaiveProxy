// Package clientconfig owns all client credentials, share links and outbound
// definitions for the installer, CLI exports and live subscriptions.
package clientconfig

import (
    "bufio"
    "encoding/base64"
    "encoding/json"
    "errors"
    "fmt"
    "net/url"
    "os"
    "os/exec"
    "path/filepath"
    "regexp"
    "strings"
)

type Profile struct {
    Server string
    Port int
    Username, Password string
}

func (p Profile) Outbound(tag string,quic bool) map[string]any {
    out:=map[string]any{
        "type":"naive","tag":tag,"server":p.Server,"server_port":p.Port,
        "username":p.Username,"password":p.Password,"insecure_concurrency":0,
        "extra_headers":map[string]string{"User-Agent":"sing-box"},
        "quic":quic,"tls":map[string]any{"enabled":true,"server_name":p.Server},
    }
    if quic { out["quic_congestion_control"]="bbr" }
    return out
}

func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s),"+","%20") }

func (p Profile) links()(string,string) {
    addr:=fmt.Sprintf("%s:%d",p.Server,p.Port)
    label:=escape(p.Username)
    encoded:=base64.StdEncoding.EncodeToString([]byte(p.Username+":"+p.Password+"@"+addr))
    return "naive+https://"+label+":"+escape(p.Password)+"@"+addr+"#"+label,
        "http2://"+encoded+"?padding=1&uot=2&tfo=1#"+label
}

func write(path string,data []byte) error {
    f,err:=os.OpenFile(path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
    if err!=nil { return err }
    if _,err=f.Write(data);err!=nil { f.Close();return err }
    return f.Close()
}

var login=regexp.MustCompile("^[A-Za-z0-9._-]{1,64}$")

func Render(planPath,usersPath,dir string) error {
    var plan struct {
        Server struct {
            Domain string
            Port int `json:"listen_port"`
            HTTP3 bool
        }
        Upstream struct { Release string `json:"recommended_client_release"` } `json:"upstream_versions"`
        PAC struct { Enabled bool; Path string }
    }
    raw,err:=os.ReadFile(planPath)
    if err!=nil { return err }
    if err=json.Unmarshal(raw,&plan);err!=nil { return err }
    server:=plan.Server
    if server.Domain=="" || server.Port<1 || server.Port>65535 { return errors.New("invalid endpoint") }
    host:=server.Domain
    if server.Port!=443 { host+=fmt.Sprintf(":%d",server.Port) }
    users,err:=os.Open(usersPath)
    if err!=nil { return err }
    defer users.Close()
    summary:=[]string{"NaiveProxy Server Manager",fmt.Sprintf("Server: %s:%d",server.Domain,server.Port),
        "Recommended native client: "+plan.Upstream.Release,"Keep this file private.",""}
    index:=0
    scanner:=bufio.NewScanner(users)
    for scanner.Scan() {
        if scanner.Text()=="" { continue }
        u,pw,ok:=strings.Cut(scanner.Text(),"\t")
        if !ok || !login.MatchString(u) || pw=="" || strings.Contains(pw,"\t") { return errors.New("invalid client record") }
        index++
        p:=Profile{server.Domain,server.Port,u,pw}
        naive,shadow:=p.links()
        base:=fmt.Sprintf("%03d-%s",index,u)
        for kind,link:=range map[string]string{"naive":naive,"shadowrocket":shadow} {
            prefix:=filepath.Join(dir,kind+"-"+base)
            if err=write(prefix+".uri",[]byte(link+"\n"));err!=nil { return err }
            cmd:=exec.Command("qrencode","-t","PNG","-o","-")
            cmd.Stdin=strings.NewReader(link)
            png,e:=cmd.Output()
            if e!=nil { return e }
            if err=write(prefix+".png",png);err!=nil { return err }
        }
        proxy:=escape(u)+":"+escape(pw)+"@"+host
        summary=append(summary,fmt.Sprintf("[%03d] %s",index,u),"Password: "+pw,"HTTPS/H2: https://"+proxy,
            "Naive share: "+naive,"Shadowrocket: "+shadow,"Naive QR: naive-"+base+".png","Shadowrocket QR: shadowrocket-"+base+".png")
        for _,quic:=range []bool{false,true} {
            version,scheme:="h2","https"
            if quic {
                if !server.HTTP3 { continue }
                version,scheme="h3","quic"
                summary=append(summary,"QUIC/H3: quic://"+proxy)
            }
            profiles:=map[string]any{
                "native":map[string]string{"listen":"socks://127.0.0.1:1080","proxy":scheme+"://"+proxy},
                "sing-box":map[string]any{"outbounds":[]any{p.Outbound("naive-"+version,quic)}},
            }
            for kind,profile:=range profiles {
                data,e:=json.MarshalIndent(profile,"","  ")
                if e!=nil { return e }
                if err=write(filepath.Join(dir,kind+"-"+base+"-"+version+".json"),append(data,'\n'));err!=nil { return err }
            }
        }
        summary=append(summary,"")
    }
    if err=scanner.Err();err!=nil { return err }
    if plan.PAC.Enabled { summary=append(summary,"PAC: https://"+host+plan.PAC.Path,"") }
    if index==0 { summary=append(summary,"No client accounts are configured.","Authentication is closed until the first user is added.") }
    return write(filepath.Join(dir,"clients.txt"),[]byte(strings.Join(summary,"\n")))
}
