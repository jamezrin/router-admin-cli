package mitrastar

import (
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var savedLAN = router.LAN{
	IP: ip("192.168.1.1"), Netmask: ip("255.255.255.0"), DHCP: true,
	PoolStart: ip("192.168.1.33"), PoolEnd: ip("192.168.1.133"),
	LeaseTime: router.Duration(12 * time.Hour), DNSMode: router.DNSManual, DNS: []netip.Addr{ip("192.168.1.53")},
}

// untouchedLAN is what the page sends if nothing is changed.
var untouchedLAN = url.Values{
	"lanFlag": {"0"}, "lan_VC": {"1"}, "dhcpFlag": {"0"}, "uiViewIPAddr": {"192.168.1.1"}, "uiViewNetMask": {"255.255.255.0"},
	"lan_RIP": {"RIP1"}, "lan_RIP_Dir": {"None"}, "igmp_snoop_act_h": {"1"}, "igmp_quickleave_act_h": {"1"}, "lan_Multicast": {"1"},
	"dhcpTypeRadio": {"1"}, "StartIp": {"192.168.1.33"}, "PoolSize": {"101"}, "CommitFirwall": {"0"}, "dhcp_LeaseTime": {"43200"},
	"PrimaryDns": {"192.168.1.53"}, "SecondDns": {"0.0.0.0"}, "ServerIp": {"0"},
	"MLG_DNSServer1_LANSetup": {"1"}, "MLG_DNSServer2_LANSetup": {"3"},

	"dhcpConSerActive": {"Yes"}, "conserStart": {"192.168.1.200"}, "conserEnd": {"192.168.1.210"}, "conserSubMask": {"255.255.255.0"},
	"conserGateway": {"192.168.1.1"}, "conserDNS1": {"203.0.113.26"}, "conserDNS2": {""}, "conserOtp60": {"VENDORA"},
	"conserOtp60Type": {"Substring"}, "conserVendorIdEx": {"0"}, "dhcpOption77Active": {"No"}, "conserOtp77": {""},
	"dhcpOption240Active": {"Yes"}, "dhcpOption240Tag": {"240"}, "dhcpOption240Value": {"Ojo6OjoyMzkuMC4yLjE6MjIyMjI="}, "option240attrid": {"1"},

	"dhcpConSer2Active": {"Yes"}, "conser2Start": {"192.168.1.211"}, "conser2End": {"192.168.1.220"}, "conser2SubMask": {"255.255.255.0"},
	"conser2Gateway": {"192.168.1.1"}, "conser2DNS1": {"192.168.1.53"}, "conser2DNS2": {"0.0.0.0"}, "conser2Otp60": {"VENDORB"},
	"conser2Otp60Type": {"Substring"}, "conser2VendorIdEx": {"0"}, "dhcpOption77Active_2": {"No"}, "conser2Otp77": {""},
	"dhcpOption240Active_2": {"No"}, "dhcpOption240Tag_2": {"240"}, "dhcpOption240Value_2": {""}, "option240attrid_2": {""},
}

func editTo[T any](v T, change func(*T)) *T {
	change(&v)
	return &v
}

func lanEdit(change func(*router.LAN)) router.Edit[router.LAN] {
	return router.Edit[router.LAN]{Before: &savedLAN, After: editTo(savedLAN, change)}
}

func TestLANForm(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*router.LAN)
		want   map[string]string
	}{
		"pool": {func(l *router.LAN) { l.PoolStart, l.PoolEnd = ip("192.168.1.40"), ip("192.168.1.49") },
			map[string]string{"StartIp": "192.168.1.40", "PoolSize": "10"}},
		"lease time": {func(l *router.LAN) { l.LeaseTime = router.Duration(time.Hour) }, map[string]string{"dhcp_LeaseTime": "3600"}},
		// A pool without DNS servers of its own follows those of the LAN.
		"dns of the router": {func(l *router.LAN) { l.DNSMode, l.DNS = router.DNSRouter, nil },
			map[string]string{"MLG_DNSServer1_LANSetup": "2", "PrimaryDns": "192.168.1.1", "conser2DNS1": "192.168.1.1"}},
		"dns of the isp": {func(l *router.LAN) { l.DNSMode, l.DNS = router.DNSISP, nil },
			map[string]string{"MLG_DNSServer1_LANSetup": "0", "MLG_DNSServer2_LANSetup": "0", "PrimaryDns": "203.0.113.6",
				"SecondDns": "203.0.113.7", "conser2DNS1": "203.0.113.6", "conser2DNS2": "203.0.113.7"}},
		"two dns servers": {func(l *router.LAN) { l.DNS = []netip.Addr{ip("192.0.2.1"), ip("192.0.2.2")} },
			map[string]string{"MLG_DNSServer2_LANSetup": "1", "PrimaryDns": "192.0.2.1", "SecondDns": "192.0.2.2",
				"conser2DNS1": "192.0.2.1", "conser2DNS2": "192.0.2.2"}},
		"dhcp off": {func(l *router.LAN) { *l = router.LAN{IP: l.IP, Netmask: l.Netmask} },
			map[string]string{"dhcpTypeRadio": "0", "StartIp": "0.0.0.0", "PoolSize": "0", "dhcp_LeaseTime": "0", "PrimaryDns": "0.0.0.0"}},
		"relay": {func(l *router.LAN) { *l = router.LAN{IP: l.IP, Netmask: l.Netmask, Relay: ip("192.168.1.5")} },
			map[string]string{"dhcpTypeRadio": "2", "ServerIp": "192.168.1.5", "StartIp": "0.0.0.0", "PoolSize": "0",
				"dhcp_LeaseTime": "0", "PrimaryDns": "0.0.0.0"}},
		// The conditional pools move too.
		"another network": {func(l *router.LAN) {
			if err := l.Move(netip.MustParsePrefix("10.0.5.1/24")); err != nil {
				t.Fatal(err)
			}
		}, map[string]string{"uiViewIPAddr": "10.0.5.1", "StartIp": "10.0.5.33",
			"conserStart": "10.0.5.200", "conserEnd": "10.0.5.210", "conserGateway": "10.0.5.1",
			"conser2Start": "10.0.5.211", "conser2End": "10.0.5.220", "conser2Gateway": "10.0.5.1"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRouter(t)
			d := open(t, f).Network.LAN.(lanSettings)
			if err := d.Apply(t.Context(), lanEdit(tc.change)); err != nil {
				t.Fatal(err)
			}
			wantPosted(t, f.lan[lanSetupPage], untouchedLAN, tc.want)
			equal(t, get(t, d), *lanEdit(tc.change).After)
		})
	}
}

func TestLANSetting(t *testing.T) {
	t.Parallel()
	refuse := func(change func(*router.LAN), want string) drivertest.Refusal[router.LAN] {
		return drivertest.Refusal[router.LAN]{Edit: lanEdit(change), Want: want}
	}
	pool := func(from, to string) func(*router.LAN) {
		return func(l *router.LAN) { l.PoolStart, l.PoolEnd = ip(from), ip(to) }
	}
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.LAN] { return r.Network.LAN }, drivertest.Edits[router.LAN]{
		Valid: map[string]router.Edit[router.LAN]{
			"pool":     lanEdit(pool("192.168.1.40", "192.168.1.49")),
			"dhcp off": lanEdit(func(l *router.LAN) { *l = router.LAN{IP: l.IP, Netmask: l.Netmask} }),
		},
		Stale: router.Edit[router.LAN]{Before: lanEdit(pool("192.168.1.40", "192.168.1.49")).After, After: &savedLAN},
		Refused: map[string]drivertest.Refusal[router.LAN]{
			"empty":              {Edit: router.Edit[router.LAN]{}, Want: "empty edit"},
			"pool elsewhere":     refuse(pool("192.168.2.40", "192.168.2.49"), "not in the local network"),
			"pool of the router": refuse(pool("192.168.1.1", "192.168.1.9"), "contains the router's address"),
			"broadcast":          refuse(pool("192.168.1.250", "192.168.1.255"), "not the address of a device"),
			"reversed pool":      refuse(pool("192.168.1.49", "192.168.1.40"), "is after"),
			"no pool":            refuse(pool("::1", "::2"), "IPv4"),
			"conditional pool":   refuse(pool("192.168.1.40", "192.168.1.200"), "overlaps the DHCP range"),
			"lease time":         refuse(func(l *router.LAN) { l.LeaseTime = 0 }, "lease time"),
			"three dns servers":  refuse(func(l *router.LAN) { l.DNS = []netip.Addr{ip("1.1.1.1"), ip("1.1.1.2"), ip("1.1.1.3")} }, "one or two"),
			"ipv6 dns server":    refuse(func(l *router.LAN) { l.DNS = []netip.Addr{ip("2001:db8::1")} }, "not an IPv4"),
			"dns mode":           refuse(func(l *router.LAN) { l.DNSMode, l.DNS = router.DNSMixed, nil }, "cannot be changed"),
			"pool without dhcp":  refuse(func(l *router.LAN) { l.DHCP = false }, "need the DHCP server on"),
			"server and relay":   refuse(func(l *router.LAN) { l.Relay = ip("192.168.1.5") }, "not both"),
			"netmask":            refuse(func(l *router.LAN) { l.Netmask = ip("255.0.255.0") }, "netmask"),
			"small network":      refuse(func(l *router.LAN) { l.Netmask = ip("255.255.255.128") }, "does not fit"),
		},
	})
}

func TestLANImpact(t *testing.T) {
	r := open(t, newFakeRouter(t))
	for name, tc := range map[string]struct {
		change  func(*router.LAN)
		lockout bool
		moves   string
		warning string
	}{
		"move":       {func(l *router.LAN) { _ = l.Move(netip.MustParsePrefix("10.0.5.1/24")) }, true, "10.0.5.1", "moves to 10.0.5.1"},
		"dhcp off":   {func(l *router.LAN) { *l = router.LAN{IP: l.IP, Netmask: l.Netmask} }, true, "", "lose their connection"},
		"pool":       {func(l *router.LAN) { l.PoolEnd = ip("192.168.1.99") }, false, "", "static leases"},
		"lease time": {func(l *router.LAN) { l.LeaseTime = router.Duration(time.Hour) }, false, "", ""},
	} {
		c, err := router.PlanSetting(t.Context(), r.Network.LAN.(router.Setting[router.LAN]), lanEdit(tc.change))
		if err != nil {
			t.Fatal(err)
		}
		moves := ""
		if c.Impact.Reconnect != nil {
			moves = c.Impact.Reconnect.Address.String()
		}
		if c.Impact.Lockout != tc.lockout || moves != tc.moves || !strings.Contains(c.Impact.Warning, tc.warning) || tc.warning == "" && c.Impact.Warning != "" {
			t.Errorf("%s: got %+v", name, c.Impact)
		}
	}
}

func TestChangedLANPageFails(t *testing.T) {
	page := fixture(t, "lanSetup.cgi.html")
	for _, name := range []string{"lan_RIP_Dir", "igmp_snoop_act", "ConSer2Opt60Type", "getDhcpOption240", `name="PoolSize"`, "var tmp", "MLG_DNSServer2_LANSetup"} {
		r := saved(t, map[string]string{lanSetupPage: strings.ReplaceAll(page, name, "renamed")})
		if _, err := r.Network.LAN.Get(t.Context()); err == nil || !strings.Contains(err.Error(), lanSetupPage) {
			t.Errorf("without %s: got %v, want an error about the page", name, err)
		}
	}
}
