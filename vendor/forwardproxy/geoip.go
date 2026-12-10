package forwardproxy

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	geoIPCacheTTL = 24 * time.Hour
	geoIPErrorCacheTTL = 10 * time.Minute
	geoIPCacheMaxEntries = 4096
)

type geoIPInfo struct {
	CountryCode string `json:"country_code,omitempty"`
	Country string `json:"country,omitempty"`
	Region string `json:"region,omitempty"`
	City string `json:"city,omitempty"`
	ASN uint `json:"asn,omitempty"`
	ASOrganization string `json:"as_organization,omitempty"`
}

type geoIPCacheEntry struct {
	info geoIPInfo
	expiresAt time.Time
}

type geoIPResolver struct {
	client *http.Client
	mu sync.Mutex
	cache map[string]geoIPCacheEntry
	inFlight map[string]chan struct{}
}

type ipWhoResponse struct {
	Success bool `json:"success"`
	Message string `json:"message"`
	CountryCode string `json:"country_code"`
	Country string `json:"country"`
	Region string `json:"region"`
	City string `json:"city"`
	Connection struct {
		ASN string `json:"asn"`
		Org string `json:"org"`
		ISP string `json:"isp"`
	} `json:"connection"`
}

func openGeoIPResolver() (*geoIPResolver, error) {
	return &geoIPResolver{
		client: &http.Client{Timeout: 2 * time.Second},
		cache: make(map[string]geoIPCacheEntry),
		inFlight: make(map[string]chan struct{}),
	}, nil
}

func (g *geoIPResolver) close() error { return nil }

func (g *geoIPResolver) lookup(value string) geoIPInfo {
	if g == nil { return geoIPInfo{} }
	ip := net.ParseIP(strings.TrimSpace(value))
	if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return geoIPInfo{}
	}
	key := ip.String()
	now := time.Now()
	for {
		g.mu.Lock()
		if entry, ok := g.cache[key]; ok && now.Before(entry.expiresAt) {
			g.mu.Unlock()
			return entry.info
		}
		if pending, ok := g.inFlight[key]; ok {
			g.mu.Unlock()
			<-pending
			now = time.Now()
			continue
		}
		pending := make(chan struct{})
		g.inFlight[key] = pending
		g.mu.Unlock()

		info, ok := g.fetch(key)
		ttl := geoIPErrorCacheTTL
		if ok { ttl = geoIPCacheTTL }
		g.mu.Lock()
		if len(g.cache) >= geoIPCacheMaxEntries {
			for cacheKey, entry := range g.cache {
				if now.After(entry.expiresAt) { delete(g.cache, cacheKey) }
			}
			if len(g.cache) >= geoIPCacheMaxEntries {
				for cacheKey := range g.cache { delete(g.cache, cacheKey); break }
			}
		}
		g.cache[key] = geoIPCacheEntry{info: info, expiresAt: now.Add(ttl)}
		delete(g.inFlight, key)
		close(pending)
		g.mu.Unlock()
		return info
	}
}

func (g *geoIPResolver) fetch(ip string) (geoIPInfo, bool) {
	// ipwho.is provides city, region, country and ASN. Use ip-api as a
	// fallback so temporary provider failures do not leave device metadata empty.
	if info, ok := g.fetchIPWho(ip); ok && geoIPInfoHasData(info) { return info, true }
	return g.fetchIPAPI(ip)
}

func geoIPInfoHasData(info geoIPInfo) bool {
	return info.Country != "" || info.Region != "" || info.City != "" || info.ASN != 0 || info.ASOrganization != ""
}

func (g *geoIPResolver) fetchIPWho(ip string) (geoIPInfo, bool) {
	var result geoIPInfo
	request, err := http.NewRequest(http.MethodGet, "https://ipwho.is/"+ip, nil)
	if err != nil { return result, false }
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "NaiveProxy-GeoIP/1.0")
	response, err := g.client.Do(request)
	if err != nil { return result, false }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK { return result, false }
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil { return result, false }
	var data ipWhoResponse
	if err := json.Unmarshal(body, &data); err != nil || !data.Success { return result, false }
	result.CountryCode = data.CountryCode
	result.Country = data.Country
	result.Region = data.Region
	result.City = data.City
	asn := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(data.Connection.ASN), "AS"))
	if asn != "" {
		if number, err := strconv.ParseUint(asn, 10, 32); err == nil { result.ASN = uint(number) }
	}
	result.ASOrganization = strings.TrimSpace(data.Connection.Org)
	if result.ASOrganization == "" { result.ASOrganization = strings.TrimSpace(data.Connection.ISP) }
	return result, geoIPInfoHasData(result)
}

func (g *geoIPResolver) fetchIPAPI(ip string) (geoIPInfo, bool) {
	var result geoIPInfo
	request, err := http.NewRequest(http.MethodGet, "https://ip-api.com/json/"+ip+"?fields=status,message,country,countryCode,regionName,city,as,isp,org", nil)
	if err != nil { return result, false }
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "NaiveProxy-GeoIP/1.0")
	response, err := g.client.Do(request)
	if err != nil { return result, false }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK { return result, false }
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil { return result, false }
	var data struct {
		Status string `json:"status"`
		CountryCode string `json:"countryCode"`
		Country string `json:"country"`
		Region string `json:"regionName"`
		City string `json:"city"`
		AS string `json:"as"`
		ISP string `json:"isp"`
		Org string `json:"org"`
	}
	if err := json.Unmarshal(body, &data); err != nil || data.Status != "success" { return result, false }
	result.CountryCode, result.Country = data.CountryCode, data.Country
	result.Region, result.City = data.Region, data.City
	asParts := strings.Fields(data.AS)
	if len(asParts) > 0 {
		asn := strings.TrimPrefix(strings.TrimSpace(asParts[0]), "AS")
		if number, err := strconv.ParseUint(asn, 10, 32); err == nil { result.ASN = uint(number) }
	}
	result.ASOrganization = strings.TrimSpace(data.Org)
	if result.ASOrganization == "" { result.ASOrganization = strings.TrimSpace(data.ISP) }
	return result, geoIPInfoHasData(result)
}
