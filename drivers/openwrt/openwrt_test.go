package openwrt

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func TestMain(m *testing.M) {
	wait.Sleep = wait.NoSleep
	os.Exit(m.Run())
}

var suite = drivertest.Suite{
	Driver: Driver{},
	New: func(t testing.TB) drivertest.Fake {
		f := newFakeRouter(t)
		return drivertest.Fake{
			Handler:      f,
			Kind:         kind,
			Expire:       func() { f.expired = true },
			IgnoreWrites: func() { f.ignore = true },
		}
	},
	Credentials: router.Credentials{Username: "root", Password: password},
	Identity:    router.Identity{Driver: "openwrt", Vendor: "OpenWrt"},
	Expired:     errDenied,
}

func TestDriver(t *testing.T) { drivertest.Run(t, suite) }

// open logs in to f.
func open(t *testing.T, f *fakeRouter) *router.Router {
	t.Helper()
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	r, err := Driver{}.Open(t.Context(), router.Endpoint{URL: s.URL}, router.Credentials{Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func get[T any](t *testing.T, r router.Reader[T]) T {
	t.Helper()
	v, err := router.Get(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func list[T any](t *testing.T, l router.Lister[T]) []T {
	t.Helper()
	v, err := router.List(t.Context(), l)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStatus(t *testing.T) {
	memory := 31
	equal(t, get(t, open(t, newFakeRouter(t)).System.Status), router.Status{
		Model: "QEMU Standard PC (i440FX + PIIX, 1996)", Firmware: "OpenWrt 25.12.7 r33553-be3d18fc70",
		UptimeSeconds: 100, MemoryPercent: &memory,
		Ports: []router.Port{{Name: "eth0", Up: true}, {Name: "eth1", Up: true, Rate: "1000M/Full"}},
	})
}

func TestNetwork(t *testing.T) {
	f := newFakeRouter(t)
	r := open(t, f)
	yes := true
	equal(t, list(t, r.Network.WAN), []router.WAN{
		{Name: "wan", Enabled: true, Up: &yes, Encapsulation: "dhcp", NAT: true, IP: ip("203.0.113.15")},
		{Name: "wan6", Enabled: true, Up: &yes, Encapsulation: "dhcpv6", IPv6: []netip.Addr{ip("2001:db8::15")}},
	})
	lan := router.LAN{Name: "lan", IP: ip("192.168.1.1"), Netmask: ip("255.255.255.0"), DHCP: true,
		PoolStart: ip("192.168.1.100"), PoolEnd: ip("192.168.1.249")}
	equal(t, get(t, r.Network.LAN), lan)
	f.section("dhcp", "lan")["dhcp_option"] = []any{"6,192.0.2.1,192.0.2.2", "3,192.168.1.1"}
	lan.DNS = []netip.Addr{ip("192.0.2.1"), ip("192.0.2.2")}
	equal(t, get(t, r.Network.LAN), lan)
	f.section("dhcp", "lan")["ignore"] = "1"
	equal(t, get(t, r.Network.LAN), router.LAN{Name: "lan", IP: ip("192.168.1.1"), Netmask: ip("255.255.255.0")})

	// Not the router itself, nor what is on the operator's side.
	equal(t, list(t, r.Network.Clients), []router.Client{
		{Name: "phone", MAC: "02:00:00:00:03:00", IP: ip("192.168.1.151")},
		{MAC: "52:55:c0:a8:01:02", IP: ip("192.168.1.2")},
	})
	traffic := list(t, r.Network.Traffic)
	if len(traffic) != 7 || traffic[0].Interface != "br-lan" || traffic[0].SentBytes == 0 {
		t.Errorf("got %+v", traffic)
	}
}

func TestWiFi(t *testing.T) {
	r := open(t, newFakeRouter(t))
	equal(t, list(t, r.WiFi.Radios), []router.Radio{
		{Name: "radio0", Band: router.Band24, Enabled: true, Channel: 6, Mode: "HE20", MAC: "02:00:00:00:00:00"},
		{Name: "radio1", Band: router.Band5, Enabled: true, Channel: 36, Mode: "HE80", MAC: "02:00:00:00:01:00"},
		{Name: "radio2", Band: router.Band6, Mode: "HE80"},
		{Name: "radio3", Band: router.Band24, Enabled: true, Channel: 6, Mode: "HE20", MAC: "02:00:00:00:03:00"},
	})
	equal(t, list(t, r.WiFi.Networks), []router.WiFiNetwork{
		{ID: "@wifi-iface[0]", SSID: "HomeNet", Radio: "radio0", Band: router.Band24, Enabled: true, Security: "psk2"},
		{ID: "@wifi-iface[1]", SSID: "Guest", Radio: "radio0", Band: router.Band24, Security: "none"},
		{ID: "@wifi-iface[2]", SSID: "HomeNet", Radio: "radio1", Band: router.Band5, Enabled: true, Security: "sae-mixed"},
		{ID: "@wifi-iface[3]", SSID: "HomeNet6", Radio: "radio2", Band: router.Band6, Enabled: true, Security: "sae"},
	})
	equal(t, list(t, r.WiFi.Stations), []router.Station{
		{MAC: "02:00:00:00:03:00", IP: ip("192.168.1.151"), SSID: "HomeNet", Radio: "radio0", Band: router.Band24, RateMbps: 1, RSSIDBm: -30},
	})
}

func TestManyWiFiNetworks(t *testing.T) {
	f := newFakeRouter(t)
	for range 30 {
		f.saved["wireless"] = append(f.saved["wireless"], map[string]any{".type": "wifi-iface", ".anonymous": true, "device": "radio0", "ssid": "More"})
	}
	if n := len(list(t, open(t, f).WiFi.Networks)); n != 34 {
		t.Errorf("got %d networks, want 34", n)
	}
}

func TestWithoutWiFi(t *testing.T) {
	f := newFakeRouter(t)
	delete(f.saved, "wireless")
	var devices map[string]any
	f.fixture("luci-rpc getNetworkDevices", &devices)
	for name := range devices {
		if strings.HasPrefix(name, "phy") {
			delete(devices, name)
		}
	}
	f.replace["luci-rpc getNetworkDevices"] = devices
	r := open(t, f)
	if n := len(list(t, r.WiFi.Radios)) + len(list(t, r.WiFi.Networks)) + len(list(t, r.WiFi.Stations)); n != 0 {
		t.Errorf("got %d items", n)
	}
}

func TestTested(t *testing.T) {
	for name, c := range map[string]struct {
		distribution, version string
		want                  error
	}{
		"tried":    {"OpenWrt", "25.12.1", nil},
		"older":    {"OpenWrt", "21.02.7", router.ErrUntested},
		"snapshot": {"OpenWrt", "SNAPSHOT", router.ErrUntested},
		"derived":  {"OtherWrt", "25.12.7", router.ErrUntested},
	} {
		f := newFakeRouter(t)
		f.replace["system board"] = map[string]any{"release": map[string]any{"distribution": c.distribution, "version": c.version}}
		r := open(t, f)
		_, ports := router.Editable(r.NAT.Forwards)
		_, leases := router.Editable(r.Network.Leases)
		if !errors.Is(ports, c.want) || !errors.Is(leases, c.want) {
			t.Errorf("%s: got %v and %v, want %v", name, ports, leases, c.want)
		}
	}
}

// Every name in tested must be a feature.
func TestTestedNames(t *testing.T) {
	var names []string
	for _, s := range router.Features(open(t, newFakeRouter(t))) {
		if s.Access == router.AccessReadWrite {
			names = append(names, s.Name)
		}
	}
	for series, features := range tested {
		for _, f := range features {
			if !slices.Contains(names, f) {
				t.Errorf("%s: %q is not a feature that writes", series, f)
			}
		}
	}
}

func TestMissingService(t *testing.T) {
	f := newFakeRouter(t)
	f.missing = "luci-rpc"
	if _, err := open(t, f).Network.Traffic.List(context.Background()); !errors.Is(err, router.ErrUnsupported) {
		t.Errorf("got %v", err)
	}
}

func TestSeveralLANs(t *testing.T) {
	f := newFakeRouter(t)
	network := func(name, proto, address string, mask int) any {
		return map[string]any{"interface": name, "up": true, "proto": proto,
			"ipv4-address": []any{map[string]any{"address": address, "mask": mask}}}
	}
	guest, lan := network("guest", "static", "192.168.3.1", 24), network("lan", "static", "192.168.1.1", 24)
	others := []any{
		network("loopback", "static", "127.0.0.1", 8),
		network("wan", "static", "203.0.113.15", 24),
		network("vpn", "wireguard", "10.9.0.1", 24),
		map[string]any{"interface": "iot", "proto": "static"}, // down
	}
	f.saved["dhcp"] = append(f.saved["dhcp"], options{".type": "dhcp", ".name": "guest", "interface": "guest", "start": "10", "limit": "5"})
	wantGuest := router.LAN{Name: "guest", IP: ip("192.168.3.1"), Netmask: ip("255.255.255.0"), DHCP: true,
		PoolStart: ip("192.168.3.10"), PoolEnd: ip("192.168.3.14")}
	want := router.LAN{Name: "lan", IP: ip("192.168.1.1"), Netmask: ip("255.255.255.0"), DHCP: true,
		PoolStart: ip("192.168.1.100"), PoolEnd: ip("192.168.1.249"), Others: []router.LAN{wantGuest}}
	r := open(t, f)
	answer := func(ifaces ...any) {
		f.replace["network.interface dump"] = map[string]any{"interface": append(ifaces, others...)}
	}
	answer(guest, lan)
	equal(t, get(t, r.Network.LAN), want)
	answer(guest) // the user chose other names
	equal(t, get(t, r.Network.LAN), wantGuest)
	answer()
	if _, err := r.Network.LAN.Get(t.Context()); err == nil {
		t.Error("no error without local networks")
	}
}
