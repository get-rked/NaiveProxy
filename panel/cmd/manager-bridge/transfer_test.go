package main

import (
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestSnapshotTransferBoundary(t *testing.T){
 for _,name:=range []string{"","..","bin","config/../bin","/etc","config/"}{
  if selectableTarget(name){t.Fatalf("unsafe restore target %q",name)}
 }
 for _,name:=range []string{"config","clients","www","panel-data","logs"}{
  if !selectableTarget(name){t.Fatal(name)}
 }
 root:=t.TempDir()
 if err:=os.Chmod(root,0700);err!=nil{t.Fatal(err)}
 item,err:=createBackupArchiveForTargets(root,nil);if err!=nil{t.Fatal(err)}
 temp:=filepath.Join(root,".incoming")
 if err=os.Rename(filepath.Join(root,item.ID),temp);err!=nil{t.Fatal(err)}
 if err=os.Remove(filepath.Join(temp,"metadata.json"));err!=nil{t.Fatal(err)}
 if err=publishSnapshot(temp,root,strings.Repeat("0",32));err==nil{t.Fatal("accepted incorrect ID")}
 if err=publishSnapshot(temp,root,item.ID);err!=nil{t.Fatal(err)}
 items,err:=listBackupFiles(root)
 if err!=nil||len(items)!=1||items[0]!=item{t.Fatal("lost backup metadata",err)}
}
