package mitrastar

import (
	"context"
	"net/url"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const managementPage = "mhs_management.cgi"

// reboot implements router.Action.
type reboot struct{ writer }

var _ router.Impacter[router.None] = reboot{}

func (r reboot) Impact(context.Context, router.None) (router.Impact, error) {
	return router.Impact{
		Warning: "The router restarts. Internet, WiFi, phone and TV stop for some minutes",
		// Checking too early would find the router still up. Its own page
		// waits for 55 seconds.
		Reconnect: &router.Reconnect{Delay: 55 * time.Second, Timeout: 5 * time.Minute},
	}, nil
}

// Check makes sure of the word that tells a reboot from a factory reset: both
// are sent to the same page with the same restoreFlag.
func (r reboot) Check(ctx context.Context, _ router.None) error {
	_, err := r.pageWith(ctx, managementPage, `submitSave: "restart"`)
	return err
}

func (r reboot) Run(ctx context.Context, _ router.None, _ func(router.None)) error {
	return r.post(ctx, "/cgi-bin/"+managementPage, url.Values{
		"restoreFlag": {"1"},
		"submitSave":  {"restart"},
	})
}
