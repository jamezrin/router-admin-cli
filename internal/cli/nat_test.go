package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// natDriver is a fakeDriver with NAT settings.
type natDriver struct {
	fakeDriver
	settings fakeNAT
}

func (d *natDriver) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	r, err := d.fakeDriver.Open(ctx, e, c)
	r.NAT.Settings = &d.settings
	return r, err
}

type fakeNAT struct {
	router.NATSettings
	writes int
}

func (f *fakeNAT) Get(context.Context) (router.NATSettings, error) { return f.NATSettings, nil }

func (f *fakeNAT) Check(context.Context, router.Edit[router.NATSettings]) error { return nil }

func (f *fakeNAT) Apply(_ context.Context, e router.Edit[router.NATSettings]) error {
	f.NATSettings = *e.After
	f.writes++
	return nil
}

func TestNATSet(t *testing.T) {
	d := &natDriver{}
	for _, step := range []struct {
		args   []string
		writes int
		on, ok bool
	}{
		{[]string{"--loopback", "on", "--dry-run"}, 0, false, true},
		{[]string{"--loopback", "on"}, 0, false, false}, // no confirmation
		{[]string{"--loopback", "maybe", "--yes"}, 0, false, false},
		{[]string{"--yes"}, 0, false, false},
		{[]string{"--loopback", "off", "--yes"}, 0, false, true}, // already off
		{[]string{"--loopback", "on", "--yes"}, 1, true, true},
	} {
		_, err := runOn(t, d, append([]string{"nat", "set"}, step.args...)...)
		if (err == nil) != step.ok || d.settings.writes != step.writes || d.settings.Loopback != step.on {
			t.Errorf("%v: err %v, state %+v", step.args, err, d.settings)
		}
	}
	if out, err := runOn(t, d, "nat"); err != nil || !strings.Contains(out, "Loopback  on") {
		t.Errorf("got %q, %v", out, err)
	}
}
