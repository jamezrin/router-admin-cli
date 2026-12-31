package cli

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// triggerDriver is a fakeDriver with port triggers.
type triggerDriver struct {
	fakeDriver
	triggers fakeTriggers
}

func (d *triggerDriver) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	r, err := d.fakeDriver.Open(ctx, e, c)
	r.NAT.Triggers = &d.triggers
	return r, err
}

type fakeTriggers []router.PortTrigger

func (f *fakeTriggers) List(context.Context) ([]router.PortTrigger, error) { return *f, nil }

func (f *fakeTriggers) Check(context.Context, router.Edit[router.PortTrigger]) error { return nil }

func (f *fakeTriggers) Apply(_ context.Context, e router.Edit[router.PortTrigger]) error {
	out := slices.Clone(*f)
	if e.Before != nil {
		out = slices.DeleteFunc(out, func(t router.PortTrigger) bool { return t == *e.Before })
	}
	if e.After != nil {
		out = append(out, *e.After)
	}
	*f = out
	return nil
}

func withTriggers() *triggerDriver {
	return &triggerDriver{triggers: fakeTriggers{{ID: "0", Name: "game", Trigger: router.PortRange{From: 6112, To: 6112}, TriggerProtocol: router.TCP,
		Open: router.PortRange{From: 6112, To: 6119}, OpenProtocol: router.UDP, Enabled: true}}}
}

func TestTriggerList(t *testing.T) {
	out, err := runOn(t, withTriggers(), "ports", "triggers")
	if err != nil || !strings.Contains(out, "0   game  6112     TCP       6112-6119  UDP       yes") {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestTriggerChanges(t *testing.T) {
	game := triggerKind.describe(withTriggers().triggers[0])
	for name, tc := range map[string]struct {
		args []string
		want []string // the triggers afterwards
		fail string
	}{
		"add": {args: []string{"add", "--name", "irc", "--trigger", "6667", "--open", "113", "--open-protocol", "tcp"},
			want: []string{game, "irc: TCP+UDP 6667 opens TCP 113, enabled"}},
		"edit keeps other fields": {args: []string{"edit", "game", "--trigger", "7000-7001"},
			want: []string{"game: TCP 7000-7001 opens UDP 6112-6119, enabled"}},
		"disable":      {args: []string{"disable", "0"}, want: []string{"game: TCP 6112 opens UDP 6112-6119, disabled"}},
		"rm":           {args: []string{"rm", "game"}},
		"bad protocol": {args: []string{"edit", "game", "--open-protocol", "x"}, want: []string{game}, fail: "--open-protocol"},
		"bad range":    {args: []string{"edit", "game", "--open", "9-1"}, want: []string{game}, fail: "--open"},
	} {
		d := withTriggers()
		_, err := runOn(t, d, append(append([]string{"ports", "triggers"}, tc.args...), "--yes")...)
		if (err == nil) != (tc.fail == "") || err != nil && !strings.Contains(err.Error(), tc.fail) {
			t.Errorf("%s: got error %v, want %q", name, err, tc.fail)
		}
		var got []string
		for _, x := range d.triggers {
			got = append(got, triggerKind.describe(x))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
