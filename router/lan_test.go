package router

import (
	"net/netip"
	"testing"
)

func TestMoveLAN(t *testing.T) {
	a := netip.MustParseAddr
	l := LAN{IP: a("192.168.1.1"), Netmask: a("255.255.255.0"), DHCP: true, PoolStart: a("192.168.1.33"), PoolEnd: a("192.168.1.133")}
	if got := l.Prefix().String(); got != "192.168.1.1/24" {
		t.Errorf("got %s", got)
	}
	moved := l
	if err := moved.Move(netip.MustParsePrefix("10.1.0.254/16")); err != nil {
		t.Fatal(err)
	}
	if moved.IP != a("10.1.0.254") || moved.Netmask != a("255.255.0.0") || moved.PoolStart != a("10.1.0.33") || moved.PoolEnd != a("10.1.0.133") {
		t.Errorf("got %+v", moved)
	}
	for _, to := range []string{"10.1.0.1/25", "fd00::1/64"} { // 133 needs more than 7 bits
		moved = l
		if err := moved.Move(netip.MustParsePrefix(to)); err == nil {
			t.Errorf("moved to %s: %+v", to, moved)
		}
	}
	off := LAN{IP: l.IP, Netmask: l.Netmask}
	if err := off.Move(netip.MustParsePrefix("10.1.0.1/30")); err != nil || off.PoolStart.IsValid() {
		t.Errorf("got %+v, %v without a pool", off, err)
	}
}

func TestLocate(t *testing.T) {
	clients := []Client{{MAC: "02:00:00:00:00:01"}, {MAC: "02:00:00:00:00:02"}}
	Locate(clients, []Station{
		{MAC: "02:00:00:00:00:02", Band: Band24, RateMbps: 72},
		{MAC: "02:00:00:00:00:02", Band: Band5, RateMbps: 433},
	})
	if clients[0].Connection != Wired || clients[0].Band != "" || clients[1].Connection != OnWiFi || clients[1].Band != Band5 {
		t.Errorf("got %+v", clients)
	}
}
