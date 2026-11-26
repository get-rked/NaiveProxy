// Package sessions tracks active authenticated proxy tunnels.
package sessions

import "sync"

var active = struct {
 sync.Mutex
 users map[string]int
}{users: make(map[string]int)}

// Begin registers one active tunnel and returns an idempotent release function.
func Begin(username string) func() {
 if username == "" {
  return func() {}
 }
 active.Lock()
 active.users[username]++
 active.Unlock()

 var once sync.Once
 return func() {
  once.Do(func() {
   active.Lock()
   if active.users[username] <= 1 {
    delete(active.users, username)
   } else {
    active.users[username]--
   }
   active.Unlock()
  })
 }
}

// UserOnline reports whether at least one authenticated tunnel is active.
func UserOnline(username string) bool {
 active.Lock()
 defer active.Unlock()
 return active.users[username] > 0
}
