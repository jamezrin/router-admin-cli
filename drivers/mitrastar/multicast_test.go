package mitrastar

import (
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func TestMulticastAndRIP(t *testing.T) {
	t.Parallel()
	igmp := pick[router.Reader[multicast]]("multicast")
	on := multicast{IGMP: true, Snooping: true, QuickLeave: true}
	equal(t, get(t, igmp(saved(t, nil))), on)
	f := newFakeRouter(t)
	if err := saveSetting(t, igmp(open(t, f)), func(m *multicast) { m.QuickLeave = false }); err != nil {
		t.Error(err)
	}
	wantPosted(t, f.lan[lanSetupPage], untouchedLAN, map[string]string{"igmp_quickleave_act_h": "0"})
	drivertest.RunSetting(t, suite, igmp, drivertest.Edits[multicast]{
		Valid: map[string]router.Edit[multicast]{"off": {Before: &on, After: &multicast{}}},
		Stale: router.Edit[multicast]{Before: &multicast{}, After: &on},
	})

	routes := pick[router.Reader[rip]]("rip")
	off := rip{Direction: "off", Version: 1}
	equal(t, get(t, routes(saved(t, nil))), off)
	f = newFakeRouter(t)
	if err := saveSetting(t, routes(open(t, f)), func(r *rip) { r.Direction, r.Version = "in", 2 }); err != nil {
		t.Error(err)
	}
	wantPosted(t, f.lan[lanSetupPage], untouchedLAN, map[string]string{"lan_RIP": "RIP2", "lan_RIP_Dir": "IN Only"})
	drivertest.RunSetting(t, suite, routes, drivertest.Edits[rip]{
		Valid: map[string]router.Edit[rip]{"both": {Before: &off, After: &rip{"both", 2}}},
		Stale: router.Edit[rip]{Before: &rip{"in", 1}, After: &off},
		Refused: map[string]drivertest.Refusal[rip]{
			"version":   {Edit: router.Edit[rip]{Before: &off, After: &rip{"in", 3}}, Want: "RIP version 3"},
			"direction": {Edit: router.Edit[rip]{Before: &off, After: &rip{"up", 1}}, Want: "RIP direction"},
		},
	})
}

// saveSetting changes a setting that may be untested.
func saveSetting[T any](t *testing.T, r router.Reader[T], change func(*T)) error {
	t.Helper()
	s := r.(router.Setting[T])
	before := get[T](t, s)
	after := before
	change(&after)
	return router.SaveSetting(t.Context(), s, router.Edit[T]{Before: &before, After: &after})
}
