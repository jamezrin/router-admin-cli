package cli

import (
	"context"
	"net/netip"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// fakeLeases is an editable list of leases with its switch.
type fakeLeases struct {
	items []router.StaticLease
	saved []router.Edit[router.StaticLease]
	on    fakeSwitch
}

func (f *fakeLeases) List(context.Context) ([]router.StaticLease, error) { return f.items, nil }

func (f *fakeLeases) Check(context.Context, router.Edit[router.StaticLease]) error { return nil }

func (f *fakeLeases) Apply(_ context.Context, e router.Edit[router.StaticLease]) error {
	f.saved = append(f.saved, e)
	var out []router.StaticLease
	for _, l := range f.items {
		if e.Before == nil || l != *e.Before {
			out = append(out, l)
		}
	}
	if e.After != nil {
		out = append(out, *e.After)
	}
	f.items = out
	return nil
}

type fakeSwitch struct {
	router.StaticDHCP
	writes int
}

func (s *fakeSwitch) Get(context.Context) (router.StaticDHCP, error) { return s.StaticDHCP, nil }

func (s *fakeSwitch) Check(context.Context, router.Edit[router.StaticDHCP]) error { return nil }

func (s *fakeSwitch) Apply(_ context.Context, e router.Edit[router.StaticDHCP]) error {
	s.StaticDHCP = *e.After
	s.writes++
	return nil
}

func withLeases() *fakeDriver {
	return &fakeDriver{leases: &fakeLeases{items: []router.StaticLease{
		{ID: "1", MAC: "02:00:00:00:00:aa", IP: netip.MustParseAddr("192.168.1.40"), Enabled: true},
	}}}
}

const switchedOff = "ignores all static leases"

func TestLeaseAdd(t *testing.T) {
	d := withLeases()
	args := []string{"leases", "add", "--mac", "02-00-00-00-00-BB", "--ip", "192.168.1.41", "-y"}
	out, err := runOn(t, d, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "+ 02:00:00:00:00:bb always gets 192.168.1.41, enabled\n") || !strings.Contains(out, switchedOff) {
		t.Errorf("got %q", out)
	}
	want := router.StaticLease{MAC: "02:00:00:00:00:bb", IP: netip.MustParseAddr("192.168.1.41"), Enabled: true}
	if len(d.leases.saved) != 1 || *d.leases.saved[0].After != want {
		t.Errorf("saved %+v", d.leases.saved)
	}

	d = withLeases()
	d.leases.on.Enabled = true
	if out, err := runOn(t, d, args...); err != nil || strings.Contains(out, switchedOff) {
		t.Errorf("switch on: got %q, %v", out, err)
	}
}

func TestLeaseChanges(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string // the lease afterwards, empty if removed
	}{
		"edit by mac":   {[]string{"edit", "02:00:00:00:00:AA", "--ip", "192.168.1.42"}, "02:00:00:00:00:aa 192.168.1.42 on"},
		"edit by ip":    {[]string{"edit", "192.168.1.40", "--mac", "02:00:00:00:00:cc"}, "02:00:00:00:00:cc 192.168.1.40 on"},
		"disable by id": {[]string{"disable", "1"}, "02:00:00:00:00:aa 192.168.1.40 off"},
		"rm":            {[]string{"rm", "1"}, ""},
	} {
		d := withLeases()
		if _, err := runOn(t, d, append([]string{"leases", "--yes"}, tc.args...)...); err == nil {
			t.Errorf("%s: --yes accepted before the subcommand", name)
		}
		if _, err := runOn(t, d, append(append([]string{"leases"}, tc.args...), "--yes")...); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := ""
		for _, l := range d.leases.items {
			got += l.MAC + " " + l.IP.String() + " " + onOff(l.Enabled)
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestLeaseSwitch(t *testing.T) {
	d := withLeases()
	for _, step := range []struct {
		args   []string
		writes int
		on, ok bool
	}{
		{[]string{"on", "--dry-run"}, 0, false, true},
		{[]string{"on"}, 0, false, false}, // no confirmation
		{[]string{"maybe", "--yes"}, 0, false, false},
		{[]string{"off", "--yes"}, 0, false, true}, // already off
		{[]string{"on", "--yes"}, 1, true, true},
		{[]string{"off", "--yes"}, 2, false, true},
	} {
		_, err := runOn(t, d, append([]string{"leases", "switch"}, step.args...)...)
		if (err == nil) != step.ok || d.leases.on.writes != step.writes || d.leases.on.Enabled != step.on {
			t.Errorf("%v: err %v, state %+v", step.args, err, d.leases.on)
		}
	}
}

func TestLeaseListShowsSwitch(t *testing.T) {
	out, err := runOn(t, withLeases(), "leases")
	if err != nil || !strings.Contains(out, switchedOff) {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestReadOnlyLeases(t *testing.T) {
	if _, _, err := run(t, "leases", "rm", "1", "--yes"); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("got %v", err)
	}
}

func TestUnusualLeases(t *testing.T) {
	d := &fakeDriver{leases: &fakeLeases{items: []router.StaticLease{
		{ID: "1", MAC: "02:00:00:00:00:01 02:00:00:00:00:02", IP: netip.MustParseAddr("192.168.1.5"), Enabled: true},
		{ID: "2", DUID: "0001ab", Enabled: true},
		{ID: "3", Name: "tv", Enabled: true},
	}}}
	out, err := runOn(t, d, "leases")
	if err != nil || !strings.Contains(out, "DUID") || !strings.Contains(out, "0001ab") {
		t.Errorf("got %q, %v", out, err)
	}
	for key, want := range map[string]string{
		"02:00:00:00:00:02": "always gets 192.168.1.5, disabled",
		"0001ab":            "0001ab has no reserved address, disabled",
		"tv":                "tv has no reserved address, disabled",
	} {
		if out, err := runOn(t, d, "leases", "disable", key, "--dry-run"); err != nil || !strings.Contains(out, want) {
			t.Errorf("%s: got %q, %v, want %q", key, out, err, want)
		}
	}
}
