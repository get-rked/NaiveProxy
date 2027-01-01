package forwardproxy

import (
	"net"
	"context"
	"testing"
	"time"
)

func TestCooldownAndExplanation(t *testing.T) {
	m := routeManager{handler: &Handler{}}
	table, err := m.compile([]byte(`{"Default":"direct","Rules":[{"Match":"domain:example.org","Target":"block"}]}`))
	if err != nil { t.Fatal(err) }
	target, rule := table.decision("", "sub.example.org", net.ParseIP("1.1.1.1"))
	if target != "block" || rule != 1 { t.Fatal(target, rule) }
	table.exits["other"] = &routeExit{}
	names := []string{"direct","other"}
	h := &table.exits["direct"].health
	now := time.Now()
	h.record(now,false,0)
	h.record(now,false,0)
	if table.availableFirst(names,now)[0]!="other" || names[0]!="direct" { t.Fatal("bad order") }
	if table.availableFirst(names,now.Add(time.Minute))[0]!="direct" { t.Fatal("cooldown stuck") }
	h.record(now,true,40)
	h.record(now,true,80)
	if until, avg := h.read(); until != 0 || avg != 50 { t.Fatal(until,avg) }
}

func TestNoMonitorBeforeProvision(t *testing.T) {
	m := routeManager{handler: &Handler{}}
	table, err := m.compile([]byte(`{"Default":"direct","Groups":[{"Name":"pool","Mode":"failover","Members":["direct"]}]}`))
	if err != nil { t.Fatal(err) }
	ctx,cancel:=context.WithTimeout(context.Background(),time.Second)
	defer cancel()
	table.monitor(ctx)
	if ctx.Err()!=nil || table.exits["direct"].testing.Load() || table.exits["direct"].status.Load()!=nil { t.Fatal("uninitialized handler started probing") }
}
