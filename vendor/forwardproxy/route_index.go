package forwardproxy

import (
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync/atomic"
 "time"
)

// Positions are one-based. Personal routes ignore all but explicit blocks.
type ruleRank struct{ first, deny int }

func (r ruleRank) add(pos int, deny bool) ruleRank {
	if r.first == 0 {
		r.first = pos
	}
	if deny && r.deny == 0 {
		r.deny = pos
	}
	return r
}

func (r ruleRank) earlier(best int, forced bool) int {
	i := r.first
	if forced {
		i = r.deny
	}
	if i > 0 && i < best {
		return i
	}
	return best
}

type prefixNode struct {
	next [2]*prefixNode
	rank ruleRank
}

func addressBit(raw []byte, i int) byte {
	return (raw[i/8] >> (7 - i%8)) & 1
}

type countryEntry struct {
	address netip.Addr
	code    string
}

type routeIndex struct {
	domains, countries map[string]ruleRank
	v4, v6             *prefixNode
	firstGeo           int
	cache              [256]atomic.Pointer[countryEntry]
}

func (t *routeTable) buildIndex() {
	x := &t.index
	x.domains = make(map[string]ruleRank)
	x.countries = make(map[string]ruleRank)
	for i, r := range t.cfg.Rules {
		if r.Disabled {
			continue
		}
		if r.Window!=""{t.timed=append(t.timed,i);continue}
  kind, v, _ := strings.Cut(r.Match, ":")
		pos, deny := i+1, r.Target == "block"
		switch kind {
		case "domain":
			x.domains[v] = x.domains[v].add(pos, deny)
		case "service":
			for _, host := range services[v] {
				x.domains[host] = x.domains[host].add(pos, deny)
			}
		case "geo":
			if x.firstGeo == 0 {
				x.firstGeo = pos
			}
			x.countries[v] = x.countries[v].add(pos, deny)
		case "cidr":
			root := &x.v6
			if r.prefix.Addr().Is4() {
				root = &x.v4
			}
			raw := r.prefix.Addr().AsSlice()
			for j := 0; j < r.prefix.Bits(); j++ {
				if *root == nil {
					*root = new(prefixNode)
				}
				root = &(*root).next[addressBit(raw, j)]
			}
			if *root == nil {
				*root = new(prefixNode)
			}
			(*root).rank = (*root).rank.add(pos, deny)
		}
	}
	for _, g := range t.groups {
		if g.Mode == "urltest" {
			t.rankGroup(g)
		}
	}
}

func (t *routeTable) geoCode(addr netip.Addr, ip net.IP) string {
	if !addr.IsValid() || t.country == nil {
		return ""
	}
	raw := addr.As16()
	slot := &t.index.cache[raw[0]^raw[7]^raw[12]^raw[14]^raw[15]]
	if hit := slot.Load(); hit != nil && hit.address == addr {
		return hit.code
	}
	var record struct {
		Country struct {
			Code string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
	}
	if t.country.Lookup(ip, &record) != nil || record.Country.Code == "" {
		return ""
	}
	code := strings.ToLower(record.Country.Code)
	slot.Store(&countryEntry{addr, code})
	return code
}

func (t *routeTable) choose(user, host string, ip net.IP) string {
	target, rank := t.decision(user, host, ip)
 if rank>0&&rank<=len(t.hits){t.hits[rank-1].Add(1)}
	return target
}

func (t *routeTable) decision(user, host string, ip net.IP) (string, int) {
	originalHost:=host
 x := &t.index
	target := t.cfg.Users[user]
	forced := target != ""
	if !forced {
		target = t.cfg.Default
	}
	best := len(t.cfg.Rules) + 1
	if len(x.domains) > 0 {
		host = canonicalACLHost(host)
		for {
			best = x.domains[host].earlier(best, forced)
			_, rest, more := strings.Cut(host, ".")
			if !more {
				break
			}
			host = rest
		}
	}
	addr, _ := netip.AddrFromSlice(ip)
	addr = addr.Unmap()
	node := x.v6
	if addr.Is4() {
		node = x.v4
	}
	if node != nil && addr.IsValid() {
		raw := addr.AsSlice()
		for i := 0; node != nil; i++ {
			best = node.rank.earlier(best, forced)
			if i == len(raw)*8 {
				break
			}
			node = node.next[addressBit(raw, i)]
		}
	}
	if len(t.timed)>0{
  now:=time.Now().UTC()
  minute:=now.Hour()*60+now.Minute()
  name:=canonicalACLHost(originalHost)
  for _,idx:=range t.timed{
   if idx+1>=best{break}
   r:=t.cfg.Rules[idx]
   if forced&&r.Target!="block"||!r.inWindow(minute){continue}
   kind,val,_:=strings.Cut(r.Match,":")
   matched:=false
   switch kind{
   case "domain":matched=name==val||strings.HasSuffix(name,"."+val)
   case "service":for _,v:=range services[val]{if name==v||strings.HasSuffix(name,"."+v){matched=true;break}}
   case "cidr":matched=r.prefix.Contains(addr)
   case "geo":code:=t.geoCode(addr,ip);if code==""{if x.firstGeo==0||x.firstGeo>idx+1{return "block",-1};break};matched=code==val
   }
   if matched{best=idx+1;break}
  }
 }
 if x.firstGeo != 0 && x.firstGeo < best {
		code := t.geoCode(addr, ip)
		if code == "" {
			return "block", -1
		}
		best = x.countries[code].earlier(best, forced)
	}
	if best <= len(t.cfg.Rules) {
		return t.cfg.Rules[best-1].Target, best
	}
	return target, 0
}

// Publish immutable orderings. A request never sorts a latency group.
func (t *routeTable) rankGroup(g *groupState) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	order := append([]string(nil), g.Members...)
	cost := make(map[string]int64, len(order))
	for _, name := range order {
		cost[name] = 1 << 62
		if s := t.exits[name].status.Load(); s != nil && s.Online {
			cost[name] = s.Latency
			if _, avg := t.exits[name].health.read(); avg > 0 { cost[name] = avg }
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return cost[order[i]] < cost[order[j]] })
	g.order.Store(&order)
	return order
}

func(r routeRule)inWindow(minute int)bool{
 if r.start<r.end{return minute>=r.start&&minute<r.end}
 return minute>=r.start||minute<r.end
}
