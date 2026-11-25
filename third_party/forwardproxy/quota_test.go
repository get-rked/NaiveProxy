package forwardproxy
import "testing"
func TestUserQuotaSharedAcrossReloadAndRevocation(t *testing.T){
 name:="quota-test-user-unique";auth:=[][]byte{EncodeAuthCredentials(name,"correct-password-one")}
 first:=configureUserQuotas(auth,[]TrafficLimit{{Username:name,LimitBytes:100,UsedBytes:10}});q1:=first[name]
 if q1==nil{t.Fatal("quota state missing")};if q1.Add(89){t.Fatal("quota reached too early")};if !q1.Add(1){t.Fatal("quota should be exhausted")}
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
