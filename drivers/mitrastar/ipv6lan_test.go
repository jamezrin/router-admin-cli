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

func lanIPv6(r *router.Router) router.Reader[router.LANIPv6] { return r.Network.LANIPv6 }

var savedIPv6 = router.LANIPv6{
	Enabled: true,
	DHCP: router.DHCPv6{Enabled: true, PoolStart: ip("::1000"), PoolEnd: ip("::2000"),
		DNSMode: router.DNSISP, Refresh: router.Duration(12 * time.Hour)},
	Advertisements: router.RouterAdvertisements{Enabled: true, Lifetime: router.Duration(time.Minute),
		MinInterval: router.Duration(3 * time.Second), MaxInterval: router.Duration(10 * time.Minute),
		HopLimit: 64, Preference: router.PreferenceMedium},
}

// untouchedIPv6 is what the page sends if nothing is changed.
func untouchedIPv6() url.Values {
	v := url.Values{}
	for _, f := range strings.Fields(`action=1 isIPv6Supported=1 linklocal_type_H=0 uiViewIPv6Addr=fe80::1 uiViewIPv6Prefix=64
		rs_identifer_H=0 identifer_input=::1 IPv6ULAType=2 IPv6LanULAAddr= LanDelegateStaticFlag_H=0 PrefixPVCselect=ppp0.1
		getRadvdEnable=1 getRadvdMode=0 getDhcpv6Mode=0 DelegateStaticRAMOFlag_H=0 StaticIPv6Addr= IPv6PrefixLen=64
		IPv6PreferredTime=3600 IPv6ValidLifeTime=43200 IPv6LanAddrAssignModeFlag_H=0 IPv6LanDNSAssignModeFlag_H=1
		IPv6LanDNSQueryModeFlag_H=0 AdvSendAdvert=on AdvIntervalOpt=on DecrementLifetimes=on AdvCurHopLimit=64
		AdvDefaultLifetime=60 AdvDefaultPreference=medium AdvReachableTime=0 AdvRetransTimer=0 MTUDelegateStaticFlag_H=0
		LinkMTUMode=0 AdvLinkMTU=1492 RAMOFlagMode=0 AdvManagedFlag= AdvOtherConfigFlag= DAD_Transmits=1 MinRtrAdvInterval=3
		MaxRtrAdvInterval=600 IPv6Enable=1 IPv6globalenable=1 Ipv6linklocalenable=1 Refreshtime=43200 uiViewIPv6PrefixRadvd=
		uiViewIPv6PrefixLenRadvd=64 uiPreferredLifetimeRadvd=3600 uiValidLifetimeRadvd=43200 dhcp6sEnableFlag=1
		Address_Pool_start=::1000 Address_Pool_end=::2000 dhcp6sModeFlag=1 uiViewIPv6DHCPPrefix= uiPreferredLifetimeDHCP6=3600
		uiValidLifetimeDHCP6=43200 uiPrimaryDNSDHCP6= uiSecondaryDNSDHCP6= uiViewIPv6DHCPPrefixLen=64 dhcp6sEnableRadio=1
		dhcp6sModeRadio=1`) {
		name, value, _ := strings.Cut(f, "=")
		v.Set(name, value)
	}
	return v
}

func ipv6LANEdit(change func(*router.LANIPv6)) router.Edit[router.LANIPv6] {
	return router.Edit[router.LANIPv6]{Before: &savedIPv6, After: editTo(savedIPv6, change)}
}

func withStatic(l *router.LANIPv6) {
	l.StaticPrefix = netip.MustParsePrefix("2001:db8:1::/64")
	l.PreferredLifetime, l.ValidLifetime = router.Duration(time.Hour), router.Duration(2*time.Hour)
}

func TestIPv6Form(t *testing.T) {
	equal(t, get(t, lanIPv6(saved(t, nil))), savedIPv6)
	for name, tc := range map[string]struct {
		change func(*router.LANIPv6)
		want   map[string]string
	}{
		"off": {func(l *router.LANIPv6) { l.Enabled = false }, map[string]string{"IPv6Enable": "0"}},
		"fixed addresses": {func(l *router.LANIPv6) {
			l.LinkLocal, l.InterfaceID, l.UniqueLocal = ip("fe80::5"), ip("::1:0:0:5"), ip("fd00:1::1")
		}, map[string]string{"linklocal_type_H": "1", "uiViewIPv6Addr": "fe80::5", "rs_identifer_H": "1",
			"identifer_input": "1:0:0:5", "IPv6ULAType": "1", "IPv6LanULAAddr": "fd00:1::1"}},
		"static prefix": {withStatic, map[string]string{"LanDelegateStaticFlag_H": "1", "getRadvdMode": "1", "getDhcpv6Mode": "1",
			"StaticIPv6Addr": "2001:db8:1::", "IPv6PrefixLen": "64", "IPv6PreferredTime": "3600", "IPv6ValidLifeTime": "7200"}},
		"dhcp": {func(l *router.LANIPv6) {
			l.DHCP = router.DHCPv6{Enabled: false, Stateful: true, PoolStart: ip("::1:0:0:0"), PoolEnd: ip("::1:0:0:9"),
				DNSMode: router.DNSManual, DNS: []netip.Addr{ip("2001:db8::53")}, Refresh: router.Duration(time.Hour)}
		}, map[string]string{"dhcp6sEnableFlag": "0", "dhcp6sEnableRadio": "0", "IPv6LanAddrAssignModeFlag_H": "1",
			"Address_Pool_start": "::1:0:0:0", "Address_Pool_end": "::1:0:0:9", "dhcp6sModeFlag": "2", "dhcp6sModeRadio": "2",
			"uiPrimaryDNSDHCP6": "2001:db8::53", "Refreshtime": "3600"}},
		"no dns": {func(l *router.LANIPv6) { l.DHCP.DNSMode = router.DNSNone }, map[string]string{"IPv6LanDNSAssignModeFlag_H": "0"}},
		"announcements": {func(l *router.LANIPv6) {
			l.Advertisements = router.RouterAdvertisements{Lifetime: router.Duration(time.Hour), MinInterval: router.Duration(75 * time.Second),
				MaxInterval: router.Duration(100 * time.Second), MTU: 1400, HopLimit: 32, Preference: router.PreferenceHigh,
				ReachableTime: router.Duration(time.Second), RetransTimer: router.Duration(1500 * time.Millisecond)}
		}, map[string]string{"AdvSendAdvert": "off", "AdvDefaultLifetime": "3600", "MinRtrAdvInterval": "75", "MaxRtrAdvInterval": "100",
			"MTUDelegateStaticFlag_H": "1", "LinkMTUMode": "1", "AdvLinkMTU": "1400", "AdvCurHopLimit": "32",
			"AdvDefaultPreference": "high", "AdvReachableTime": "1000", "AdvRetransTimer": "1500"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRouter(t)
			s := lanIPv6(open(t, f)).(router.Setting[router.LANIPv6])
			e := ipv6LANEdit(tc.change)
			if err := router.SaveSetting(t.Context(), s, e); err != nil {
				t.Fatal(err)
			}
			wantPosted(t, f.lan[ipv6LANPage], untouchedIPv6(), tc.want)
			// And back, except for what is kept while it is not used.
			if err := router.SaveSetting(t.Context(), s, router.Edit[router.LANIPv6]{Before: e.After, After: &savedIPv6}); err != nil {
				t.Errorf("undo: %v", err)
			}
		})
	}
}

func TestIPv6Setting(t *testing.T) {
	t.Parallel()
	refused := map[string]drivertest.Refusal[router.LANIPv6]{"empty": {Edit: router.Edit[router.LANIPv6]{}, Want: "empty edit"}}
	refuse := func(name, want string, change func(*router.LANIPv6)) {
		refused[name] = drivertest.Refusal[router.LANIPv6]{Edit: ipv6LANEdit(change), Want: want}
	}
	refuse("link-local", "fe80", func(l *router.LANIPv6) { l.LinkLocal = ip("2001:db8::1") })
	refuse("interface id", "second half", func(l *router.LANIPv6) { l.InterfaceID = ip("2001:db8::1") })
	refuse("unique local", "start with fd", func(l *router.LANIPv6) { l.UniqueLocal = ip("fc00::1") })
	refuse("host in prefix", "must be a network", func(l *router.LANIPv6) { withStatic(l); l.StaticPrefix = netip.MustParsePrefix("2001:db8:1::1/64") })
	refuse("long prefix", "between 16 and 64", func(l *router.LANIPv6) { withStatic(l); l.StaticPrefix = netip.MustParsePrefix("2001:db8:1::/80") })
	refuse("ipv4 prefix", "must be a network", func(l *router.LANIPv6) { withStatic(l); l.StaticPrefix = netip.MustParsePrefix("192.0.0.0/16") })
	refuse("lifetimes", "shorter", func(l *router.LANIPv6) { withStatic(l); l.ValidLifetime = l.PreferredLifetime })
	refuse("short lifetime", "preferred lifetime", func(l *router.LANIPv6) { withStatic(l); l.PreferredLifetime = router.Duration(time.Second) })
	refuse("lifetime without prefix", "need a static prefix", func(l *router.LANIPv6) { l.ValidLifetime = router.Duration(time.Hour) })
	refuse("pool", "second half", func(l *router.LANIPv6) { l.DHCP.PoolStart = ip("2001:db8::1") })
	refuse("reversed pool", "is after", func(l *router.LANIPv6) { l.DHCP.PoolEnd = ip("::1") })
	refuse("dns mode", "DNS mode", func(l *router.LANIPv6) { l.DHCP.DNSMode = "both" })
	refuse("no dns servers", "one or two", func(l *router.LANIPv6) { l.DHCP.DNSMode = router.DNSManual })
	refuse("ipv4 dns", "not an IPv6", func(l *router.LANIPv6) { l.DHCP.DNSMode, l.DHCP.DNS = router.DNSManual, []netip.Addr{ip("1.1.1.1")} })
	refuse("refresh", "refresh time", func(l *router.LANIPv6) { l.DHCP.Refresh = router.Duration(time.Minute) })
	refuse("hop limit", "hop limit", func(l *router.LANIPv6) { l.Advertisements.HopLimit = 256 })
	refuse("mtu", "MTU", func(l *router.LANIPv6) { l.Advertisements.MTU = 1200 })
	refuse("preference", "preference", func(l *router.LANIPv6) { l.Advertisements.Preference = "best" })
	refuse("intervals", "minimum interval", func(l *router.LANIPv6) { l.Advertisements.MinInterval = l.Advertisements.MaxInterval })
	refuse("half a second", "steps of 1s", func(l *router.LANIPv6) { l.Advertisements.Lifetime = router.Duration(1500 * time.Millisecond) })
	refuse("retransmission", "retransmission timer", func(l *router.LANIPv6) { l.Advertisements.RetransTimer = router.Duration(time.Millisecond) })

	drivertest.RunSetting(t, suite, lanIPv6, drivertest.Edits[router.LANIPv6]{
		Valid:   map[string]router.Edit[router.LANIPv6]{"static prefix": ipv6LANEdit(withStatic)},
		Stale:   router.Edit[router.LANIPv6]{Before: ipv6LANEdit(withStatic).After, After: &savedIPv6},
		Refused: refused,
	})
}

func TestChangedIPv6PageFails(t *testing.T) {
	page := fixture(t, "ipv6LanSetup.cgi.html")
	for _, change := range [][2]string{
		{"IPv6ULAType", "renamed"}, {"dhcp6sModeFlag", "renamed"}, {"ip6wan_num", "renamed"}, {"addAttend", "renamed"},
		{`name="IPv6Enable" value="1"`, `name="IPv6Enable" value="maybe"`}, {`name="getRadvdMode" value="0"`, `name="getRadvdMode" value="1"`},
		{`name="MaxRtrAdvInterval" value="600"`, `name="MaxRtrAdvInterval" value=""`},
	} {
		r := saved(t, map[string]string{ipv6LANPage: strings.ReplaceAll(page, change[0], change[1])})
		if _, err := lanIPv6(r).Get(t.Context()); err == nil || !strings.Contains(err.Error(), ipv6LANPage) {
			t.Errorf("%s: got %v, want an error about the page", change[0], err)
		}
	}
}

func TestIPv6Texts(t *testing.T) {
	for text, want := range map[string]string{"::1": "::1", "1:2:3:4": "::1:2:3:4", "1::2": "::1:0:0:2", "::1:2:3": "::1:2:3"} {
		if got, err := parseInterfaceID(text); err != nil || got != ip(want) {
			t.Errorf("%s: got %v, %v, want %s", text, got, err, want)
		}
	}
	for _, text := range []string{"", "1:2:3", "1:2:3:4:5", "sample", "::1:2:3:4:5"} {
		if got, err := parseInterfaceID(text); err == nil {
			t.Errorf("%q: got %v, want an error", text, got)
		}
	}
	for a, want := range map[string]string{"2001:db8::": "2001:db8::", "2001:db8:0:1::": "2001:db8:0:1::", "fd00::": "fd00::"} {
		if got := prefixText(ip(a)); got != want {
			t.Errorf("%s: got %s", a, got)
		}
	}
}
