package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	routes4Target = "static_add.cgi"
	routes6Target = "ipv6static_add.cgi"
	lan6Page      = "lan_v6.cgi"
	maxMetric     = 15
)

// The router keeps the routes of each protocol in its own list. It always writes
// them as active and does not tell, so they cannot be turned off.
var (
	routes4 = dialogList[router.StaticRoute]{
		noun: "IPv4 static route", max: 32, idPrefix: "ipv4-",
		table: "static_route_list.cgi", header: "MLG_DestinationIP_StaticRoute_text",
		edit: "editClick", remove: "deleteClick",
		dialog: routes4Target + "?isEdit=1&editnum=", blank: routes4Target + "?editnum=NULL", target: routes4Target,
		indexField: "delnum",
		setID:      setRouteID, parse: parseRoute4, form: routeForm4,
	}
	routes6 = dialogList[router.StaticRoute]{
		noun: "IPv6 static route", max: 32, idPrefix: "ipv6-",
		table: "ipv6_static_route_list.cgi", header: "MLG_DestinationIP_IPv6StaticRoute_text",
		edit: "editClick", remove: "deleteClick",
		dialog: routes6Target + "?isEdit=1&editnum=", blank: routes6Target + "?editnum=NULL", target: routes6Target,
		indexField: "delnum",
		setID:      setRouteID, parse: parseRoute6, form: routeForm6,
	}
)

func setRouteID(r *router.StaticRoute, id string) { r.ID = id }

func parseRoute4(p *page) router.StaticRoute {
	mask := p.addr("SRouteSubnetMask", p.input("SRouteSubnetMask"))
	return router.StaticRoute{
		Destination: p.prefix("SRouteDestAddr", p.input("SRouteDestAddr"), maskBits(mask)),
		Gateway:     p.gateway(),
		Interface:   p.routeInterfaces4().selected().name,
		Metric:      p.atoi("SRouteMetric", p.input("SRouteMetric")),
	}
}

func parseRoute6(p *page) router.StaticRoute {
	return router.StaticRoute{
		Destination: p.prefix("SRouteDestAddr", p.input("SRouteDestAddr"), p.atoi("SRouteSubnetMask", p.input("SRouteSubnetMask"))),
		Gateway:     p.gateway(),
		Interface:   p.options("routeIfNameIndex", interfaceName).selected().name,
	}
}

func (p *page) gateway() netip.Addr {
	s := p.input("SRouteGatewayAddr")
	if s == "" {
		return netip.Addr{}
	}
	if a := p.addr("SRouteGatewayAddr", s); !a.IsUnspecified() {
		return a
	}
	return netip.Addr{}
}

func (p *page) prefix(what, addr string, bits int) netip.Prefix {
	n := netip.PrefixFrom(p.addr(what, addr), bits)
	if !n.IsValid() {
		p.fail("%s is not a network", what)
	}
	return n
}

var routeInterfaceRe = regexp.MustCompile(`intf_select_idx\s*=\s*"(\d+)"`)

// routeInterfaces4 reads the interfaces from the script that lists them.
func (p *page) routeInterfaces4() options {
	o := options{what: "SRouteInterface", page: p}
	// Both lists end with a comma.
	names, values := strings.Split(p.jsVar("wanIntf_text"), ","), strings.Split(p.jsVar("wanIntf_value"), ",")
	selected := p.atoi("intf_select_idx", p.find(routeInterfaceRe, "intf_select_idx"))
	if len(names) != len(values) || len(names) < 2 {
		p.fail("the interfaces cannot be recognised")
		return o
	}
	for i := range len(names) - 1 {
		o.add(values[i], names[i], interfaceName, i == selected)
	}
	return o
}

func routeForm4(c dialogChange[router.StaticRoute]) (url.Values, error) {
	r, p := c.after, c.dialog
	iface, err := p.routeInterfaces4().value("interface", r.Interface)
	if err != nil {
		return nil, err
	}
	dest := r.Destination.Addr().As4()
	if dest[0] == 0 || dest[0] == 127 || dest[0] > 223 || dest[3] == 255 {
		return nil, fmt.Errorf("the router does not accept %s as a destination", r.Destination)
	}
	gateway := ""
	if r.Gateway.IsValid() {
		if b := r.Gateway.As4(); b[0] == 0 || b[0] == 127 || b[0] > 223 || b[3] == 0 || b[3] == 255 {
			return nil, fmt.Errorf("%s is not a valid gateway", r.Gateway)
		}
		gateway = r.Gateway.String()
	}
	if r.Metric < 0 || r.Metric > maxMetric {
		return nil, fmt.Errorf("the metric must be from 0 to %d", maxMetric)
	}
	form, err := routeForm(c, gateway)
	if err != nil {
		return nil, err
	}
	form.Set("SRouteSubnetMask", bitsMask(r.Destination.Bits()).String())
	form.Set("SRouteMetric", strconv.Itoa(r.Metric))
	form.Set("SRouteInterface", iface)
	return form, nil
}

func routeForm6(c dialogChange[router.StaticRoute]) (url.Values, error) {
	r := c.after
	iface, err := c.dialog.options("routeIfNameIndex", interfaceName).value("interface", r.Interface)
	switch {
	case err != nil:
		return nil, err
	case !r.Gateway.IsValid():
		return nil, errors.New("the router needs a gateway for IPv6 routes")
	case r.Gateway.IsMulticast(), r.Gateway.IsLoopback(), r.Gateway.IsUnspecified(), r.Gateway.Zone() != "":
		return nil, fmt.Errorf("%s is not a valid gateway", r.Gateway)
	case r.Metric != 0:
		return nil, errors.New("the router has no metric for IPv6 routes")
	}
	form, err := routeForm(c, r.Gateway.String())
	if err != nil {
		return nil, err
	}
	form.Set("SRouteSubnetMask", strconv.Itoa(r.Destination.Bits()))
	form.Set("Route_IfName_Index", iface)
	return form, nil
}

// routeForm returns the fields that both dialogs have.
func routeForm(c dialogChange[router.StaticRoute], gateway string) (url.Values, error) {
	index := c.dialog.input("editnum")
	if c.before != nil && index != strconv.Itoa(c.before.index) {
		c.dialog.fail("the dialog edits another route")
	}
	if slices.ContainsFunc(c.others, func(x router.StaticRoute) bool {
		return x.Destination == c.after.Destination && x.Metric == c.after.Metric
	}) {
		return nil, fmt.Errorf("there is already a route to %s with the same metric", c.after.Destination)
	}
	return url.Values{
		"delnum":            {"NULL"},
		"editnum":           {index},
		"EditFlag":          {"1"},
		"SRouteDestAddr":    {c.after.Destination.Addr().String()},
		"SRouteGatewayAddr": {gateway},
		"RouteActive":       {"Yes"},
	}, nil
}

// staticRouteEditor implements router.Editor on the lists of both protocols.
type staticRouteEditor struct {
	writer
	v4, v6 dialogEditor[router.StaticRoute]
}

func newStaticRouteEditor(w writer) staticRouteEditor {
	return staticRouteEditor{w, dialogEditor[router.StaticRoute]{w, routes4}, dialogEditor[router.StaticRoute]{w, routes6}}
}

// Limits returns those of each protocol, which are the same.
func (s staticRouteEditor) Limits(ctx context.Context) (any, error) { return s.v4.Limits(ctx) }

func (s staticRouteEditor) List(ctx context.Context) ([]router.StaticRoute, error) {
	v4, err := s.v4.List(ctx)
	if err != nil {
		return nil, err
	}
	v6, err := s.v6.List(ctx)
	if err != nil {
		return nil, err
	}
	return append(v4, v6...), nil
}

func (s staticRouteEditor) Check(ctx context.Context, e router.Edit[router.StaticRoute]) error {
	ed, err := s.pick(ctx, e)
	if err != nil {
		return err
	}
	return ed.Check(ctx, e)
}

func (s staticRouteEditor) Apply(ctx context.Context, e router.Edit[router.StaticRoute]) error {
	ed, err := s.pick(ctx, e)
	if err != nil {
		return err
	}
	return ed.Apply(ctx, e)
}

// pick checks what does not depend on the protocol and returns the list to edit.
func (s staticRouteEditor) pick(ctx context.Context, e router.Edit[router.StaticRoute]) (ed dialogEditor[router.StaticRoute], err error) {
	r := e.Before
	if e.After != nil {
		r = e.After
	}
	if r == nil {
		return ed, errEmptyEdit
	}
	ed = s.v6
	if r.Destination.Addr().Is4() {
		ed = s.v4
	}
	if e.After == nil {
		return ed, nil
	}
	if !r.Destination.IsValid() || r.Destination != r.Destination.Masked() {
		return ed, fmt.Errorf("%s is not a network: did you mean %s?", r.Destination, r.Destination.Masked())
	}
	if r.Destination.Addr().Is4In6() || r.Destination.Addr().IsMulticast() || r.Destination.Addr().IsLoopback() {
		return ed, fmt.Errorf("the router does not accept %s as a destination", r.Destination)
	}
	if r.Gateway.IsValid() && r.Gateway.Is4() != r.Destination.Addr().Is4() {
		return ed, errors.New("the gateway and the destination must be of the same protocol")
	}
	if e.Before != nil && e.Before.Destination.Addr().Is4() != r.Destination.Addr().Is4() {
		return ed, errors.New("a route cannot change between IPv4 and IPv6: add another one")
	}
	// Both an edit that covers the LAN and one that takes a part of it could
	// make the router unreachable.
	addrs, networks, err := s.ownNetworks(ctx, r.Destination.Addr().Is4())
	if err != nil {
		return ed, err
	}
	for _, n := range networks {
		if n.Overlaps(r.Destination) {
			return ed, fmt.Errorf("%s covers the LAN, %s: it would cut the access to the router", r.Destination, n)
		}
	}
	if slices.Contains(addrs, r.Gateway) {
		return ed, errors.New("the gateway cannot be the router itself")
	}
	return ed, nil
}

// ownNetworks returns the addresses of the router and the networks of the LAN.
func (s staticRouteEditor) ownNetworks(ctx context.Context, v4 bool) (addrs []netip.Addr, networks []netip.Prefix, err error) {
	if v4 {
		p, err := s.page(ctx, "sysinfo.cgi")
		if err != nil {
			return nil, nil, err
		}
		a := p.addr("lanIpAddr", p.jsVar("lanIpAddr"))
		mask := p.addr("lanSubnetMask", p.jsVar("lanSubnetMask"))
		return []netip.Addr{a}, []netip.Prefix{p.prefix("LAN", a.String(), maskBits(mask)).Masked()}, p.err
	}
	p, err := s.page(ctx, lan6Page)
	if err != nil {
		return nil, nil, err
	}
	networks = []netip.Prefix{netip.MustParsePrefix("fe80::/10")}
	// The page does not have the prefix length, which is always 64 with the
	// automatic configuration that devices use.
	for _, name := range []string{"ipv6ulaAddrStr", "ipv6GlobalAddrStr"} {
		s, _, _ := strings.Cut(p.jsVar(name), "/")
		if s == "" {
			continue
		}
		if a := p.addr(name, s); !a.IsUnspecified() {
			addrs = append(addrs, a)
			networks = append(networks, p.prefix(name, s, 64).Masked())
		}
	}
	return addrs, networks, p.err
}

// maskBits returns the length of a netmask such as 255.255.255.0, or -1.
func maskBits(mask netip.Addr) int {
	if !mask.Is4() {
		return -1
	}
	for bits := range 33 {
		if bitsMask(bits) == mask {
			return bits
		}
	}
	return -1
}

func bitsMask(bits int) netip.Addr {
	p, _ := netip.AddrFrom4([4]byte{255, 255, 255, 255}).Prefix(bits)
	return p.Addr()
}
