package main

import "testing"

func TestActivityDelta(t *testing.T) {
	a, b := panelUser{Username: "alice"}, panelUser{Username: "bob"}
	first, prev := diffActivity(nil, []panelUser{a, b})
	if !first.Full || len(first.Users) != 2 {
		t.Fatal(first)
	}
	same, prev := diffActivity(prev, []panelUser{a, b})
	if same.Full || len(same.Users)+len(same.Removed) != 0 {
		t.Fatal(same)
	}
	a.UsedBytes = 10
	d, _ := diffActivity(prev, []panelUser{a})
	if d.Full || len(d.Users) != 1 || d.Users[0].UsedBytes != 10 || len(d.Removed) != 1 || d.Removed[0] != "bob" {
		t.Fatal(d)
	}
}
