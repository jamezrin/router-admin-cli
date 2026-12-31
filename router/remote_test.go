package router

import (
	"encoding/json"
	"testing"
)

func TestAddrRanges(t *testing.T) {
	for in, want := range map[string]string{
		"":                                       `[]`,
		"192.168.1.10":                           `["192.168.1.10"]`,
		"192.168.1.10-192.168.1.20, 2001:db8::1": `["192.168.1.10-192.168.1.20","2001:db8::1"]`,
		"192.168.1.10-192.168.1.10,2001:DB8::0:2": `["192.168.1.10","2001:db8::2"]`,
	} {
		l, err := ParseAddrRanges(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
		}
		if b, err := json.Marshal(l); err != nil || string(b) != want {
			t.Errorf("%q: got %s, %v, want %s", in, b, err, want)
		}
		if again := NewAddrRanges(l.List()...); again != l {
			t.Errorf("%q: got %q after a round trip", in, again)
		}
	}
	for _, in := range []string{"x", ",", "192.168.1.20-192.168.1.10", "192.168.1.1-", "192.168.1.1-2001:db8::1", "192.168.1.0/24"} {
		if l, err := ParseAddrRanges(in); err == nil {
			t.Errorf("%q: got %q, want an error", in, l)
		}
	}
}
