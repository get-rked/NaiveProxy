package main

import (
 "encoding/json"
 "testing"
 "time"
)

func TestAccountUsageReadsCanonicalAndLegacyFieldNames(t *testing.T) {
 timestamp:=time.Date(2026,12,9,16,20,15,0,time.UTC)
 cases:=[]string{
  `{"used_bytes":38600000,"uploaded_bytes":1200,"downloaded_bytes":38598800,"active_sessions":1,"active_devices":2,"active_device_details":[{"remote_ip":"203.0.113.8","user_agent":"ExampleClient/1.0","first_seen":"2026-12-09T16:20:15Z","last_seen":"2026-12-09T16:20:15Z"}],"last_seen":"2026-12-09T16:20:15Z","last_remote_ip":"203.0.113.8","last_user_agent":"ExampleClient/1.0"}`,
  `{"UsedBytes":38600000,"UploadedBytes":1200,"DownloadedBytes":38598800,"ActiveSessions":1,"ActiveDevices":2,"ActiveDeviceDetails":[{"RemoteIP":"203.0.113.8","UserAgent":"ExampleClient/1.0","FirstSeen":"2026-12-09T16:20:15Z","LastSeen":"2026-12-09T16:20:15Z"}],"LastSeen":"2026-12-09T16:20:15Z","LastRemoteIP":"203.0.113.8","LastUserAgent":"ExampleClient/1.0"}`,
 }
 for _,raw:=range cases {
  var got accountUsage
  if err:=json.Unmarshal([]byte(raw),&got);err!=nil{t.Fatal(err)}
  if got.UsedBytes!=38600000||got.UploadedBytes!=1200||got.DownloadedBytes!=38598800||got.ActiveSessions!=1||got.ActiveDevices!=2||len(got.ActiveDeviceDetails)!=1||got.ActiveDeviceDetails[0].RemoteIP!="203.0.113.8"||got.LastRemoteIP!="203.0.113.8"||got.LastUserAgent!="ExampleClient/1.0"||!got.LastSeen.Equal(timestamp){t.Fatalf("metadata not restored: %+v",got)}
 }
}
