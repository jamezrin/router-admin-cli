package cli

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

type fakeAliases struct{ items []router.LANAlias }

func (f *fakeAliases) List(context.Context) ([]router.LANAlias, error) { return f.items, nil }

func (*fakeAliases) Check(context.Context, router.Edit[router.LANAlias]) error { return nil }

func (f *fakeAliases) Apply(_ context.Context, e router.Edit[router.LANAlias]) error {
	f.items = slices.DeleteFunc(slices.Clone(f.items), func(a router.LANAlias) bool { return e.Before != nil && a == *e.Before })
	if e.After != nil {
		f.items = append(f.items, *e.After)
	}
	return nil
}

type fakeRename struct{ in []router.ClientName }

func (*fakeRename) Check(context.Context, router.ClientName) error { return nil }

func (f *fakeRename) Run(_ context.Context, in router.ClientName, _ func(router.None)) error {
	f.in = append(f.in, in)
	return nil
}

// lanDriver adds LAN features to the fake driver.
type lanDriver struct {
	*fakeDriver
	lan     fakeSetting[router.LAN]
	ipv6    fakeSetting[router.LANIPv6]
	aliases fakeAliases
	rename  fakeRename
}

func (d *lanDriver) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	r, err := d.fakeDriver.Open(ctx, e, c)
	r.Network.LAN, r.Network.LANIPv6 = &d.lan, &d.ipv6
	r.Network.LANAliases, r.Network.RenameClient = &d.aliases, &d.rename
	r.WiFi.Stations = router.ListerFunc[router.Station](func(context.Context) ([]router.Station, error) {
		return []router.Station{{MAC: "02:00:00:00:00:01", Band: router.Band5}}, nil
	})
	return r, err
}

func withLAN() *lanDriver {
	a := netip.MustParseAddr
	d := &lanDriver{fakeDriver: &fakeDriver{}}
	d.lan.value = router.LAN{IP: a("192.168.1.1"), Netmask: a("255.255.255.0"), DHCP: true, PoolStart: a("192.168.1.33"), PoolEnd: a("192.168.1.133"),
		LeaseTime: router.Duration(defaultLease), DNSMode: router.DNSManual, DNS: []netip.Addr{a("192.168.1.53")}}
	return d
}

func TestLANChanges(t *testing.T) {
	for args, want := range map[string]string{
		"set --ip 10.0.0.1/24":                          "router 10.0.0.1/24, DHCP on 10.0.0.33 - 10.0.0.133, leases of 12h0m0s, DNS 192.168.1.53",
		"set --ip 192.168.1.2":                          "router 192.168.1.2/24, DHCP on 192.168.1.33 - 192.168.1.133, leases of 12h0m0s, DNS 192.168.1.53",
		"set --ip 10.0.0.1/28 --pool 10.0.0.2-10.0.0.9": "router 10.0.0.1/28, DHCP on 10.0.0.2 - 10.0.0.9, leases of 12h0m0s, DNS 192.168.1.53",
		"set --lease-time 1h --dns isp":                 "router 192.168.1.1/24, DHCP on 192.168.1.33 - 192.168.1.133, leases of 1h0m0s, DNS of the internet provider",
		"set --dns 1.1.1.1,1.0.0.1":                     "router 192.168.1.1/24, DHCP on 192.168.1.33 - 192.168.1.133, leases of 12h0m0s, DNS 1.1.1.1, 1.0.0.1",
		"dhcp off":                                      "router 192.168.1.1/24, DHCP off",
		"dhcp relay 192.168.1.5":                        "router 192.168.1.1/24, DHCP relayed to 192.168.1.5",
	} {
		d := withLAN()
		out, err := runWith(t, d, append(append([]string{"lan"}, strings.Fields(args)...), "--yes")...)
		if err != nil || !strings.Contains(out, "+ "+want+"\n") || d.lan.writes != 1 {
			t.Errorf("%s: got %s, %v after %d writes, want %q", args, out, err, d.lan.writes, want)
		}
	}
}

func TestTurnOnDHCP(t *testing.T) {
	d := withLAN()
	was := d.lan.value
	d.lan.value = router.LAN{IP: was.IP, Netmask: was.Netmask}
	if _, err := runWith(t, d, "lan", "dhcp", "on", "--yes"); err == nil || !strings.Contains(err.Error(), "--pool") {
		t.Errorf("got %v without a range", err)
	}
	if out, err := runWith(t, d, "lan", "dhcp", "on", "--pool", "192.168.1.33-192.168.1.133", "--yes"); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	was.DNSMode, was.DNS = router.DNSRouter, nil
	if got, want := describeLAN(d.lan.value), describeLAN(was); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestLANMistakes(t *testing.T) {
	for args, want := range map[string]string{
		"lan set --yes":                                     "at least one",
		"lan set --pool 192.168.1.4 --yes":                  "--pool:",
		"lan set --dns google --yes":                        "--dns:",
		"lan set --ip home --yes":                           "--ip:",
		"lan set --ip 10.0.0.1/28 --yes":                    "does not fit",
		"lan dhcp relay server --yes":                       "not an IP address",
		"lan aliases add --ip fast --yes":                   "--ip:",
		"lan ipv6 set --pool x --yes":                       "--pool: \"x\"",
		"lan ipv6 set --dhcp maybe --yes":                   "on or off",
		"lan ipv6 set --prefix 2001:db8::1 --yes":           "--prefix:",
		"lan ipv6 set --router-lifetime long --yes":         "not a duration",
		"clients rename printer printer --yes":              "not a MAC address",
		"clients rename 02:00:00:00:00:01 printer":          "--yes",
		"lan ipv6 set --addresses many --hop-limit 3 --yes": "stateless",
	} {
		d := withLAN()
		_, err := runWith(t, d, strings.Fields(args)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", args, err, want)
		}
		if d.lan.writes+d.ipv6.writes+len(d.aliases.items)+len(d.rename.in) != 0 {
			t.Errorf("%s: wrote something", args)
		}
	}
}

func TestLANAliases(t *testing.T) {
	d := withLAN()
	for _, args := range []string{"add --ip 192.168.2.1", "edit 192.168.2.1 --ip 10.0.0.1/16", "disable 10.0.0.1/16"} {
		if out, err := runWith(t, d, append([]string{"lan", "aliases"}, strings.Fields(args+" --yes")...)...); err != nil {
			t.Fatalf("%s: %s, %v", args, out, err)
		}
	}
	if want := []router.LANAlias{{Address: netip.MustParsePrefix("10.0.0.1/16")}}; !slices.Equal(d.aliases.items, want) {
		t.Errorf("got %+v", d.aliases.items)
	}
	if out, err := runWith(t, d, "lan", "aliases", "rm", "10.0.0.1", "--yes"); err != nil || len(d.aliases.items) != 0 {
		t.Errorf("got %s, %v", out, err)
	}
}

func TestLANIPv6(t *testing.T) {
	d := withLAN()
	for _, args := range []string{
		"on", "set --prefix 2001:db8:1::/64 --interface-id ::1 --valid-lifetime 3h",
		"set --dns 2001:db8::53 --addresses stateful --pool ::10-::20 --mtu 1400 --dhcp on --unique-local fd00::1",
	} {
		if out, err := runWith(t, d, append([]string{"lan", "ipv6"}, strings.Fields(args+" --yes")...)...); err != nil {
			t.Fatalf("%s: %s, %v", args, out, err)
		}
	}
	out, err := runWith(t, d, "lan", "ipv6")
	for _, want := range []string{"2001:db8:1::/64, preferred for 1h0m0s, valid for 3h0m0s", "::10 - ::20", "given by DHCPv6", "2001:db8::53", "1400", "fd00::1"} {
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("got %s, %v, want %q", out, err, want)
		}
	}
	if _, err := runWith(t, d, "lan", "ipv6", "set", "--prefix", "isp", "--interface-id", "auto", "--mtu", "isp", "--yes"); err != nil {
		t.Fatal(err)
	}
	if v := d.ipv6.value; v.StaticPrefix.IsValid() || v.ValidLifetime != 0 || v.InterfaceID.IsValid() || v.Advertisements.MTU != 0 {
		t.Errorf("got %+v", v)
	}
}

func TestClientConnectionAndRename(t *testing.T) {
	d := withLAN()
	if out, err := runWith(t, d, "clients"); err != nil || !strings.Contains(out, "02:00:00:00:00:01  wifi 5GHz\n") {
		t.Errorf("got %s, %v", out, err)
	}
	if out, err := runWith(t, d, "clients", "rename", "02-00-00-00-00-01", "Living room", "--yes"); err != nil {
		t.Errorf("got %s, %v", out, err)
	}
	if want := []router.ClientName{{MAC: "02:00:00:00:00:01", Name: "Living room"}}; !slices.Equal(d.rename.in, want) {
		t.Errorf("got %+v", d.rename.in)
	}
}

func TestSeveralLANs(t *testing.T) {
	a := netip.MustParseAddr
	guest := router.LAN{Name: "guest", IP: a("192.168.3.1"), Netmask: a("255.255.255.0")}
	home := router.LAN{Name: "lan", IP: a("192.168.1.1"), Netmask: a("255.255.255.0"), Others: []router.LAN{guest}}
	rows := lanTable(home)
	if n := len(lanTable(guest)); len(rows) != 2*n+1 || rows[n+1][1] != "guest" {
		t.Errorf("got %v", rows)
	}
	if rows := lanTable(router.LAN{IP: guest.IP}); rows[0][0] != "Router IP" {
		t.Errorf("got %v without a name", rows)
	}
}
