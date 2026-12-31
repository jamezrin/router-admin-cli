package mitrastar

import (
	"context"
	"io"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

// fetchFunc returns the page at a path. Tests replace it with saved pages.
type fetchFunc func(ctx context.Context, path string) (string, error)

// postFunc submits a form to a path.
type postFunc func(ctx context.Context, path string, form url.Values) error

// newRouter returns a read-only router if post is nil. Features are one line
// each, sorted, so that those added in parallel rarely conflict.
func newRouter(fetch fetchFunc, post postFunc, closer io.Closer) *router.Router {
	d := device{fetch}
	r := &router.Router{Closer: closer}
	r.NAT.Forwards = router.ListerFunc[router.PortForward](d.forwards)
	r.Network.Clients = router.ListerFunc[router.Client](d.clients)
	r.Network.LAN = router.ReaderFunc[router.LAN](d.lan)
	r.Network.Leases = router.ListerFunc[router.StaticLease](d.leases)
	r.Network.StaticDHCP = router.ReaderFunc[router.StaticDHCP](d.staticDHCP)
	r.Network.Traffic = router.ListerFunc[router.Traffic](d.traffic)
	r.Network.WAN = router.ListerFunc[router.WAN](d.wan)
	r.System.Status = router.ReaderFunc[router.Status](d.status)
	r.WiFi.Networks = router.ListerFunc[router.WiFiNetwork](d.networks)
	r.WiFi.Radios = router.ListerFunc[router.Radio](d.radios)
	r.WiFi.Stations = router.ListerFunc[router.Station](d.stations)
	if post != nil {
		r.NAT.Forwards = forwardEditor{d, post}
		r.Network.Leases = leaseEditor{d, post}
		r.Network.StaticDHCP = staticDHCPSwitch{d, post}
	}
	return r
}

type device struct{ fetch fetchFunc }

func (d device) page(ctx context.Context, name string) (*page, error) {
	path := "/cgi-bin/" + name
	s, err := d.fetch(ctx, path)
	if err != nil {
		return nil, err
	}
	return parsePage(name, s)
}
