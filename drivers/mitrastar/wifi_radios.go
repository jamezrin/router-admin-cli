package mitrastar

import (
	"context"

	"github.com/jamezrin/router-admin-cli/router"
)

// band holds the ids and pages that differ between the two radios.
type band struct {
	name                                       router.Band
	radio                                      string // as in the names of the pages
	status, ssid, channel, mode, security, mac string
	morePage, moreSuffix                       string
	stationPage, stationSuffix                 string
}

var bands = []band{
	{
		name: router.Band24, radio: "wlan", status: "MLG_Home_Status_Value", ssid: "MLG_Home_WLAN_SSID_Value",
		channel: "MLG_Channel_Wireless_Value", mode: "MLG_Home_WLAN_Mode_Value",
		security: "MLG_Home_Security_Mode_Value", mac: "MLG_WiFi_MAC_Value",
		morePage: "wlan_moreAP.cgi", stationPage: "wlan_staionInfo_list",
	},
	{
		name: router.Band5, radio: "wlan5", status: "MLG_Home_5G_Status_Value", ssid: "MLG_Home_5G_WLAN_SSID_Value",
		channel: "MLG_Channel_5G_Wireless_Value", mode: "MLG_Home_5G_WLAN_Mode_Value",
		security: "MLG_Home_5G_Security_Mode_Value", mac: "MLG_Home_5G_WiFi_MAC_Value",
		morePage: "wlan5_moreAP.cgi", moreSuffix: "_5G",
		stationPage: "wlan5_staionInfo_list", stationSuffix: "_5G",
	},
}

func (d device) radios(ctx context.Context) ([]router.Radio, error) {
	p, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.Radio
	for _, b := range bands {
		r := router.Radio{
			Name:    b.radio,
			Band:    b.name,
			Enabled: p.text(b.status) == "On",
			Mode:    p.optional(b.mode),
			MAC:     mac(p.optional(b.mac)),
		}
		if r.Enabled {
			r.Channel = int(p.int(b.channel))
		}
		out = append(out, r)
	}
	return out, p.err
}
