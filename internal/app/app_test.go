package app

import (
 "path/filepath"
 "testing"

 "github.com/get-rked/NaiveProxy/internal/legacyconfig"
)

func validLegacySettings(root string) legacyconfig.Settings {
 return legacyconfig.Settings{
  SchemaVersion:1,
  Server:legacyconfig.ServerSettings{Domain:"proxy.example.com",ListenPort:443,HTTP3:true,AutoHTTPSRedirects:true},
  TLS:legacyconfig.TLSSettings{Mode:"acme"},
  Decoy:legacyconfig.DecoySettings{Mode:"static",Title:"Welcome",Root:root},
  Privacy:legacyconfig.PrivacySettings{ProbeMode:"secret_domain",ProbeSecret:"gate.example.com",HideIP:true,HideVia:true},
  Egress:legacyconfig.EgressSettings{TargetPortsMode:"web",TargetPorts:[]int{80,443},ACLMode:"hardened",DialTimeout:"30s",MaxIdleConns:256,MaxIdleConnsPerHost:8},
 }
}

func TestImportLegacyIsAtomicAndIdempotent(t *testing.T) {
 dir:=t.TempDir()
 a,err:=Open(filepath.Join(dir,"data","manager.db"))
 if err!=nil{t.Fatal(err)}
 defer a.Close()
 settings:=validLegacySettings(dir)
 legacyUsers:=[]legacyconfig.User{{Username:"alice",Password:"correct-horse-battery"}}
 if err:=a.ImportLegacy(settings,legacyUsers);err!=nil{t.Fatal(err)}
 if a.LegacySettings==nil{t.Fatal("legacy settings were not attached to app")}
 users,err:=a.Users.List();if err!=nil{t.Fatal(err)}
 if len(users)!=1||users[0].Username!="alice"{t.Fatalf("unexpected imported users: %+v",users)}
 if err:=a.ImportLegacy(settings,legacyUsers);err!=nil{t.Fatalf("repeat import should be idempotent: %v",err)}
 users,err=a.Users.List();if err!=nil||len(users)!=1{t.Fatalf("repeat import changed user set: %v %+v",err,users)}
}

func TestImportLegacyRollsBackSettingsWhenUserImportFails(t *testing.T) {
 dir:=t.TempDir()
 a,err:=Open(filepath.Join(dir,"data","manager.db"))
 if err!=nil{t.Fatal(err)}
 defer a.Close()
 settings:=validLegacySettings(dir)
 badUsers:=[]legacyconfig.User{{Username:"bad user",Password:"correct-horse-battery"}}
 if err:=a.ImportLegacy(settings,badUsers);err==nil{t.Fatal("invalid legacy user was imported")}
 if a.LegacySettings!=nil{t.Fatal("settings were attached after failed import")}
 loaded,err:=legacyconfig.Load(a.db);if err!=nil{t.Fatal(err)}
 if loaded!=nil{t.Fatal("settings transaction was not rolled back")}
 users,err:=a.Users.List();if err!=nil||len(users)!=0{t.Fatalf("partial user import detected: %v %+v",err,users)}
}
