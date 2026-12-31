package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

// wifiList is an editable list that takes any edit.
type wifiList[T comparable] struct {
	items []T
	saved []router.Edit[T]
}

func (f *wifiList[T]) List(context.Context) ([]T, error) { return slices.Clone(f.items), nil }

func (f *wifiList[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (f *wifiList[T]) Apply(_ context.Context, e router.Edit[T]) error {
	f.saved = append(f.saved, e)
	if e.Before == nil {
		f.items = append(f.items, *e.After)
		return nil
	}
	i := slices.Index(f.items, *e.Before)
	if e.After == nil {
		f.items = slices.Delete(f.items, i, i+1)
	} else {
		f.items[i] = *e.After
	}
	return nil
}

func network(id, ssid string, band router.Band) router.WiFiNetwork {
	return router.WiFiNetwork{ID: id, SSID: ssid, Radio: id[:len(id)-2], Band: band, Enabled: true, Security: router.SecurityWPA2, Key: router.NewSecret("the old key")}
}

func withNetworks() (*fakeDriver, *wifiList[router.WiFiNetwork]) {
	l := &wifiList[router.WiFiNetwork]{items: []router.WiFiNetwork{
		network("wlan-0", "Home", router.Band24), network("wlan5-0", "Home", router.Band5), network("wlan5-1", "Guests", router.Band5),
	}}
	return &fakeDriver{wifi: router.WiFi{Networks: l}}, l
}

func TestWiFiSet(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte("the new key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		item int
		want func(*router.WiFiNetwork)
	}{
		"name":    {[]string{"set", "home", "--band", "5", "--name", "New"}, 1, func(n *router.WiFiNetwork) { n.SSID = "New" }},
		"by id":   {[]string{"set", "wlan-0", "--hidden", "--isolated"}, 0, func(n *router.WiFiNetwork) { n.Hidden, n.Isolated = true, true }},
		"key":     {[]string{"set", "Guests", "--key-file", keyFile}, 2, func(n *router.WiFiNetwork) { n.Key = router.NewSecret("the new key") }},
		"open":    {[]string{"set", "Guests", "--security", "OPEN"}, 2, func(n *router.WiFiNetwork) { n.Security, n.Key = "open", router.Secret{} }},
		"disable": {[]string{"disable", "Home", "--band", "2.4GHz"}, 0, func(n *router.WiFiNetwork) { n.Enabled = false }},
	} {
		d, l := withNetworks()
		want := slices.Clone(l.items)
		tc.want(&want[tc.item])
		out, err := runOn(t, d, append(append([]string{"wifi"}, tc.args...), "--yes")...)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Equal(l.items, want) || len(l.saved) != 1 {
			t.Errorf("%s: got %+v", name, l.items)
		}
		if strings.Contains(out, "the old key") || strings.Contains(out, "the new key") {
			t.Errorf("%s: the key was printed: %q", name, out)
		}
	}

	for want, args := range map[string][]string{
		"several networks": {"set", "Home", "--name", "New"}, // which one must be explicit
		"at least one":     {"set", "Home"},
		"not a band":       {"enable", "Home", "--band", "7"},
		"no network":       {"enable", "Guests", "--band", "2.4"},
	} {
		d, l := withNetworks()
		if _, err := runOn(t, d, append(append([]string{"wifi"}, args...), "--yes")...); err == nil || !strings.Contains(err.Error(), want) || len(l.saved) != 0 {
			t.Errorf("%v: got %v, want %q", args, err, want)
		}
	}
}

func TestWiFiKeys(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		shown bool
	}{
		{[]string{"networks"}, false},
		{[]string{"networks", "--json"}, false},
		{[]string{"networks", "--json", "--show-secrets"}, true},
		{[]string{"key", "Guests"}, false},
		{[]string{"key", "Guests", "--json"}, false},
		{[]string{"key", "Guests", "--show"}, true},
		{[]string{"set", "Guests", "--hidden", "--json", "--yes"}, false},
	} {
		d, _ := withNetworks()
		out, err := runOn(t, d, append([]string{"wifi"}, tc.args...)...)
		if err != nil || strings.Contains(out, "the old key") != tc.shown {
			t.Errorf("%v: got %q, %v", tc.args, out, err)
		}
	}
}

func TestWiFiRadio(t *testing.T) {
	radio := router.Radio{Name: "wlan5", Band: router.Band5, Enabled: true, Channel: 100, AutoChannel: true, WidthMHz: 80, Mode: "ax"}
	for name, tc := range map[string]struct {
		args []string
		want func(*router.Radio)
	}{
		"channel":  {[]string{"5", "--channel", "44", "--width", "40"}, func(r *router.Radio) { r.AutoChannel, r.Channel, r.WidthMHz = false, 44, 40 }},
		"off":      {[]string{"5GHz", "--disable"}, func(r *router.Radio) { r.Enabled = false }},
		"off too":  {[]string{"wlan5", "--enable=false"}, func(r *router.Radio) { r.Enabled = false }},
		"on still": {[]string{"wlan5", "--channel", "auto", "--enable"}, nil}, // nothing to change
		"mode":     {[]string{"5", "--mode", "AC", "--power", "50"}, func(r *router.Radio) { r.Mode, r.TxPowerPercent = "ac", 50 }},
	} {
		l := &wifiList[router.Radio]{items: []router.Radio{{Name: "wlan", Band: router.Band24}, radio}}
		if _, err := runOn(t, &fakeDriver{wifi: router.WiFi{Radios: l}}, append(append([]string{"wifi", "radio"}, tc.args...), "--yes")...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		want, writes := radio, 0
		if tc.want != nil {
			tc.want(&want)
			writes = 1
		}
		if l.items[1] != want || len(l.saved) != writes {
			t.Errorf("%s: got %+v after %d writes", name, l.items[1], len(l.saved))
		}
	}
	for _, args := range [][]string{{"5"}, {"5", "--channel", "-1"}, {"5", "--channel", "x"}, {"6", "--disable"}, {"5", "--enable", "--disable"}} {
		if _, err := runOn(t, &fakeDriver{wifi: router.WiFi{Radios: &wifiList[router.Radio]{items: []router.Radio{radio}}}}, append(append([]string{"wifi", "radio"}, args...), "--yes")...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

type fakePairing struct{ ran []router.WPSPairing }

func (f *fakePairing) Check(context.Context, router.WPSPairing) error { return nil }

func (f *fakePairing) Run(_ context.Context, in router.WPSPairing, _ func(router.None)) error {
	f.ran = append(f.ran, in)
	return nil
}

func TestWPS(t *testing.T) {
	l := &wifiList[router.WPS]{items: []router.WPS{{Radio: "wlan", Band: router.Band24, Enabled: true}, {Radio: "wlan5", Band: router.Band5}}}
	pairing := &fakePairing{}
	d := &fakeDriver{wifi: router.WiFi{WPS: l, WPSPair: pairing}}
	for _, args := range [][]string{{"wps", "off", "--band", "2.4", "--yes"}, {"wps", "on", "--band", "5", "--yes"}, {"wps", "pair", "--yes"}} {
		if out, err := runOn(t, d, append([]string{"wifi"}, args...)...); err != nil {
			t.Errorf("%v: %v, %q", args, err, out)
		}
	}
	if l.items[0].Enabled || !l.items[1].Enabled || !slices.Equal(pairing.ran, []router.WPSPairing{{Band: router.Band5}}) {
		t.Errorf("got %+v, paired %+v", l.items, pairing.ran)
	}
	for _, args := range [][]string{{"wps", "off", "--yes"}, {"wps", "pair"}} { // no band, no confirmation
		if _, err := runOn(t, d, append([]string{"wifi"}, args...)...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

func TestWiFiFilter(t *testing.T) {
	filters := &wifiList[router.WiFiFilter]{items: []router.WiFiFilter{
		{Network: "wlan-0", SSID: "Home", Band: router.Band24, Mode: router.FilterOff},
		{Network: "wlan5-0", SSID: "Home", Band: router.Band5, Mode: router.FilterOff},
	}}
	devices := &wifiList[router.WiFiFilterDevice]{}
	d := &fakeDriver{wifi: router.WiFi{Filters: filters, FilterDevices: devices}}
	do := func(args ...string) error {
		_, err := runOn(t, d, append([]string{"wifi", "filter"}, args...)...)
		return err
	}
	for _, args := range [][]string{
		{"add", "Home", "02-00-00-00-00-AA", "--band", "5", "--yes"},
		{"add", "wlan-0", "02:00:00:00:00:aa", "--yes"},
		{"mode", "Home", "DENY", "--band", "5", "--yes"},
		{"rm", "Home", "02:00:00:00:00:AA", "--band", "2.4", "--yes"},
	} {
		if err := do(args...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	want := []router.WiFiFilterDevice{{Network: "wlan5-0", SSID: "Home", Band: router.Band5, MAC: "02:00:00:00:00:aa"}}
	if !slices.Equal(devices.items, want) || filters.items[0].Mode != router.FilterOff || filters.items[1].Mode != router.FilterDeny {
		t.Errorf("got %+v and %+v", devices.items, filters.items)
	}
	for _, args := range [][]string{
		{"add", "Home", "02:00:00:00:00:bb", "--yes"}, // which one?
		{"add", "Home", "x", "--band", "5", "--yes"},
		{"mode", "wlan-0", "on", "--yes"},
		{"rm", "Home", "02:00:00:00:00:bb", "--yes"},
	} {
		if err := do(args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if out, err := runOn(t, d, "wifi", "filter", "devices"); err != nil || !strings.Contains(out, "02:00:00:00:00:aa") {
		t.Errorf("got %q, %v", out, err)
	}
}

type wifiSetting[T any] struct {
	value  T
	writes int
}

func (s *wifiSetting[T]) Get(context.Context) (T, error) { return s.value, nil }

func (s *wifiSetting[T]) Check(context.Context, router.Edit[T]) error { return nil }

func (s *wifiSetting[T]) Apply(_ context.Context, e router.Edit[T]) error {
	s.value = *e.After
	s.writes++
	return nil
}

func TestWiFiSchedule(t *testing.T) {
	times := &wifiList[router.WiFiOffTime]{items: []router.WiFiOffTime{{ID: "1", Name: "Night", Days: router.EveryDay, From: 60, To: 420}}}
	schedule := &wifiSetting[router.WiFiSchedule]{}
	d := &fakeDriver{wifi: router.WiFi{OffTimes: times, Schedule: schedule, ScheduleClock: router.ReaderFunc[router.Clock](func(context.Context) (router.Clock, error) {
		return router.Clock{Time: time.Date(2026, 12, 31, 19, 47, 0, 0, time.UTC)}, nil
	})}}
	do := func(args ...string) string {
		t.Helper()
		out, err := runOn(t, d, append([]string{"wifi", "schedule"}, args...)...)
		if err != nil {
			t.Errorf("%v: %v", args, err)
		}
		return out
	}
	if out := do(); !strings.Contains(out, "1   Night  mon-sun  01:00     07:00  no") || !strings.Contains(out, "clock of the router says Thu 2026-12-31 19:47") || !strings.Contains(out, "ignores all these times") {
		t.Errorf("got %q", out)
	}
	do("add", "--days", "mon-fri", "--from", "1:30", "--to", "07:00", "--yes")
	do("edit", "night", "--to", "08:00", "--yes")
	do("enable", "Night", "--yes")
	do("switch", "on", "--force", "--yes")
	want := []router.WiFiOffTime{
		{ID: "1", Name: "Night", Enabled: true, Days: router.EveryDay, From: 60, To: 480},
		{Name: "mon-fri 01:30-07:00", Enabled: true, Days: router.EveryDay &^ (router.Saturday | router.Sunday), From: 90, To: 420},
	}
	if !slices.Equal(times.items, want) || schedule.value != (router.WiFiSchedule{Enabled: true, Force: true}) {
		t.Errorf("got %+v, %+v", times.items, schedule.value)
	}
	do("rm", "Night", "--yes")
	if len(times.items) != 1 {
		t.Errorf("got %+v", times.items)
	}
	do("switch", "off", "--yes")
	if schedule.value.Enabled || !schedule.value.Force || schedule.writes != 2 {
		t.Errorf("got %+v", schedule)
	}
	for _, args := range [][]string{{"add", "--days", "mon"}, {"edit", "1"}, {"edit", "1", "--from", "25:00"}, {"edit", "1", "--days", "x"}, {"switch", "maybe"}} {
		if _, err := runOn(t, d, append(append([]string{"wifi", "schedule"}, args...), "--yes")...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}
