package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"
)

// Caller owns mu. Completed jobs are a bounded history, not a rate limit.
func (r *operationRegistry) makeRoom() {
	if len(r.jobs)<128 { return }
	var oldest string
	for id,j:=range r.jobs {
		if j.Status!="succeeded" && j.Status!="failed" { continue }
		if oldest=="" || j.Created.Before(r.jobs[oldest].Created) { oldest=id }
	}
	if oldest!="" { delete(r.jobs,oldest) }
}

type progressSink struct {
	reg *operationRegistry
	id string
	line []byte
}

func (b bridge) progressWriter(id string) io.Writer {
	return io.MultiWriter(os.Stderr,&progressSink{reg:b.operations,id:id})
}

// Never forward arbitrary manager diagnostics (including paths or secrets)
// to the web API. Only known progress tokens may leave the journal.
func (s *progressSink) Write(data []byte) (int,error) {
	for _,c:=range data {
		if c!='\n' {
			if len(s.line)<80 { s.line=append(s.line,c) }
			continue
		}
		value,ok:=strings.CutPrefix(string(s.line),"NP_PHASE=")
		s.line=s.line[:0]
		if !ok { continue }
		switch value {
		case "validate","prepare","export","reload","restart","check","apply","firewall","rollback":
			s.reg.mu.Lock()
			if j,ok:=s.reg.jobs[s.id];ok && j.Status=="running" {
				j.Phase=value
				s.reg.jobs[s.id]=j
			}
			s.reg.mu.Unlock()
		}
	}
	return len(data),nil
}

func (b bridge) mayInterrupt(encoded []byte) bool {
	var req request
	var next connectionChangePayload
	if json.Unmarshal(encoded,&req)!=nil || req.Operation!="connection.update" ||
		json.Unmarshal(req.Payload,&next)!=nil { return true }
	current,err:=b.readSnapshot()
	if err!=nil { return true }
	server:=current.Server
	return next.Domain!=server.Domain ||
		next.ListenPort!=nil && *next.ListenPort!=server.ListenPort ||
		next.HTTP3!=nil && *next.HTTP3!=server.HTTP3 ||
		next.UOT!=nil && *next.UOT!=server.UOT
}
