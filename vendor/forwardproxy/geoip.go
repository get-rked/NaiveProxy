package forwardproxy

import (
	"net"
	"os"
	"strings"

	"github.com/oschwald/maxminddb-golang"
)

type geoIPInfo struct {
	CountryCode string `json:"country_code,omitempty"`
	Country string `json:"country,omitempty"`
	Region string `json:"region,omitempty"`
	City string `json:"city,omitempty"`
	ASN uint `json:"asn,omitempty"`
	ASOrganization string `json:"as_organization,omitempty"`
}

type geoIPResolver struct {
	city *maxminddb.Reader
	asn *maxminddb.Reader
}

type cityRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	RegisteredCountry struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"registered_country"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
}

type asnRecord struct {
	Number uint   `maxminddb:"autonomous_system_number"`
	Org    string `maxminddb:"autonomous_system_organization"`
}

func openGeoIPResolver(cityPath, asnPath string) (*geoIPResolver, error) {
	resolver := &geoIPResolver{}
	if cityPath != "" {
		if info, err := os.Lstat(cityPath); err == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm()&0022 == 0 {
			reader, err := maxminddb.Open(cityPath)
			if err != nil { return nil, err }
			resolver.city = reader
		} else if err != nil && !os.IsNotExist(err) { return nil, err
		} else if err == nil { return nil, os.ErrPermission }
	}
	if asnPath != "" {
		if info, err := os.Lstat(asnPath); err == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm()&0022 == 0 {
			reader, err := maxminddb.Open(asnPath)
			if err != nil {
				if resolver.city != nil { _ = resolver.city.Close() }
				return nil, err
			}
			resolver.asn = reader
		} else if err != nil && !os.IsNotExist(err) {
			if resolver.city != nil { _ = resolver.city.Close() }
			return nil, err
		} else if err == nil {
			if resolver.city != nil { _ = resolver.city.Close() }
			return nil, os.ErrPermission
		}
	}
	return resolver, nil
}

func (g *geoIPResolver) close() error {
	if g == nil { return nil }
	var first error
	if g.city != nil { if err := g.city.Close(); err != nil && first == nil { first = err } }
	if g.asn != nil { if err := g.asn.Close(); err != nil && first == nil { first = err } }
	return first
}

func (g *geoIPResolver) lookup(value string) geoIPInfo {
	var result geoIPInfo
	if g == nil { return result }
	ip := net.ParseIP(strings.TrimSpace(value))
	if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() { return result }
	if g.city != nil {
		var record cityRecord
		if err := g.city.Lookup(ip, &record); err == nil {
			result.CountryCode = record.Country.ISOCode
			if result.CountryCode == "" { result.CountryCode = record.RegisteredCountry.ISOCode }
			result.Country = record.Country.Names["ru"]
			if result.Country == "" { result.Country = record.Country.Names["en"] }
			if result.Country == "" { result.Country = record.RegisteredCountry.Names["en"] }
			if len(record.Subdivisions) > 0 {
				result.Region = record.Subdivisions[0].Names["ru"]
				if result.Region == "" { result.Region = record.Subdivisions[0].Names["en"] }
			}
			result.City = record.City.Names["ru"]
			if result.City == "" { result.City = record.City.Names["en"] }
		}
	}
	if g.asn != nil {
		var record asnRecord
		if err := g.asn.Lookup(ip, &record); err == nil {
			result.ASN = record.Number
			result.ASOrganization = record.Org
		}
	}
	return result
}
