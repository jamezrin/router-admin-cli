package mitrastar

import (
	"context"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

const upnpPage = "upnp.cgi"

func (d device) upnp(ctx context.Context) (router.UPnP, error) {
	p, err := d.page(ctx, upnpPage)
	if err != nil {
		return router.UPnP{}, err
	}
	return router.UPnP{
		Enabled:        p.radio("enblUpnp"),
		Notify:         p.radio("enblUpnpNotify"),
		PortForwarding: p.radio("enblUpnpPortForward"),
	}, p.err
}

func newUPnPSetting(w writer) router.Setting[router.UPnP] {
	return setting[router.UPnP]{writer: w, name: upnpPage, read: w.upnp, form: func(_ context.Context, _, after router.UPnP) (url.Values, error) {
		return url.Values{
			"upnpFlag":            {"1"},
			"UPnP_auto":           {bit(after.Enabled)}, // the page keeps both equal
			"enblUpnp":            {bit(after.Enabled)},
			"enblUpnpNotify":      {bit(after.Notify)},
			"enblUpnpPortForward": {bit(after.PortForwarding)},
		}, nil
	}}
}
