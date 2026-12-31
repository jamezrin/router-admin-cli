package mitrastar

import (
	"context"
	"fmt"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) stations(ctx context.Context) ([]router.Station, error) {
	nets, err := d.allNetworks(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.Station
	for _, n := range nets {
		if !n.Enabled {
			continue
		}
		name := n.band.stationPage + ".cgi"
		if n.index > 0 {
			name = fmt.Sprintf("%s%d.cgi", n.band.stationPage, n.index)
		}
		p, err := d.page(ctx, name)
		if err != nil {
			return nil, err
		}
		if !p.has("mac_table") {
			p.fail("station table not found")
		}
		// The two bands spell the rate id differently.
		rate, sfx := "PHY_RATE_Value", n.band.stationSuffix
		if sfx != "" {
			rate = "PHY_RATE"
		}
		for i := 1; p.has(fmt.Sprintf("Sta_Info_MAC_Address%s_%d", sfx, i)); i++ {
			out = append(out, router.Station{
				MAC:      mac(p.text(fmt.Sprintf("Sta_Info_MAC_Address%s_%d", sfx, i))),
				IP:       optionalAddr(p.optional(fmt.Sprintf("Sta_Info_IP_Address%s_%d", sfx, i))),
				SSID:     n.SSID,
				Radio:    n.Radio,
				Band:     n.Band,
				RateMbps: int(p.int(fmt.Sprintf("Sta_Info_%s%s_%d", rate, sfx, i))),
				RSSIDBm:  int(p.int(fmt.Sprintf("Sta_Info_RSSI_VALUE%s_%d", sfx, i))),
			})
		}
		if p.err != nil {
			return nil, p.err
		}
	}
	return out, nil
}
