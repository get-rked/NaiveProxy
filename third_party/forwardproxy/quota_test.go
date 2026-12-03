package forwardproxy
import("sync";"testing")
func TestUserQuotaSharedAcrossReloadAndRevocation(t *testing.T){
 name:="quota-test-user-unique";auth:=[][]byte{EncodeAuthCredentials(name,"correct-password-one")}
 first:=configureUserQuotas(auth,[]TrafficLimit{{Username:name,LimitBytes:100,UsedBytes:10}});q1:=first[name]
 if q1==nil{t.Fatal("quota state missing")}
 grant,tracked:=q1.Reserve(89);if grant!=89{t.Fatalf("reserved %d, want 89",grant)};q1.Refund(grant,grant,tracked)
 grant,tracked=q1.Reserve(1);if grant!=1{t.Fatalf("reserved %d, want 1",grant)};q1.Refund(grant,grant,tracked)
 grant,tracked=q1.Reserve(1);if grant!=0||tracked!=true{t.Fatal("quota should be exhausted")}
 second:=configureUserQuotas(auth,[]TrafficLimit{{Username:name,LimitBytes:100,UsedBytes:100}})
 if second[name]!=q1||!second[name].Exceeded(){t.Fatal("quota state was not shared across reload")}
 configureUserQuotas(nil,nil);if !q1.Exceeded(){t.Fatal("removed credential did not revoke active session")}
}
func TestCredentialRotationRevokesOldQuotaState(t *testing.T){
 name:="quota-rotation-user";first:=configureUserQuotas([][]byte{EncodeAuthCredentials(name,"old-password-123")},nil)[name]
 second:=configureUserQuotas([][]byte{EncodeAuthCredentials(name,"new-password-123")},nil)[name]
 if first==second{t.Fatal("credential rotation reused old quota state")};if !first.Exceeded(){t.Fatal("old quota state was not revoked")};if second.Exceeded(){t.Fatal("new quota state unexpectedly revoked")}
}
func TestQuotaRejectsAlreadyExhaustedUser(t *testing.T){
 name:="quota-exhausted-user";q:=configureUserQuotas([][]byte{EncodeAuthCredentials(name,"password-123456")},[]TrafficLimit{{Username:name,LimitBytes:50,UsedBytes:50}})[name]
 if !q.Exceeded(){t.Fatal("already exhausted user was not blocked")}
}
func TestQuotaReservationIsAtomicAcrossConnections(t *testing.T){
 name:="quota-concurrent-user";q:=configureUserQuotas([][]byte{EncodeAuthCredentials(name,"password-123456")},[]TrafficLimit{{Username:name,LimitBytes:100}})[name]
 var wg sync.WaitGroup;var mu sync.Mutex;var granted int64
 for i:=0;i<20;i++{wg.Add(1);go func(){defer wg.Done();n,_:=q.Reserve(20);mu.Lock();granted+=n;mu.Unlock()}()}
 wg.Wait();if granted!=100{t.Fatalf("total reserved=%d, want 100",granted)};if !q.Exceeded(){t.Fatal("quota should be exhausted")}
}
func TestUnlimitedQuotaDoesNotReserveUsage(t *testing.T){
 name:="quota-unlimited-user";q:=configureUserQuotas([][]byte{EncodeAuthCredentials(name,"password-123456")},nil)[name]
 n,tracked:=q.Reserve(500);if n!=500||tracked||q.Exceeded(){t.Fatalf("unexpected unlimited reservation: n=%d tracked=%v",n,tracked)}
}

func TestDeletedAndRecreatedUsernameStartsFreshQuota(t *testing.T) {
 name := "quota-recreate-user"
 firstAuth := [][]byte{EncodeAuthCredentials(name, "old-password-123")}
 first := configureUserQuotas(firstAuth, []TrafficLimit{{Username:name, UserID:"old-user-id", LimitBytes:100}})[name]
 if _, tracked := first.Reserve(50); !tracked { t.Fatal("expected tracked reservation") }
 configureUserQuotas(nil, nil)
 secondAuth := [][]byte{EncodeAuthCredentials(name, "new-password-123")}
 second := configureUserQuotas(secondAuth, []TrafficLimit{{Username:name, UserID:"new-user-id", LimitBytes:100}})[name]
 if second == first { t.Fatal("recreated account reused deleted user's quota state") }
 if got := second.used.Load(); got != 0 { t.Fatalf("recreated account inherited %d bytes, want 0", got) }
 if !first.Exceeded() { t.Fatal("deleted user's quota state was not revoked") }
}

func TestPasswordRotationPreservesQuotaForSameUserID(t *testing.T) {
 name := "quota-rotate-same-id"
 first := configureUserQuotas([][]byte{EncodeAuthCredentials(name, "old-password-123")}, []TrafficLimit{{Username:name, UserID:"stable-user-id", LimitBytes:100}})[name]
 if _, tracked := first.Reserve(50); !tracked { t.Fatal("expected tracked reservation") }
 second := configureUserQuotas([][]byte{EncodeAuthCredentials(name, "new-password-123")}, []TrafficLimit{{Username:name, UserID:"stable-user-id", LimitBytes:100}})[name]
 if second == first { t.Fatal("password rotation must revoke old connection state") }
 if got := second.used.Load(); got != 50 { t.Fatalf("password rotation lost used quota: %d", got) }
}
