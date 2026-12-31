package mitrastar

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// dnsRoute sends the queries for a domain, and the traffic to the addresses that
// they return, through an interface.
type dnsRoute struct {
	ID     string `json:"id"`
	Domain string `json:"domain" help:"such as example.com"`
	// Netmask extends each address to a network.
	Netmask   netip.Addr `json:"netmask" help:"size of the network to route around each address, such as 255.255.255.255 for the address alone"`
	Interface string     `json:"interface" help:"internet connection to use"`
}

func (r dnsRoute) WithoutID() dnsRoute {
	r.ID = ""
	return r
}

const dnsRouteTarget = "dns_routing_add.cgi"

var dnsRoutes = dialogList[dnsRoute]{
	noun: "DNS route", max: 20,
	table: "dns_route_list.cgi", header: "MLG_DNSRoute_Domain_Text",
	edit: "editClick", remove: "deleteClick",
	dialog: dnsRouteTarget + "?isEdit=1&editnum=", blank: dnsRouteTarget + "?isEdit=0", target: dnsRouteTarget,
	indexField: "delnum",
	setID:      func(r *dnsRoute, id string) { r.ID = id },
	parse: func(p *page) dnsRoute {
		return dnsRoute{
			Domain:    p.input("DnsRouteDomain"),
			Netmask:   p.addr("DnsRouteSubnetMask", p.input("DnsRouteSubnetMask")),
			Interface: p.options("DnsRouteInterface", interfaceName).selected().name,
		}
	},
	form: dnsRouteForm,
}

// The panel accepts any domain of up to 32 characters, but does not escape it.
var domainRe = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?(\.[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?)*$`)

const maxDomain = 32

func dnsRouteForm(c dialogChange[dnsRoute]) (url.Values, error) {
	r, p := c.after, c.dialog
	if len(r.Domain) > maxDomain || !domainRe.MatchString(r.Domain) {
		return nil, fmt.Errorf("%q is not a domain of up to %d characters", r.Domain, maxDomain)
	}
	for _, x := range c.others {
		if strings.EqualFold(x.Domain, r.Domain) {
			return nil, fmt.Errorf("there is already a route for %s", x.Domain)
		}
	}
	if maskBits(r.Netmask) < 0 {
		return nil, errors.New("the netmask must be like 255.255.255.0")
	}
	iface, err := p.options("DnsRouteInterface", interfaceName).value("interface", r.Interface)
	if err != nil {
		return nil, err
	}
	index := p.jsVar("editIndex")
	if c.before != nil && index != strconv.Itoa(c.before.index) || c.before == nil && index != "" {
		p.fail("the dialog edits another route")
	}
	return url.Values{
		"delnum":             {"NULL"},
		"EditFlag":           {"1"},
		"editnum":            {index},
		"add_num":            {p.input("add_num")},
		"DnsRouteDomain":     {r.Domain},
		"DnsRouteSubnetMask": {r.Netmask.String()},
		"DnsRouteInterface":  {iface},
		"DnsRouteActive":     {"Yes"},
	}, nil
}
