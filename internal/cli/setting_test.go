package cli

import (
	"context"
	"net/netip"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

type fakeSetting[T any] struct {
	value  T
	writes int
}

func (s *fakeSetting[T]) Get(context.Context) (T, error) { return s.value, nil }

func (s *fakeSetting[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (s *fakeSetting[T]) Apply(_ context.Context, e router.Edit[T]) error {
	s.value = *e.After
	s.writes++
	return nil
}

func TestNATSettings(t *testing.T) {
	upnp := &fakeSetting[router.UPnP]{value: router.UPnP{Notify: true}}
	alg := &fakeSetting[router.SIPALG]{}
	dmz := &fakeSetting[router.DMZ]{value: router.DMZ{Interface: "WAN"}}
	d := &fakeDriver{extend: func(r *router.Router) { r.NAT.UPnP, r.NAT.SIPALG, r.NAT.DMZ = upnp, alg, dmz }}
	writes := 0
	for _, step := range []struct {
		args, want string
		writes     bool
	}{
		{"upnp", "UPnP             off\nNotifications    on\nPort forwarding  off\n", false},
		{"upnp on --dry-run", "+ UPnP on (notifications on, automatic port forwarding off)", false},
		{"upnp on --port-forwarding -y", "+ UPnP on (notifications on, automatic port forwarding on)", true},
		{"upnp on -y", "Nothing to change", false},
		{"upnp on --notify=false -y", "+ UPnP on (notifications off, automatic port forwarding on)", true},
		{"upnp off -y", "+ UPnP off (notifications off, automatic port forwarding on)", true},
		{"nat sip-alg", "SIP ALG  off\n", false},
		{"nat sip-alg on -y", "+ SIP ALG on", true},
		{"nat sip-alg off -y", "+ SIP ALG off", true},
		{"dmz", "DMZ host    none\n", false},
		{"dmz set 192.168.1.50 -y", "+ DMZ host of WAN: 192.168.1.50", true},
		{"dmz", "DMZ host    192.168.1.50\n", false},
		{"dmz off -y", "+ DMZ host of WAN: none", true},
	} {
		out, err := runOn(t, d, strings.Fields(step.args)...)
		if err != nil || !strings.Contains(out, step.want) {
			t.Errorf("%s: got %q, %v, want %q", step.args, out, err, step.want)
		}
		if step.writes {
			writes++
		}
		if got := upnp.writes + alg.writes + dmz.writes; got != writes {
			t.Errorf("%s: %d writes so far, want %d", step.args, got, writes)
		}
	}
	if (dmz.value != router.DMZ{Interface: "WAN", Host: netip.Addr{}}) {
		t.Errorf("DMZ left as %+v", dmz.value)
	}
	for _, args := range []string{"dmz set nas -y", "dmz set 192.168.1.50", "dmz set -y"} {
		if _, err := runOn(t, d, strings.Fields(args)...); err == nil {
			t.Errorf("%s: no error", args)
		}
	}
	if got := upnp.writes + alg.writes + dmz.writes; got != writes {
		t.Error("a refused command wrote")
	}
}

func TestPortsMarkThoseOfUPnP(t *testing.T) {
	d := withRules()
	if out, err := runOn(t, d, "ports"); err != nil || strings.Contains(out, "UPNP") {
		t.Errorf("got %q, %v, want no UPNP column without such rules", out, err)
	}
	d.rules[1].UPnP = true
	if out, err := runOn(t, d, "ports"); err != nil || strings.Count(out, "UPNP") != 1 {
		t.Errorf("got %q, %v, want a UPNP column", out, err)
	}
}
