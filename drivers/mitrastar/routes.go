package mitrastar

import (
	"context"
	"net/netip"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) routes(ctx context.Context) ([]router.Route, error) {
	p, err := d.page(ctx, "current.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.Route
	// The cells repeat the id of the first one, so go by position.
	for _, c := range p.rows("MLG_DestinationIP_CurrentRoute_text") {
		if len(c) != 5 {
			p.fail("route has %d fields instead of 5", len(c))
			break
		}
		r := router.Route{
			Destination: p.addr("route destination", c[1]),
			Gateway:     p.addr("route gateway", c[2]),
			Netmask:     p.addr("route netmask", c[3]),
			Interface:   c[4],
		}
		if r.Gateway.IsUnspecified() {
			r.Gateway = netip.Addr{}
		}
		out = append(out, r)
	}
	return out, p.err
}
