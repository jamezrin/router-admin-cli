package cli

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// fakeList is an editable list in memory.
type fakeList[T router.Item[T]] struct {
	items  []T
	impact router.Impact
}

func (f *fakeList[T]) List(context.Context) ([]T, error) { return slices.Clone(f.items), nil }

func (f *fakeList[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (f *fakeList[T]) Impact(context.Context, router.Edit[T]) (router.Impact, error) {
	return f.impact, nil
}

func (f *fakeList[T]) Apply(_ context.Context, e router.Edit[T]) error {
	if e.Before != nil {
		f.items = slices.DeleteFunc(f.items, func(v T) bool { return v == *e.Before })
	}
	if e.After != nil {
		f.items = append(f.items, *e.After)
	}
	return nil
}

// memSetting is a setting in memory.
type memSetting[T comparable] struct{ v T }

func (f *memSetting[T]) Get(context.Context) (T, error) { return f.v, nil }

func (f *memSetting[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (f *memSetting[T]) Apply(_ context.Context, e router.Edit[T]) error {
	f.v = *e.After
	return nil
}

func withRemote() (*fakeDriver, *fakeList[router.RemoteService], *memSetting[router.RemoteSwitch]) {
	list := &fakeList[router.RemoteService]{items: []router.RemoteService{{Name: "ssh", LAN: true, Port: 22}, {Name: "ping", LAN: true, WAN: true}}}
	on := &memSetting[router.RemoteSwitch]{}
	return &fakeDriver{extend: func(r *router.Router) { r.System.Remote, r.System.RemoteSwitch = list, on }}, list, on
}

func TestRemote(t *testing.T) {
	d, _, _ := withRemote()
	out, err := runOn(t, d, "remote")
	want := "Note: the general switch of remote management is off\n" +
		"SERVICE  FROM  PORT  TRUSTED\nssh      lan   22    any\nping     both  -     any\n"
	if err != nil || out != want {
		t.Errorf("got %q, %v, want %q", out, err, want)
	}
}

func TestRemoteSet(t *testing.T) {
	d, list, _ := withRemote()
	out, err := runOn(t, d, "remote", "set", "ssh", "--from", "both", "--trusted", "192.168.1.10,192.168.1.20-192.168.1.30", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if want := "+ ssh on port 22: from both, trusts 192.168.1.10,192.168.1.20-192.168.1.30\n"; !strings.Contains(out, want) {
		t.Errorf("got %q, want %q", out, want)
	}
	if out, err = runOn(t, d, "remote", "set", "ssh", "--from", "none", "--trusted", "any", "--port", "2222", "--yes"); err != nil {
		t.Fatal(out, err)
	}
	if got, want := list.items[1], (router.RemoteService{Name: "ssh", Port: 2222}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	list.impact = router.Impact{Lockout: true, Warning: "closed"}
	before := slices.Clone(list.items)
	for _, args := range [][]string{
		{"ssh", "--from", "lan"},               // --yes is not enough to lock yourself out
		{"ssh", "--from", "internet"},          // unknown value
		{"ssh", "--trusted", "192.168.1.0/24"}, // not a range
		{"telnet", "--from", "lan"},
		{"ssh"},
	} {
		if out, err := runOn(t, d, append([]string{"remote", "set", "--yes"}, args...)...); err == nil {
			t.Errorf("%v: got %q, want an error", args, out)
		}
	}
	if !slices.Equal(list.items, before) {
		t.Errorf("a refused change was made: %+v", list.items)
	}
}

func TestRemoteSwitch(t *testing.T) {
	d, _, on := withRemote()
	if out, err := runOn(t, d, "remote", "switch", "on", "--yes"); err != nil || !on.v.Enabled {
		t.Errorf("got %q, %v", out, err)
	}
}
