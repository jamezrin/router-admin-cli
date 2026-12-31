package router

import (
	"strings"
	"testing"
)

func TestCheckHost(t *testing.T) {
	for _, s := range []string{"192.0.2.1", "2001:db8::1", "example.com", "nas", "xn--espaa-rta.example", "3com.com", "a-b.example", strings.Repeat("a", 63) + ".example"} {
		if err := CheckHost(s); err != nil {
			t.Error(err)
		}
	}
	for _, s := range []string{"", " ", ".", "example.com.", "-f", "a-.example", "a..b", "192.0.2", "192.0.2.256", "fe80::1%eth0", "a b", "a;b", "a|b", "a&b",
		"$(reboot)", "`reboot`", "a\nb", "a\n", "a_b", "a/b", "ñ.example", "http://example.com", strings.Repeat("a", 64), strings.Repeat("a.", 127) + "aa"} {
		if err := CheckHost(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
