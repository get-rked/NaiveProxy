package main

import (
    "encoding/json"
    "fmt"
    "os"
    "path/filepath"
    "syscall"
    "time"
)

// Local diagnostics return aggregate facts only. No raw file contents, user
// identifiers, private paths or command output cross the bridge.
func (b bridge) localDiagnostic(req request) response {
    var payload struct { Key string `json:"key"` }
    if json.Unmarshal(req.Payload,&payload)!=nil { return response{Error:"invalid check"} }
    result:=func(level,detail string)response{
        return response{OK:true,Data:map[string]string{"status":level,"detail":detail}}
    }
    switch payload.Key {
    case "panel_jail": return result(checkPanelJail())
    case "renewal": return result(b.renewalCheck())
    case "profile": return result(b.profileCheck())
    case "integrity": return result(b.integrityCheck())
    case "control":
        info,err:=os.Lstat("/run/naiveproxy-live/users.sock")
        if err!=nil || info.Mode()&os.ModeSocket==0 || info.Mode().Perm()!=0600 {
            return result("error","Проверьте версию Caddy и права сокета управления пользователями.")
        }
        return result("ok","Сокет управления существует, права 0600.")
    case "storage":
        var fs syscall.Statfs_t
        if syscall.Statfs(filepath.Join(b.installRoot,"data"),&fs)!=nil || fs.Blocks==0 {
            return result("warning","Не удалось получить размер диска.")
        }
        free:=float64(fs.Bavail)*float64(fs.Bsize)
        pct:=100*float64(fs.Bavail)/float64(fs.Blocks)
        level:="ok"
        if pct<10 || free<1<<30 {level="warning"}
        if pct<3 || free<128<<20 {level="error"}
        return result(level,fmt.Sprintf("Свободно %.2f ГиБ (%.1f%%).",free/(1<<30),pct))
    case "traffic":
        info,err:=os.Lstat(b.usageFile)
        if os.IsNotExist(err){return result("warning","Файл учёта ещё не создан. Проверьте после первого подключения.")}
        var doc accountUsageDocument
        if err!=nil || !info.Mode().IsRegular() || readJSONFile(b.usageFile,0,&doc)!=nil || doc.Users==nil {
            return result("error","Проверьте права и формат файла учёта трафика.")
        }
        for _,u:=range doc.Users {
            if u.UsedBytes<0 || u.UploadedBytes<0 || u.DownloadedBytes<0 || u.ActiveSessions<0 || u.ActiveDevices<0 ||
                u.UploadedBytes>u.UsedBytes || u.DownloadedBytes>u.UsedBytes-u.UploadedBytes {
                return result("error","Обнаружены противоречивые счётчики трафика.")
            }
        }
        return result("ok",fmt.Sprintf("Проверено записей — %d. Размер файла %.2f МиБ.",len(doc.Users),float64(info.Size())/(1<<20)))
    case "policies":
        var doc accountPolicyDocument
        if readJSONFile(b.policyFile,1<<20,&doc)!=nil || doc.Users==nil {return result("error","Проверьте файл политик и права доступа.")}
        for name,p:=range doc.Users {
            _,err:=time.Parse(time.RFC3339,p.ExpiresAt)
            if !usernamePattern.MatchString(name)||p.TrafficLimitBytes<0||(p.ExpiresAt!="" && err!=nil) {
                return result("error","Проверьте срок действия и лимиты пользователей.")
            }
        }
        return result("ok","Формат политик и лимиты корректны.")
    case "subscriptions":
        doc,err:=b.readSubscriptionTokens()
        if err!=nil {return result("error","Проверьте доступность и формат хранилища подписок.")}
        if len(doc.Tokens)==0 {return result("skipped","Выданных подписок нет.")}
        return result("ok",fmt.Sprintf("Токены прочитаны. Всего подписок — %d.",len(doc.Tokens)))
    case "backups":
        info,err:=os.Lstat(b.backupRoot)
        if os.IsNotExist(err){return result("warning","Резервных копий пока нет.")}
        if err!=nil||!info.IsDir(){return result("error","Каталог резервных копий недоступен.")}
        entries,err:=listBackupFiles(b.backupRoot)
        if err!=nil{return result("error","Проверьте права каталога резервных копий.")}
        if len(entries)==0{return result("warning","Нет архивов с корректными метаданными. Создайте резервную копию.")}
        latest,_:=time.Parse(time.RFC3339,entries[0].CreatedAt)
        level:="ok"
        if time.Since(latest)>7*24*time.Hour {level="warning"}
        return result(level,fmt.Sprintf("Архивов — %d. Последний от %s. Проверены метаданные.",len(entries),latest.UTC().Format("02.01.2006 15:04 UTC")))
    }
    return response{Error:"unknown check"}
}
