package sessions

import (
 "sync"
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
