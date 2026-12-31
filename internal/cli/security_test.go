package cli

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// memoryList is an editable list whose changes have a given impact.
type memoryList[T router.Item[T]] struct {
	items  []T
	impact router.Impact
}

func (l *memoryList[T]) List(context.Context) ([]T, error) { return slices.Clone(l.items), nil }

func (l *memoryList[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (l *memoryList[T]) Impact(context.Context, router.Edit[T]) (router.Impact, error) {
	return l.impact, nil
}

func (l *memoryList[T]) Apply(_ context.Context, e router.Edit[T]) error {
	at := len(l.items)
	if e.Before != nil {
		at = slices.Index(l.items, *e.Before)
		l.items = slices.Delete(l.items, at, at+1)
	}
	if e.After != nil {
		l.items = slices.Insert(l.items, at, *e.After)
	}
	return nil
}

// memorySetting is an editable setting whose changes have a given impact.
type memorySetting[T any] struct {
	value  T
	impact router.Impact
}

func (s *memorySetting[T]) Get(context.Context) (T, error) { return s.value, nil }

func (s *memorySetting[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (s *memorySetting[T]) Impact(context.Context, router.Edit[T]) (router.Impact, error) {
	return s.impact, nil
}

func (s *memorySetting[T]) Apply(_ context.Context, e router.Edit[T]) error {
	s.value = *e.After
	return nil
}

type fakeSecurity struct {
	firewall memorySetting[router.Firewall]
	dos      memorySetting[router.DoSProtection]
	mode     memorySetting[router.MACFilterMode]
	filters  memoryList[router.MACFilter]
	parental memoryList[router.ParentalRule]
	ipv6     memoryList[router.IPv6Port]
}

func newFakeSecurity() *fakeSecurity {
	f := &fakeSecurity{}
	f.firewall.value.Enabled = true
	f.dos.value = router.DoSProtection{TCP: 500, UDP: 5000, ICMP: 5, Log: true}
	f.mode.value.Mode = router.FilterDeny
	f.filters.items = []router.MACFilter{{ID: "3", MAC: "02:00:00:00:00:aa", Interface: "LAN", Direction: router.FilterIn, Enabled: true}}
	f.parental.items = []router.ParentalRule{{ID: "1", Name: "tablet", MAC: "02:00:00:00:00:aa", Days: router.Monday, From: 60, To: 120}}
	f.ipv6.items = []router.IPv6Port{{ID: "1.1", Name: "web", Protocol: router.TCP, Target: netip.MustParseAddr("2001:db8::50"),
		Ports: router.PortRange{From: 443, To: 443}, Action: router.FirewallAllow, Enabled: true}}
	return f
}

func (f *fakeSecurity) driver() *fakeDriver {
	return &fakeDriver{security: router.Security{
		Firewall: &f.firewall, DoS: &f.dos, MACFilterMode: &f.mode, MACFilters: &f.filters, Parental: &f.parental, IPv6Ports: &f.ipv6,
	}}
}

func TestSecurityTables(t *testing.T) {
	for command, want := range map[string][]string{
		"firewall":         {"Firewall  on"},
		"firewall dos":     {"TCP packets/s   500", "DoS protection  off"},
		"firewall filters": {"3   02:00:00:00:00:aa  LAN        in         yes", "filter mode: deny (the devices listed are blocked)"},
		"parental":         {"1   tablet  02:00:00:00:00:aa  mon   01:00  02:00"},
		"parental --json":  {`"days": "mon"`, `"from": "01:00"`},
		"ports ipv6":       {"1.1  web   allow   TCP       443    2001:db8::50  from the internet  yes"},
	} {
		out, err := runOn(t, newFakeSecurity().driver(), strings.Fields(command)...)
		for _, w := range want {
			if err != nil || !strings.Contains(out, w) {
				t.Errorf("%s: got %q, %v, want %q", command, out, err, w)
			}
		}
	}
}

func TestSecurityChanges(t *testing.T) {
	f := newFakeSecurity()
	for _, step := range []struct{ command, want string }{
		{"firewall off", "- firewall: on\n+ firewall: off\n"},
		{"firewall on", "+ firewall: on\n"},
		{"firewall dos on", "+ DoS protection: on"},
		{"firewall dos limits --tcp 600 --log=false", "on, at most 600 TCP, 5000 UDP and 5 ICMP packets per second, ICMP redirect off, log off\n"},
		{"firewall filters mode off", "+ filter mode: off (the filters have no effect)\n"},
		{"firewall filters add --mac 02-00-00-00-00-BB", "+ 02:00:00:00:00:bb on LAN, direction in, enabled\n"},
		{"firewall filters edit 3 --direction both", "+ 02:00:00:00:00:aa on LAN, direction both, enabled\n"},
		{"firewall filters disable 3", "both, disabled\n"},
		{"firewall filters rm 3", "- 02:00:00:00:00:aa"},
		{"parental add --device 02:00:00:00:00:bb --days mon-fri --from 22:00 --to 23:59", "+ 0200000000bb: 02:00:00:00:00:bb is blocked mon-fri from 22:00 to 23:59\n"},
		{"parental rm tablet", "- tablet"},
		{"ports ipv6 add --name dns --protocol both --target any --port 53", "+ dns: allow TCP+UDP port 53 of every device, enabled\n"},
		{"ports ipv6 edit web --port 8000-8001", "+ web: allow TCP port 8000-8001 of 2001:db8::50, enabled\n"},
		{"ports ipv6 disable web", "+ web: allow TCP port 8000-8001 of 2001:db8::50, disabled\n"},
		{"ports ipv6 rm web", "- web"},
	} {
		out, err := runOn(t, f.driver(), append(strings.Fields(step.command), "--yes")...)
		if err != nil || !strings.Contains(out, step.want) || !strings.Contains(out, "The router confirms") {
			t.Errorf("%s: got %q, %v, want %q", step.command, out, err, step.want)
		}
	}
}

func TestSecurityBadFlags(t *testing.T) {
	for command, want := range map[string]string{
		"parental add --device x --from 1:00 --to 2:00":                              "--device",
		"parental add --device 02:00:00:00:00:bb --days noday --from 1:00 --to 2:00": "--days",
		"parental add --device 02:00:00:00:00:bb --from 25:00 --to 2:00":             "--from",
		"parental add --device 02:00:00:00:00:bb --from 1:00 --to 24:00":             "--to",
		"firewall filters mode maybe":                                                "invalid argument",
		"firewall filters edit 3":                                                    "at least one",
		"firewall dos limits":                                                        "at least one",
		"ports ipv6 add --name a --port 1":                                           "target",
		"ports ipv6 add --name a --port 1 --target web":                              "--target",
	} {
		_, err := runOn(t, newFakeSecurity().driver(), append(strings.Fields(command), "--yes")...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", command, err, want)
		}
	}
}

func TestSecurityLockoutNeedsMoreThanYes(t *testing.T) {
	f := newFakeSecurity()
	f.filters.impact = router.Impact{Warning: "blocks you", Lockout: true}
	if out, err := runOn(t, f.driver(), "firewall", "filters", "rm", "3", "--yes"); err == nil || !strings.Contains(out, "blocks you") || len(f.filters.items) != 1 {
		t.Errorf("got %q, %v", out, err)
	}
}
