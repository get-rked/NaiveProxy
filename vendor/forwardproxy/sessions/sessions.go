// Package sessions tracks active authenticated proxy tunnels across the Caddy and manager processes.
package sessions
import (
 "encoding/json"
 "errors"
 "os"
 "path/filepath"
 "strconv"
 "strings"
 "sync"
 "syscall"
)
const sessionsPathEnv = "NAIVEPROXY_SESSIONS_PATH"
var active = struct { sync.Mutex; users map[string]int }{users: make(map[string]int)}
type diskSessions map[string]map[string]int
func normalized(username string) string { return strings.ToLower(strings.TrimSpace(username)) }
func persistentPath() string { return strings.TrimSpace(os.Getenv(sessionsPathEnv)) }

// Begin registers one active tunnel and returns an idempotent release function.
// A configured state file is shared by the separate Caddy and manager processes.
func Begin(username string) func() {
 username=normalized(username);if username==""{return func(){}}
 path:=persistentPath()
 if path!=""{_ = updateFile(path,func(state diskSessions){pid:=strconv.Itoa(os.Getpid());if state[pid]==nil{state[pid]=make(map[string]int)};state[pid][username]++})}else{active.Lock();active.users[username]++;active.Unlock()}
 var once sync.Once
 return func(){once.Do(func(){
  if path!=""{_ = updateFile(path,func(state diskSessions){pid:=strconv.Itoa(os.Getpid());if state[pid][username]<=1{delete(state[pid],username)}else{state[pid][username]--};if len(state[pid])==0{delete(state,pid)}})}else{active.Lock();if active.users[username]<=1{delete(active.users,username)}else{active.users[username]--};active.Unlock()}
 })}
}

// OnlineUsers returns one snapshot for the manager API. Dead process records are
// pruned in one locked transaction, avoiding one disk sync per listed user.
func OnlineUsers() map[string]bool {
 online:=make(map[string]bool)
 path:=persistentPath()
 if path!=""{
  err:=updateFile(path,func(state diskSessions){for rawPID,users:=range state{pid,e:=strconv.Atoi(rawPID);if e!=nil||!processAlive(pid){delete(state,rawPID);continue};for username,count:=range users{if count>0{online[normalized(username)]=true}}}})
  if err!=nil{return map[string]bool{}}
  return online
 }
 active.Lock();defer active.Unlock()
 for username,count:=range active.users{if count>0{online[normalized(username)]=true}}
 return online
}
func UserOnline(username string)bool{return OnlineUsers()[normalized(username)]}
func processAlive(pid int)bool{if pid<=0{return false};err:=syscall.Kill(pid,0);return err==nil||errors.Is(err,syscall.EPERM)}
func updateFile(path string,mutate func(diskSessions))error{
 if !filepath.IsAbs(path){return errors.New("sessions path must be absolute")}
 dir:=filepath.Dir(path);if err:=os.MkdirAll(dir,0700);err!=nil{return err}
 lock,err:=os.OpenFile(path+".lock",os.O_CREATE|os.O_RDWR,0660);if err!=nil{return err};defer lock.Close()
 if err:=lock.Chmod(0660);err!=nil{return err}
 if err:=syscall.Flock(int(lock.Fd()),syscall.LOCK_EX);err!=nil{return err};defer syscall.Flock(int(lock.Fd()),syscall.LOCK_UN)
 state:=make(diskSessions);data,err:=os.ReadFile(path)
 if err==nil&&len(data)>0{if err:=json.Unmarshal(data,&state);err!=nil{return err}}else if err!=nil&&!os.IsNotExist(err){return err}
 if state==nil{state=make(diskSessions)};mutate(state)
 encoded,err:=json.Marshal(state);if err!=nil{return err}
 tmp,err:=os.CreateTemp(dir,".sessions-*.tmp");if err!=nil{return err};tmpName:=tmp.Name();defer os.Remove(tmpName)
 if err:=tmp.Chmod(0660);err!=nil{tmp.Close();return err};if _,err:=tmp.Write(encoded);err!=nil{tmp.Close();return err};if err:=tmp.Sync();err!=nil{tmp.Close();return err};if err:=tmp.Close();err!=nil{return err}
 return os.Rename(tmpName,path)
}
