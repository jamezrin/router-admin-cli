package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestRoutes(t *testing.T) {
	equal(t, list(t, saved(t, nil).Network.Routes), []router.Route{
		{Destination: ip("0.0.0.0"), Netmask: ip("0.0.0.0"), Gateway: ip("203.0.113.254"), Interface: "Internet"},
		{Destination: ip("198.51.100.0"), Netmask: ip("255.255.255.224"), Gateway: ip("203.0.113.4"), Interface: "VoIP_interface"},
		{Destination: ip("192.0.2.7"), Netmask: ip("255.255.255.255"), Interface: "IPTV_interface"},
	})
}

func TestChangedRoutesFail(t *testing.T) {
	good := fixture(t, "current.cgi.html")
	for name, page := range map[string]string{
		"other page":   "<html></html>",
		"missing cell": strings.Replace(good, `<td class="table_font"><span id="MLG_Interface_CurrentRoute_1">VoIP_interface</span></td>`, "", 1),
		"bad address":  strings.Replace(good, "198.51.100.0", "somewhere", 1),
	} {
		if got, err := saved(t, map[string]string{"current.cgi": page}).Network.Routes.List(t.Context()); err == nil {
			t.Errorf("%s: got %v, want an error", name, got)
		}
	}
}
