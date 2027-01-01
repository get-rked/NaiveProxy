package clientconfig

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestIncrementalMatchesFullExport(t *testing.T) {
	root:=t.TempDir()
	writeFile:=func(path,s string) {
		t.Helper()
		if err:=os.WriteFile(path,[]byte(s),0600); err!=nil { t.Fatal(err) }
	}
	read:=func(path string) []byte {
		t.Helper()
		b,err:=os.ReadFile(path)
		if err!=nil { t.Fatal(err) }
		return b
	}
	plan,users,manifest:=filepath.Join(root,"plan"),filepath.Join(root,"users"),filepath.Join(root,"manifest")
	writeFile(plan,`{"server":{"domain":"proxy.example.org","listen_port":443,"http3":true}}`)
	writeFile(users,"alice\tFirstPassword1\nbob\tSecondPassword2\n")
	prev:=t.TempDir()
	if err:=os.Chmod(prev,0700); err!=nil { t.Fatal(err) }
	if err:=Render(plan,users,prev); err!=nil { t.Fatal(err) }
	hashes:=map[string]map[string]string{}
	files,err:=os.ReadDir(prev)
	if err!=nil { t.Fatal(err) }
	for _,f:=range files {
		path:=filepath.Join(prev,f.Name())
		hashes[path]=map[string]string{"sha256":fmt.Sprintf("%x",sha256.Sum256(read(path)))}
	}
	raw,_:=json.Marshal(map[string]any{"resources":hashes})
	writeFile(manifest,string(raw))
	writeFile(users,"bob\tSecondPassword2\ncarol\tThirdPassword3\n")
	writeFile(filepath.Join(prev,"shadowrocket-002-bob.png"),"corrupt")
	next,full:=t.TempDir(),t.TempDir()
	if err=RenderIncremental(plan,users,next,prev,manifest); err!=nil { t.Fatal(err) }
	if err=Render(plan,users,full); err!=nil { t.Fatal(err) }
	st1,e1:=os.Stat(filepath.Join(prev,"naive-002-bob.png"))
	st2,e2:=os.Stat(filepath.Join(next,"naive-001-bob.png"))
	if e1!=nil || e2!=nil || !os.SameFile(st1,st2) { t.Fatal("valid QR was not reused after renumbering") }
	files,err=os.ReadDir(full)
	if err!=nil { t.Fatal(err) }
	for _,f:=range files {
		data:=read(filepath.Join(next,f.Name()))
		if !bytes.Equal(data,read(filepath.Join(full,f.Name()))) { t.Fatal("incorrect export",f.Name()) }
		if filepath.Ext(f.Name())==".png" {
			if _,err:=png.Decode(bytes.NewReader(data)); err!=nil { t.Fatal(err) }
		}
	}
	writeFile(users,"alice\tReplacement1Secret\n")
	newDir:=t.TempDir()
	if err=RenderIncremental(plan,users,newDir,prev,manifest); err!=nil { t.Fatal(err) }
	if bytes.Equal(read(filepath.Join(prev,"naive-001-alice.png")),read(filepath.Join(newDir,"naive-001-alice.png"))) {
		t.Fatal("password rotation retained the old QR")
	}
}
