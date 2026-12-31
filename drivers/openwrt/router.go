package openwrt

import (
	"slices"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// tested lists the writes tried on each release series, by the tag of the
// feature in router.Router. Point releases only fix bugs.
var tested = map[string][]string{
	"23.05": {"leases", "ports"},
	"25.12": {"leases", "ports"},
}

// newRouter lists the features, one sorted line each.
func newRouter(d device) *router.Router {
	r := &router.Router{Closer: d.client}
	r.NAT.Forwards = forwardEditor{editor[router.PortForward]{d.writer("ports")}}
	r.Network.Clients = router.ListerFunc[router.Client](d.clients)
	r.Network.LAN = router.ReaderFunc[router.LAN](d.lan)
	r.Network.Leases = leaseEditor{editor[router.StaticLease]{d.writer("leases")}}
	r.Network.Traffic = router.ListerFunc[router.Traffic](d.traffic)
	r.Network.WAN = router.ListerFunc[router.WAN](d.wan)
	r.System.Status = router.ReaderFunc[router.Status](d.status)
	r.WiFi.Networks = router.ListerFunc[router.WiFiNetwork](d.networks)
	r.WiFi.Radios = router.ListerFunc[router.Radio](d.radios)
	r.WiFi.Stations = router.ListerFunc[router.Station](d.stations)
	return r
}

// device reads a router. Features are methods of device or, if they write,
// types that embed a writer.
type device struct {
	*client
	release release
}

// writer is embedded by the features that write.
type writer struct {
	device
	tested bool
}

func (d device) writer(feature string) writer {
	return writer{d, slices.Contains(tested[d.release.series()], feature)}
}

// Tested implements router.Tester.
func (w writer) Tested() bool { return w.tested }

// release identifies the firmware.
type release struct {
	Distribution string `json:"distribution"`
	Version      string `json:"version"`
	Description  string `json:"description"`
}

// series returns, for example, "25.12" for OpenWrt 25.12.7, and nothing for
// snapshots and for systems derived from OpenWrt.
func (r release) series() string {
	i := strings.LastIndex(r.Version, ".")
	if r.Distribution != "OpenWrt" || i < 0 {
		return ""
	}
	return r.Version[:i]
}
