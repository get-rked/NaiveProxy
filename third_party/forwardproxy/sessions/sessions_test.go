package sessions

import (
 "sync"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestBeginAndRelease(t *testing.T) {
 const username = "session-test-user"
 if UserOnline(username) { t.Fatal("user unexpectedly online before Begin") }
 release := Begin(username)
 if !UserOnline(username) { t.Fatal("user should be online after Begin") }
 release()
 release()
 if UserOnline(username) { t.Fatal("user should be offline after release") }
}

func TestMultipleSessions(t *testing.T) {
 const username = "session-test-multiple"
 release1 := Begin(username)
 release2 := Begin(username)
 release1()
 if !UserOnline(username) { t.Fatal("one remaining tunnel should keep user online") }
 release2()
 if UserOnline(username) { t.Fatal("user should be offline after all tunnels close") }
}

func TestConcurrentSessions(t *testing.T) {
 const username = "session-test-concurrent"
 const count = 64
 releases := make([]func(), count)
 var wg sync.WaitGroup
 for i := range releases {
  wg.Add(1)
  go func(i int) {
   defer wg.Done()
   releases[i] = Begin(username)
  }(i)
 }
 wg.Wait()
 if !UserOnline(username) { t.Fatal("user should be online after concurrent Begin calls") }
 for _, release := range releases { release() }
 if UserOnline(username) { t.Fatal("user should be offline after all concurrent releases") }
}

func TestSessionUsernameMatchingIsCaseInsensitive(t *testing.T) {
 release := Begin("Session-Test-Case")
 defer release()
 if !UserOnline("session-test-case") { t.Fatal("session lookup should normalize username case") }
}

func TestPersistentSessionsAreVisibleAndReleased(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"online-sessions.json");t.Setenv(sessionsPathEnv,path)
 release:=Begin("Alice")
 if !UserOnline("alice"){t.Fatal("persistent session should be visible to manager lookup")}
 release()
 if UserOnline("ALICE"){t.Fatal("released persistent session should be offline")}
}
func TestPersistentSessionsPruneDeadProcesses(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"online-sessions.json");t.Setenv(sessionsPathEnv,path)
 if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(path,[]byte(`{"2147483647":{"alice":1}}`),0600);err!=nil{t.Fatal(err)}
 if UserOnline("alice"){t.Fatal("dead process session should not be online")}
 data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 if strings.Contains(string(data),"2147483647"){t.Fatalf("stale PID was not pruned: %s",data)}
}
