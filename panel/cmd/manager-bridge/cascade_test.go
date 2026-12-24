package main

import (
	"reflect"
	"testing"
)

func TestCascadeRoundTrip(t *testing.T) {
	var d outboundDraft
	if err := decodeOutbound([]byte(`{"Config":{"Exits":[{"Type":"naive","Secret":"pw","UOT":2,"TFO":true}],"Rules":[],"Groups":[],"Users":{}}}`), &d); err != nil {
		t.Fatal(err)
	}
	r := d.redact()
	if r.Config.Exits[0].Secret != "" || r.merge(d) != nil || !reflect.DeepEqual(r.Config.Exits[0], d.Config.Exits[0]) {
		t.Fatal("lost cascade settings")
	}
	r.Config.Exits[0].UOT = 1
	if r.merge(d) == nil {
		t.Fatal("accepted unsupported UoT")
	}
}
