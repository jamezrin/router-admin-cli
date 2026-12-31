package mitrastar

import (
	"context"
	"fmt"

	"github.com/jamezrin/router-admin-cli/router"
)

// network is an SSID with its index on its band, where 0 is the main one.
type network struct {
	router.WiFiNetwork
	band  band
	index int
}

func (d device) allNetworks(ctx context.Context) ([]network, error) {
	status, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return nil, err
	}
	var out []network
	for _, b := range bands {
		on := status.text(b.status) == "On"
		out = append(out, network{router.WiFiNetwork{
			ID: b.radio + "-0", SSID: status.text(b.ssid), Radio: b.radio, Band: b.name, Enabled: on, Security: status.text(b.security),
		}, b, 0})

		p, err := d.page(ctx, b.morePage)
		if err != nil {
			return nil, err
		}
		// The router always lists the guest networks, even if they are off.
		if !p.has(fmt.Sprintf("SSID_MoreAP%s_1", b.moreSuffix)) {
			p.fail("no guest networks found")
		}
		i := 1
		for ; p.has(fmt.Sprintf("SSID_MoreAP%s_%d", b.moreSuffix, i)); i++ {
			icon := p.attr(fmt.Sprintf("Active_status_icon%s_%d", b.moreSuffix, i), "src")
			out = append(out, network{router.WiFiNetwork{
				ID:       fmt.Sprintf("%s-%d", b.radio, i),
				SSID:     p.text(fmt.Sprintf("SSID_MoreAP%s_%d", b.moreSuffix, i)),
				Radio:    b.radio,
				Band:     b.name,
				Enabled:  on && iconOn(icon),
				Security: p.text(fmt.Sprintf("AuthMode_MoreAP%s_%d", b.moreSuffix, i)),
			}, b, i})
		}
		if n := d.profile.ssidsPerBand; n != 0 && i != n {
			p.fail("found %d networks instead of %d", i, n)
		}
		if p.err != nil {
			return nil, p.err
		}
	}
	return out, status.err
}

func (d device) networks(ctx context.Context) ([]router.WiFiNetwork, error) {
	all, err := d.allNetworks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]router.WiFiNetwork, len(all))
	for i, n := range all {
		out[i] = n.WiFiNetwork
	}
	return out, nil
}
