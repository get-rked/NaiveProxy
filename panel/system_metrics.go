package main

import (
 "bufio"
 "context"
 "net"
 "net/http"
 "io"
 "os"
 "runtime"
 "sort"
 "strconv"
 "strings"
 "sync"
 "syscall"
 "time"
)

const metricSampleInterval = 3 * time.Second
const metricHistoryWindow = 5 * time.Minute

type metricCounters struct { total uint64; idle uint64; rx uint64; tx uint64 }
type metricSample struct {
 SampledAt time.Time `json:"sampled_at"`
 CPUPercent float64 `json:"cpu_percent"`
 RXBytesPerSecond float64 `json:"rx_bytes_per_second"`
 TXBytesPerSecond float64 `json:"tx_bytes_per_second"`
 TCPConnections int `json:"tcp_connections"`
 UDPConnections int `json:"udp_connections"`
 MemoryPercent float64 `json:"memory_percent"`
 SwapPercent float64 `json:"swap_percent"`
 DiskPercent float64 `json:"disk_percent"`
}
type metricState struct {
 mu sync.Mutex
 previous metricCounters
 sampled time.Time
 initialized bool
 latest systemMetrics
 history []metricSample
 serverIP string
 serverIPChecked time.Time
}
type systemMetrics struct {
 CPUPercent float64 `json:"cpu_percent"`
 MemoryUsed uint64 `json:"memory_used"`
 MemoryTotal uint64 `json:"memory_total"`
 SwapUsed uint64 `json:"swap_used"`
 SwapTotal uint64 `json:"swap_total"`
 DiskUsed uint64 `json:"disk_used"`
 DiskTotal uint64 `json:"disk_total"`
 RXBytesPerSecond float64 `json:"rx_bytes_per_second"`
 TXBytesPerSecond float64 `json:"tx_bytes_per_second"`
 TCPConnections int `json:"tcp_connections"`
 UDPConnections int `json:"udp_connections"`
 UptimeSeconds uint64 `json:"uptime_seconds"`
 PanelMemory uint64 `json:"panel_memory"`
 PanelGoroutines int `json:"panel_goroutines"`
 ServerIP string `json:"server_ip"`
 SampledAt time.Time `json:"sampled_at"`
 History []metricSample `json:"history"`
}

func (s *server) runMetricsSampler(ctx context.Context) {
 s.sampleSystemMetrics()
 ticker:=time.NewTicker(metricSampleInterval)
 defer ticker.Stop()
 for { select { case <-ctx.Done(): return; case <-ticker.C: s.sampleSystemMetrics() } }
}

func (s *server) sampleSystemMetrics() {
 now:=time.Now().UTC()
 result:=systemMetrics{SampledAt:now,PanelGoroutines:runtime.NumGoroutine()}
 var mem runtime.MemStats;runtime.ReadMemStats(&mem);result.PanelMemory=mem.Alloc
 counters:=readMetricCounters()
 s.metrics.mu.Lock()
 if s.metrics.initialized {
  elapsed:=now.Sub(s.metrics.sampled).Seconds()
  if elapsed>0 {
   if counters.total>s.metrics.previous.total {
    total:=counters.total-s.metrics.previous.total
    idle:=counters.idle-s.metrics.previous.idle
    if idle<=total { result.CPUPercent=float64(total-idle)*100/float64(total) }
   }
   if counters.rx>=s.metrics.previous.rx { result.RXBytesPerSecond=float64(counters.rx-s.metrics.previous.rx)/elapsed }
   if counters.tx>=s.metrics.previous.tx { result.TXBytesPerSecond=float64(counters.tx-s.metrics.previous.tx)/elapsed }
  }
 }
 s.metrics.previous=counters;s.metrics.sampled=now;s.metrics.initialized=true
 s.metrics.mu.Unlock()
 readMemoryMetrics(&result)
 var fs syscall.Statfs_t
 if err:=syscall.Statfs("/",&fs);err==nil {
  result.DiskTotal=fs.Blocks*uint64(fs.Bsize)
  result.DiskUsed=(fs.Blocks-fs.Bfree)*uint64(fs.Bsize)
 }
 if data,err:=os.ReadFile("/proc/uptime");err==nil {
  fields:=strings.Fields(string(data));if len(fields)>0 { if seconds,e:=strconv.ParseFloat(fields[0],64);e==nil&&seconds>0 {result.UptimeSeconds=uint64(seconds)} }
 }
 result.TCPConnections=countProcSockets("/proc/net/tcp")+countProcSockets("/proc/net/tcp6")
 result.UDPConnections=countProcSockets("/proc/net/udp")+countProcSockets("/proc/net/udp6")
 s.metrics.mu.Lock()
 cachedIP, checkedIP := s.metrics.serverIP, s.metrics.serverIPChecked
 s.metrics.mu.Unlock()
 if checkedIP.IsZero() || now.Sub(checkedIP) >= 5*time.Minute {
  discovered := primaryServerIP()
  s.metrics.mu.Lock()
  s.metrics.serverIP, s.metrics.serverIPChecked = discovered, now
  cachedIP = discovered
  s.metrics.mu.Unlock()
 }
 result.ServerIP=cachedIP
 sample:=metricSample{SampledAt:result.SampledAt,CPUPercent:result.CPUPercent,RXBytesPerSecond:result.RXBytesPerSecond,TXBytesPerSecond:result.TXBytesPerSecond,TCPConnections:result.TCPConnections,UDPConnections:result.UDPConnections,MemoryPercent:metricPercent(result.MemoryUsed,result.MemoryTotal),SwapPercent:metricPercent(result.SwapUsed,result.SwapTotal),DiskPercent:metricPercent(result.DiskUsed,result.DiskTotal)}
 s.metrics.mu.Lock()
 s.metrics.history=trimMetricHistory(s.metrics.history,sample)
 s.metrics.latest=result
 s.metrics.mu.Unlock()
}

func trimMetricHistory(history []metricSample, sample metricSample) []metricSample {
 history=append(history,sample)
 cutoff:=sample.SampledAt.Add(-metricHistoryWindow)
 first:=0
 for first<len(history)&&history[first].SampledAt.Before(cutoff){first++}
 if first>0 { history=append([]metricSample(nil),history[first:]...) }
 return history
}

func metricPercent(used,total uint64)float64 { if total==0{return 0};return float64(used)*100/float64(total) }

func (s *server) systemMetrics(w http.ResponseWriter, r *http.Request) {
 s.metrics.mu.Lock()
 result:=s.metrics.latest
 result.History=append([]metricSample(nil),s.metrics.history...)
 s.metrics.mu.Unlock()
 if result.SampledAt.IsZero() {
  s.sampleSystemMetrics()
  s.metrics.mu.Lock();result=s.metrics.latest;result.History=append([]metricSample(nil),s.metrics.history...);s.metrics.mu.Unlock()
 }
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,http.StatusOK,result)
}

func readMetricCounters() metricCounters {
 var out metricCounters
 if f,err:=os.Open("/proc/stat");err==nil {
  scanner:=bufio.NewScanner(f)
  if scanner.Scan() { fields:=strings.Fields(scanner.Text());for i:=1;i<len(fields);i++ {v,e:=strconv.ParseUint(fields[i],10,64);if e==nil {out.total+=v;if i==4 {out.idle+=v};if i==5 {out.idle+=v}}} }
  f.Close()
 }
 if f,err:=os.Open("/proc/net/dev");err==nil {
  scanner:=bufio.NewScanner(f);for scanner.Scan(){line:=strings.TrimSpace(scanner.Text());if !strings.Contains(line,":"){continue};parts:=strings.SplitN(line,":",2);if strings.TrimSpace(parts[0])=="lo"{continue};values:=strings.Fields(parts[1]);if len(values)>=9 {rx,_:=strconv.ParseUint(values[0],10,64);tx,_:=strconv.ParseUint(values[8],10,64);out.rx+=rx;out.tx+=tx}}
  f.Close()
 }
 return out
}
func readMemoryMetrics(out *systemMetrics) {
 values:=map[string]uint64{}
 if f,err:=os.Open("/proc/meminfo");err==nil {
  scanner:=bufio.NewScanner(f);for scanner.Scan(){fields:=strings.Fields(scanner.Text());if len(fields)>=2 {v,e:=strconv.ParseUint(fields[1],10,64);if e==nil {values[strings.TrimSuffix(fields[0],":")]=v*1024}}};f.Close()
 }
 out.MemoryTotal=values["MemTotal"]
 available:=values["MemAvailable"];if available==0 {available=values["MemFree"]}
 if out.MemoryTotal>=available {out.MemoryUsed=out.MemoryTotal-available}
 out.SwapTotal=values["SwapTotal"];if out.SwapTotal>=values["SwapFree"] {out.SwapUsed=out.SwapTotal-values["SwapFree"]}
}
func countProcSockets(path string)int {
 f,err:=os.Open(path);if err!=nil{return 0};defer f.Close()
 count:=0;scanner:=bufio.NewScanner(f);first:=true
 for scanner.Scan(){if first{first=false;continue};fields:=strings.Fields(scanner.Text());if len(fields)>3&&(strings.Contains(path,"udp")||fields[3]=="01"){count++}}
 return count
}
func primaryServerIP() string {
 type lookup struct { value string }
 endpoints:=[]string{"https://api.ipify.org","https://api6.ipify.org"}
 results:=make(chan lookup,len(endpoints));client:=&http.Client{Timeout:1800*time.Millisecond}
 for _,endpoint:=range endpoints { go func(url string) {
  req,err:=http.NewRequest(http.MethodGet,url,nil);if err!=nil{results<-lookup{};return}
  resp,err:=client.Do(req);if err!=nil{results<-lookup{};return};defer resp.Body.Close()
  if resp.StatusCode!=http.StatusOK{results<-lookup{};return}
  body,err:=io.ReadAll(io.LimitReader(resp.Body,128));if err!=nil{results<-lookup{};return}
  results<-lookup{value:normalizePublicIP(strings.TrimSpace(string(body)))}
 }(endpoint)}
 public:=make([]string,0,2);for range endpoints{if result:=<-results;result.value!=""{public=append(public,result.value)}}
 if len(public)>0{return strings.Join(public,"\\n")}
 addresses,_:=net.InterfaceAddrs()
 for _,target:=range []struct{network,address string}{{"udp4","1.1.1.1:53"},{"udp6","[2606:4700:4700::1111]:53"}} {
  if ip:=routeSourceIP(target.network,target.address);ip!=nil { addresses=append(addresses,&net.IPAddr{IP:ip}) }
 }
 return formatServerIPAddresses(addresses)
}
func routeSourceIP(network,address string) net.IP {
 conn,err:=net.DialTimeout(network,address,700*time.Millisecond);if err!=nil{return nil};defer conn.Close()
 switch local:=conn.LocalAddr().(type){case *net.UDPAddr:return local.IP;case *net.TCPAddr:return local.IP};return nil
}

func normalizePublicIP(value string) string {
 ip:=net.ParseIP(strings.TrimSpace(value))
 if ip==nil||!ip.IsGlobalUnicast()||ip.IsPrivate()||ip.IsLoopback()||ip.IsUnspecified()||ip.IsMulticast()||ip.IsLinkLocalUnicast()||ip.IsLinkLocalMulticast(){return ""}
 return ip.String()
}
func formatServerIPAddresses(addresses []net.Addr) string {
 seen:=make(map[string]bool);ipv4:=make([]string,0);ipv6:=make([]string,0)
 for _,address:=range addresses {
  var ip net.IP
  switch value:=address.(type){case *net.IPNet:ip=value.IP;case *net.IPAddr:ip=value.IP;default:continue}
  if ip==nil||ip.IsLoopback()||ip.IsUnspecified()||ip.IsMulticast()||ip.IsLinkLocalUnicast()||ip.IsLinkLocalMulticast(){continue}
  normalized:=ip.String();if seen[normalized]{continue};seen[normalized]=true
  if v4:=ip.To4();v4!=nil{ipv4=append(ipv4,v4.String())}else if ip.To16()!=nil{ipv6=append(ipv6,ip.String())}
 }
 sort.Strings(ipv4);sort.Strings(ipv6);return strings.Join(append(ipv4,ipv6...),"\\n")
}
