package mitrastar

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func reconnected(t *testing.T, f *fakeWAN, name string) ([]router.WANReconnected, error) {
	t.Helper()
	a, err := router.Runnable(openWAN(t, f).Network.WANReconnect)
	if !errors.Is(err, router.ErrUntested) {
		t.Fatalf("got %v, want ErrUntested", err)
	}
	var out []router.WANReconnected
	err = router.Run(t.Context(), a, router.WANReconnect{Name: name}, func(v router.WANReconnected) { out = append(out, v) })
	return out, err
}

func TestWANReconnect(t *testing.T) {
	f := newFakeWAN(t)
	got, err := reconnected(t, f, "")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, got, []router.WANReconnected{{Name: "Internet", Before: ip("203.0.113.1"), After: ip("203.0.113.77")}})
	wantForm(t, f, wanCountersPage, map[string]string{"resetflag": "1", "pppreset": "ppp0"})
}

func TestWANReconnectNotSeen(t *testing.T) {
	f := newFakeWAN(t)
	f.ignore = true
	if got, err := reconnected(t, f, "internet"); err == nil || len(got) != 0 || len(f.forms) != 1 {
		t.Errorf("got %v, %v after %d writes, want an error after one", got, err, len(f.forms))
	}
	// The same address again: only the uptime tells.
	a := wanReconnect{writer{device: device{fetch: newRouterPages(t, map[string]string{"8 days: 13 hours: 27 minutes: 42 seconds": "12 seconds"})}}}
	if !a.restarted(t.Context(), pppSession{"ppp0", "Internet", 3600}) || a.restarted(t.Context(), pppSession{"ppp0", "Internet", 5}) {
		t.Error("a shorter uptime means that it restarted")
	}
}

// newRouterPages fetches the pages of a fakeWAN with some text replaced.
func newRouterPages(t *testing.T, replace map[string]string) fetchFunc {
	f := newFakeWAN(t)
	for old, text := range replace {
		for name := range f.pages {
			f.pages[name] = strings.ReplaceAll(f.pages[name], old, text)
		}
	}
	return func(_ context.Context, path string) (string, error) {
		return f.pages[strings.TrimPrefix(path, "/cgi-bin/")], nil
	}
}

func TestWANReconnectAction(t *testing.T) {
	drivertest.RunAction(t, suite, func(r *router.Router) router.Action[router.WANReconnect, router.WANReconnected] {
		return r.Network.WANReconnect
	},
		drivertest.Inputs[router.WANReconnect]{
			Valid: map[string]router.WANReconnect{"only one": {}, "by name": {Name: "internet"}},
			Refused: map[string]drivertest.RefusedInput[router.WANReconnect]{
				"not PPP": {In: router.WANReconnect{Name: "VoIP_interface"}, Want: "choose the connection to restart: Internet"},
			},
		})
}
