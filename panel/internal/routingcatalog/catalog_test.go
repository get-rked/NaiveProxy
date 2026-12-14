package routingcatalog

import (
 "sort"
 "testing"
)

func TestCatalogLookups(t *testing.T) {
 tests := []struct {
  name string
  values []string
  has func(string) bool
 }{
  {"countries", Countries(), HasCountry},
  {"geosites", GeoSites(), HasGeoSite},
  {"named GeoIP", GeoNamed(), HasGeoIPSet},
 }
 for _, tt := range tests {
  t.Run(tt.name, func(t *testing.T) {
   if len(tt.values)==0 || !sort.StringsAreSorted(tt.values) {
    t.Fatal("catalog empty or unsorted")
   }
   for i, value := range tt.values {
    if !tt.has(value) || (i>0 && tt.values[i-1]==value) {
     t.Fatalf("invalid or duplicate catalog entry: %q", value)
    }
   }
   for _, value := range []string{"", "../invalid", "not-a-valid-catalog-entry"} {
    if tt.has(value) {t.Fatalf("invalid entry accepted: %q",value)}
   }
  })
 }
 for _, code := range []string{"ru","by","de","us"} {
  if !HasCountry(code) || !HasGeoIPSet(code) {t.Fatalf("missing country: %s",code)}
 }
 for _, code := range []string{"apple","category-ads-all","telegram"} {
  if !HasGeoSite(code) {t.Fatalf("missing service: %s",code)}
 }
 if HasCountry("private") || !HasGeoIPSet("private") {
  t.Fatal("private must be a named network, not a country")
 }
}

func TestCatalogReturnsIndependentSlices(t *testing.T) {
 for _, get := range []func() []string{Countries,GeoSites,GeoNamed} {
  first := get()
  if len(first)==0 {t.Fatal("empty catalog")}
  original := first[0]
  first[0] = "modified"
  if get()[0] != original {t.Fatal("caller mutated shared catalog")}
 }
}
