package mitrastar

import (
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func TestDNSRoutes(t *testing.T) {
	pick := drivertest.Extension[router.Lister[dnsRoute]]("dns-routes")
	stored := dnsRoute{ID: "0", Domain: "example.com", Netmask: ip("255.255.254.0"), Interface: "IPTV_interface"}
	added := dnsRoute{Domain: "tv.example.org", Netmask: ip("255.255.255.255"), Interface: "Internet"}
	moved := *edited(stored, func(r *dnsRoute) { r.Interface = "VoIP_interface" })
	edit := func(change func(*dnsRoute)) router.Edit[dnsRoute] {
		return router.Edit[dnsRoute]{After: edited(added, change)}
	}

	checkForms(t, pick, map[string]formCase[dnsRoute]{
		"add": {router.Edit[dnsRoute]{After: &added}, []dnsRoute{stored, *edited(added, func(r *dnsRoute) { r.ID = "1" })},
			"delnum=NULL&EditFlag=1&editnum=&add_num=1&DnsRouteDomain=tv.example.org&DnsRouteSubnetMask=255.255.255.255&DnsRouteInterface=1_1_1_1&DnsRouteActive=Yes"},
		"replace": {router.Edit[dnsRoute]{Before: &stored, After: &moved}, []dnsRoute{moved},
			"delnum=NULL&EditFlag=1&editnum=0&add_num=0&DnsRouteDomain=example.com&DnsRouteSubnetMask=255.255.254.0&DnsRouteInterface=1_1_0_1&DnsRouteActive=Yes"},
		"remove": {router.Edit[dnsRoute]{Before: &stored}, nil, "delnum=0"},
	})
	drivertest.RunEditor(t, suite, pick, drivertest.Edits[dnsRoute]{
		Valid: map[string]router.Edit[dnsRoute]{"add": {After: &added}, "remove": {Before: &stored}},
		Stale: router.Edit[dnsRoute]{Before: &moved},
		Refused: map[string]drivertest.Refusal[dnsRoute]{
			"no domain":  refusal(edit(func(r *dnsRoute) { r.Domain = "" }), "not a domain"),
			"html":       refusal(edit(func(r *dnsRoute) { r.Domain = `a"><b>` }), "not a domain"),
			"long":       refusal(edit(func(r *dnsRoute) { r.Domain = "a-very-long-name-that.example.com" }), "up to 32"),
			"duplicate":  refusal(edit(func(r *dnsRoute) { r.Domain = "Example.COM" }), "already a route for example.com"),
			"no netmask": refusal(router.Edit[dnsRoute]{After: &dnsRoute{Domain: "a.com", Interface: "Internet"}}, "netmask"),
			"netmask":    refusal(edit(func(r *dnsRoute) { r.Netmask = ip("255.0.255.0") }), "netmask"),
			"interface":  refusal(edit(func(r *dnsRoute) { r.Interface = "LAN" }), "choose one of Internet, VoIP_interface, IPTV_interface"),
		},
	})
}
