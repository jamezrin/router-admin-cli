package mitrastar

import (
	"net/netip"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	noTunnel  = router.Tunnel{Type: router.Tunnel6to4}
	manual6rd = router.Tunnel{Enabled: true, Name: "home", Type: router.Tunnel6rd, IPv4MaskLen: 10,
		Prefix: netip.MustParsePrefix("2001:db8::/32"), Relay: ip("192.0.2.1")}
	dsLite = router.Tunnel{Enabled: true, Type: router.TunnelDSLite, Remote: ip("2001:db8::1")}

	tunnelFields = map[string]string{
		"Activated": "1", "TunnelName": "", "Mode": "6in4", "AssociatedWanIfName": "ppp0", "AssociatedLanIfName": "br0",
		"tunnel6in4_Mechanism": "6to4", "tunnel6in4_Dynamic": "1", "tunnel6in4_IPv4MaskLen": "32", "tunnel6in4_Prefix": "2002::",
		"tunnel6in4_Prefix_Length": "16", "tunnel6in4_BorderRelayAddress": "203.0.113.18",
		"tunnel4in6_Mechanism": "DualStackLite", "tunnel4in6_Dynamic": "1", "tunnel4in6_RemoteIpv6Address": "",
	}
)

func tunnelOf(r *router.Router) router.Reader[router.Tunnel] { return r.Network.Tunnel }

func tunnelTo(a router.Tunnel) router.Edit[router.Tunnel] {
	return router.Edit[router.Tunnel]{Before: &noTunnel, After: &a}
}

func TestTunnelForms(t *testing.T) {
	for name, tc := range map[string]struct {
		after router.Tunnel
		form  map[string]string
	}{
		"6to4": {router.Tunnel{Enabled: true, Type: router.Tunnel6to4}, nil},
		"6rd": {manual6rd, map[string]string{"TunnelName": "home", "tunnel6in4_Mechanism": "IPv6RapidDeployment", "tunnel6in4_Dynamic": "0",
			"tunnel6in4_IPv4MaskLen": "10", "tunnel6in4_Prefix": "2001:db8::", "tunnel6in4_Prefix_Length": "32", "tunnel6in4_BorderRelayAddress": "192.0.2.1"}},
		"DS-Lite": {dsLite, map[string]string{"Mode": "4in6", "tunnel4in6_Dynamic": "0", "tunnel4in6_RemoteIpv6Address": "2001:db8::1"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWAN(t)
			s, _ := router.Changeable(tunnelOf(openWAN(t, f)))
			equal(t, get(t, s), noTunnel)
			if err := router.SaveSetting(t.Context(), s, tunnelTo(tc.after)); err != nil {
				t.Error(err)
			}
			wantForm(t, f, tunnelPage, overlay(tunnelFields, tc.form))
		})
	}
}

func TestTunnelOtherConnections(t *testing.T) {
	automatic := router.Tunnel{Enabled: true, Type: router.Tunnel6rd, Automatic: true}
	f := newFakeWAN(t)
	f.pages[tunnelPage] = replaceAll(f.pages[tunnelPage], "var ipoe = 0", "var ipoe = 1", "var ppp = 1", "var ppp = 0")
	s, _ := router.Changeable(tunnelOf(openWAN(t, f)))
	if err := router.SaveSetting(t.Context(), s, tunnelTo(automatic)); err != nil {
		t.Error(err)
	}
	f.pages[tunnelPage] = replaceAll(f.pages[tunnelPage], ">ppp0<", ">NULL<")
	equal(t, get(t, openWAN(t, f).Network.TunnelStatus), router.TunnelStatus{})
	a := automatic
	a.Name = "x"
	if err := s.Check(t.Context(), router.Edit[router.Tunnel]{Before: &automatic, After: &a}); err == nil {
		t.Error("accepted a tunnel without a connection")
	}
	a = automatic
	a.Enabled = false
	if err := s.Check(t.Context(), router.Edit[router.Tunnel]{Before: &automatic, After: &a}); err != nil {
		t.Errorf("a tunnel can always be turned off: %v", err)
	}
}

func TestTunnelSetting(t *testing.T) {
	refuse := func(want string, a router.Tunnel, change func(*router.Tunnel)) drivertest.Refusal[router.Tunnel] {
		return drivertest.Refusal[router.Tunnel]{Edit: tunnelTo(modified(a, change)), Want: want}
	}
	drivertest.RunSetting(t, suite, tunnelOf, drivertest.Edits[router.Tunnel]{
		Valid: map[string]router.Edit[router.Tunnel]{"6rd": tunnelTo(manual6rd), "DS-Lite": tunnelTo(dsLite)},
		Stale: router.Edit[router.Tunnel]{Before: &dsLite, After: &noTunnel},
		Refused: map[string]drivertest.Refusal[router.Tunnel]{
			"name":            refuse("the name", manual6rd, func(a *router.Tunnel) { a.Name = "<x>" }),
			"type":            refuse("unknown tunnel type", noTunnel, func(a *router.Tunnel) { a.Type = "x" }),
			"no prefix":       refuse("IPv6 network", manual6rd, func(a *router.Tunnel) { a.Prefix = netip.Prefix{} }),
			"prefix length":   refuse("16 to 64", manual6rd, func(a *router.Tunnel) { a.Prefix = netip.MustParsePrefix("2000::/8") }),
			"mask length":     refuse("0 to 32", manual6rd, func(a *router.Tunnel) { a.IPv4MaskLen = 33 }),
			"does not fit":    refuse("do not fit", manual6rd, func(a *router.Tunnel) { a.Prefix = netip.MustParsePrefix("2001:db8::/48") }),
			"no relay":        refuse("the relay", manual6rd, func(a *router.Tunnel) { a.Relay = netip.Addr{} }),
			"relay of 6to4":   refuse("only for 6rd", noTunnel, func(a *router.Tunnel) { a.Relay = ip("192.0.2.1") }),
			"automatic 6rd":   refuse("IPoE", noTunnel, func(a *router.Tunnel) { a.Type, a.Automatic = router.Tunnel6rd, true }),
			"automatic 6to4":  refuse("nothing to get", noTunnel, func(a *router.Tunnel) { a.Automatic = true }),
			"no remote":       refuse("IPv6 address", dsLite, func(a *router.Tunnel) { a.Remote = netip.Addr{} }),
			"remote and auto": refuse("only for DS-Lite", dsLite, func(a *router.Tunnel) { a.Automatic = true }),
		},
	})
}
