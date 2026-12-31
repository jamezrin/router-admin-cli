package mitrastar

import (
	"net/netip"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func ipNet(s string) netip.Prefix { return netip.MustParsePrefix(s) }

var (
	vpnRoute    = router.StaticRoute{ID: "ipv4-0", Destination: ipNet("10.8.0.0/16"), Gateway: ip("192.168.1.40"), Interface: "LAN", Metric: 2}
	directRoute = router.StaticRoute{ID: "ipv4-1", Destination: ipNet("198.51.100.7/32"), Interface: "Internet"}
	vpnRoute6   = router.StaticRoute{ID: "ipv6-0", Destination: ipNet("2001:db8:5::/48"), Gateway: ip("fe80::1"), Interface: "LAN"}

	route4 = router.StaticRoute{Destination: ipNet("10.9.0.0/20"), Gateway: ip("192.168.1.41"), Interface: "LAN", Metric: 1}
	route6 = router.StaticRoute{Destination: ipNet("2001:db8:9::/64"), Gateway: ip("2001:db8:1::5"), Interface: "Internet"}
)

type routeEdit = router.Edit[router.StaticRoute]

func pickRoutes(r *router.Router) router.Lister[router.StaticRoute] { return r.Network.StaticRoutes }

func routeWithID(r router.StaticRoute, id string) router.StaticRoute {
	r.ID = id
	return r
}

func TestStaticRoutes(t *testing.T) {
	const lan = "InternetGatewayDevice.LANDevice.1.LANHostConfigManagement.IPInterface.1"
	moved := *edited(vpnRoute, func(r *router.StaticRoute) { r.Gateway, r.Interface = netip.Addr{}, "IPTV_interface" })
	moved6 := *edited(vpnRoute6, func(r *router.StaticRoute) { r.Destination = ipNet("2001:db8:6::/56") })
	checkForms(t, pickRoutes, map[string]formCase[router.StaticRoute]{
		"add": {routeEdit{After: &route4}, []router.StaticRoute{vpnRoute, directRoute, routeWithID(route4, "ipv4-2"), vpnRoute6},
			"delnum=NULL&editnum=2&EditFlag=1&SRouteDestAddr=10.9.0.0&SRouteSubnetMask=255.255.240.0&SRouteGatewayAddr=192.168.1.41&RouteActive=Yes&SRouteMetric=1&SRouteInterface=" + lan},
		"replace": {routeEdit{Before: &vpnRoute, After: &moved}, []router.StaticRoute{moved, directRoute, vpnRoute6},
			"delnum=NULL&editnum=0&EditFlag=1&SRouteDestAddr=10.8.0.0&SRouteSubnetMask=255.255.0.0&SRouteGatewayAddr=&RouteActive=Yes&SRouteMetric=2&SRouteInterface=InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANIPConnection.2"},
		"remove": {routeEdit{Before: &vpnRoute}, []router.StaticRoute{routeWithID(directRoute, "ipv4-0"), vpnRoute6}, "delnum=0"},
		"add IPv6": {routeEdit{After: &route6}, []router.StaticRoute{vpnRoute, directRoute, vpnRoute6, routeWithID(route6, "ipv6-1")},
			"delnum=NULL&editnum=1&EditFlag=1&SRouteDestAddr=2001:db8:9::&SRouteSubnetMask=64&SRouteGatewayAddr=2001:db8:1::5&Route_IfName_Index=ppp0&RouteActive=Yes"},
		"replace IPv6": {routeEdit{Before: &vpnRoute6, After: &moved6}, []router.StaticRoute{vpnRoute, directRoute, moved6},
			"delnum=NULL&editnum=0&EditFlag=1&SRouteDestAddr=2001:db8:6::&SRouteSubnetMask=56&SRouteGatewayAddr=fe80::1&Route_IfName_Index=br0&RouteActive=Yes"},
		"remove IPv6": {routeEdit{Before: &vpnRoute6}, []router.StaticRoute{vpnRoute, directRoute}, "delnum=0"},
	})
}

func TestStaticRouteEditor(t *testing.T) {
	add := func(change func(*router.StaticRoute)) routeEdit { return routeEdit{After: edited(route4, change)} }
	to := func(network string) routeEdit {
		return add(func(r *router.StaticRoute) { r.Destination = ipNet(network) })
	}
	add6 := func(change func(*router.StaticRoute)) routeEdit { return routeEdit{After: edited(route6, change)} }
	drivertest.RunEditor(t, suite, pickRoutes, drivertest.Edits[router.StaticRoute]{
		Valid: map[string]router.Edit[router.StaticRoute]{
			"add":          {After: &route4},
			"add IPv6":     {After: &route6},
			"remove":       {Before: &directRoute},
			"remove IPv6":  {Before: &vpnRoute6},
			"other metric": add(func(r *router.StaticRoute) { r.Destination = vpnRoute.Destination }),
		},
		Stale: routeEdit{Before: edited(vpnRoute, func(r *router.StaticRoute) { r.Metric = 9 })},
		Refused: map[string]drivertest.Refusal[router.StaticRoute]{
			"empty":               refusal(routeEdit{}, "empty edit"),
			"no destination":      refusal(routeEdit{After: &router.StaticRoute{}}, "not a network"),
			"the LAN":             refusal(to("192.168.1.0/24"), "covers the LAN"),
			"more than the LAN":   refusal(to("192.168.0.0/16"), "covers the LAN"),
			"part of the LAN":     refusal(to("192.168.1.128/25"), "covers the LAN"),
			"default route":       refusal(to("0.0.0.0/0"), "covers the LAN"),
			"moved to the LAN":    refusal(routeEdit{Before: &vpnRoute, After: edited(vpnRoute, func(r *router.StaticRoute) { r.Destination = ipNet("192.168.1.0/24") })}, "covers the LAN"),
			"the IPv6 LAN":        refusal(add6(func(r *router.StaticRoute) { r.Destination = ipNet("2001:db8::/64") }), "covers the LAN"),
			"more than IPv6 LAN":  refusal(add6(func(r *router.StaticRoute) { r.Destination = ipNet("2001:db8::/32") }), "covers the LAN"),
			"IPv6 default":        refusal(add6(func(r *router.StaticRoute) { r.Destination = ipNet("::/0") }), "covers the LAN"),
			"link-local":          refusal(add6(func(r *router.StaticRoute) { r.Destination = ipNet("fe80::/64") }), "covers the LAN"),
			"address in network":  refusal(to("10.9.0.1/20"), "did you mean 10.9.0.0/20"),
			"loopback":            refusal(to("127.0.0.0/8"), "does not accept"),
			"reserved":            refusal(to("240.0.0.0/8"), "does not accept"),
			"ends in 255":         refusal(to("10.0.0.255/32"), "does not accept"),
			"multicast":           refusal(add6(func(r *router.StaticRoute) { r.Destination = ipNet("ff00::/8") }), "does not accept"),
			"router as gateway":   refusal(add(func(r *router.StaticRoute) { r.Gateway = ip("192.168.1.1") }), "router itself"),
			"broadcast gateway":   refusal(add(func(r *router.StaticRoute) { r.Gateway = ip("192.168.1.255") }), "not a valid gateway"),
			"mixed protocols":     refusal(add(func(r *router.StaticRoute) { r.Gateway = ip("fe80::1") }), "same protocol"),
			"IPv6 to IPv4":        refusal(routeEdit{Before: &vpnRoute6, After: &route4}, "cannot change between"),
			"IPv6 router":         refusal(add6(func(r *router.StaticRoute) { r.Gateway = ip("2001:db8::2") }), "router itself"),
			"IPv6 no gateway":     refusal(add6(func(r *router.StaticRoute) { r.Gateway = netip.Addr{} }), "needs a gateway"),
			"IPv6 metric":         refusal(add6(func(r *router.StaticRoute) { r.Metric = 1 }), "no metric"),
			"high metric":         refusal(add(func(r *router.StaticRoute) { r.Metric = 16 }), "0 to 15"),
			"no interface":        refusal(add(func(r *router.StaticRoute) { r.Interface = "" }), "choose the interface: LAN, Internet, VoIP_interface, IPTV_interface"),
			"unknown interface":   refusal(add(func(r *router.StaticRoute) { r.Interface = "eth9" }), `no interface "eth9"`),
			"same as another one": refusal(add(func(r *router.StaticRoute) { r.Destination, r.Metric = vpnRoute.Destination, vpnRoute.Metric }), "already a route"),
		},
	})
}
