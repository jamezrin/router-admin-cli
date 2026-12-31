package mitrastar

import (
	"context"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) sessions(ctx context.Context) ([]router.ClientSessions, error) {
	p, err := d.page(ctx, "traffic_nat.cgi")
	if err != nil {
		return nil, err
	}
	total := p.text("TrafficStatus_NAT_Total") // "Total : 12", in the last row
	var out []router.ClientSessions
	for _, c := range p.rows("NAT_NumberofOpenSession_Text") {
		if len(c) == 1 && c[0] == total {
			break
		}
		if len(c) != 4 {
			p.fail("NAT session row has %d fields instead of 4", len(c))
			break
		}
		out = append(out, router.ClientSessions{
			Name:     c[0],
			IP:       p.addr("NAT session client", c[1]),
			MAC:      mac(c[2]),
			Sessions: p.atoi("NAT session count", c[3]),
		})
	}
	if _, n, _ := strings.Cut(total, ":"); p.atoi("NAT session total", clean(n)) > 0 && len(out) == 0 {
		p.fail("no devices found, but the total is %s", clean(n))
	}
	return out, p.err
}
