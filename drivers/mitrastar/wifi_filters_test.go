package mitrastar

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

type (
	wifiFilterEdit = router.Edit[router.WiFiFilter]
	deviceEdit     = router.Edit[router.WiFiFilterDevice]
)

var (
	filter24 = router.WiFiFilter{Network: "wlan-0", SSID: "HomeNet", Band: router.Band24, Mode: router.FilterOff}
	filter5  = router.WiFiFilter{Network: "wlan5-1", SSID: "Guest1", Band: router.Band5, Mode: router.FilterAllow}
	device5  = router.WiFiFilterDevice{Network: "wlan5-1", SSID: "Guest1", Band: router.Band5, MAC: "02:00:00:00:00:aa"}
	device24 = router.WiFiFilterDevice{Network: "wlan-0", SSID: "HomeNet", Band: router.Band24, MAC: "02:00:00:00:00:21"}
)

func withMode(f router.WiFiFilter, m router.FilterMode) *router.WiFiFilter {
	f.Mode = m
	return &f
}

func withMAC(d router.WiFiFilterDevice, mac string) *router.WiFiFilterDevice {
	d.MAC = mac
	return &d
}

func TestFilters(t *testing.T) {
	r := saved(t, nil)
	all := list(t, r.WiFi.Filters)
	if len(all) != 6 {
		t.Fatalf("got %+v", all)
	}
	equal(t, all[0], filter24)
	equal(t, all[4], filter5)
	equal(t, list(t, r.WiFi.FilterDevices), []router.WiFiFilterDevice{device5, *withMAC(device5, "02:00:00:00:00:bb")})

	const page = "wlan5_macfilter_add.cgi?ssididx=1"
	good, _ := newFakeWiFi().page(t, page)
	list := `new Array("02:00:00:00:00:AA", "02:00:00:00:00:BB", "", "",
"", "")`
	for name, bad := range map[string]string{
		"no list":         strings.ReplaceAll(good, "macAddr", "x"),
		"empty list":      strings.ReplaceAll(good, list, "new Array()"),
		"not a mac":       strings.ReplaceAll(good, "02:00:00:00:00:AA", "x"),
		"another network": strings.ReplaceAll(good, `VALUE="1"`, `VALUE="2"`),
	} {
		if bad == good {
			t.Fatalf("%s: the page is still good", name)
		}
		if got, err := saved(t, map[string]string{page: bad}).WiFi.FilterDevices.List(t.Context()); err == nil {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestFilterEditors(t *testing.T) {
	t.Parallel()
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.WiFiFilter] { return r.WiFi.Filters }, drivertest.Edits[router.WiFiFilter]{
		Valid: map[string]wifiFilterEdit{
			"deny": {Before: &filter24, After: withMode(filter24, router.FilterDeny)},
			"off":  {Before: &filter5, After: withMode(filter5, router.FilterOff)},
		},
		Stale: wifiFilterEdit{Before: withMode(filter24, router.FilterDeny), After: &filter24},
		Refused: map[string]drivertest.Refusal[router.WiFiFilter]{
			"empty":        {Want: "empty edit"},
			"remove":       {Edit: wifiFilterEdit{Before: &filter5}, Want: "every network"},
			"empty list":   {Edit: wifiFilterEdit{Before: &filter24, After: withMode(filter24, router.FilterAllow)}, Want: "nobody could join"},
			"unknown mode": {Edit: wifiFilterEdit{Before: &filter24, After: withMode(filter24, "x")}, Want: `cannot be "x"`},
			"another":      {Edit: wifiFilterEdit{Before: &filter24, After: &filter5}, Want: "only the mode"},
		},
	})
	add := func(mac string) deviceEdit { return deviceEdit{After: withMAC(device24, mac)} }
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.WiFiFilterDevice] { return r.WiFi.FilterDevices }, drivertest.Edits[router.WiFiFilterDevice]{
		Valid: map[string]deviceEdit{"add": {After: &device24}, "remove": {Before: &device5}},
		Stale: deviceEdit{Before: &device24},
		Refused: map[string]drivertest.Refusal[router.WiFiFilterDevice]{
			"empty":     {Want: "empty edit"},
			"replace":   {Edit: deviceEdit{Before: &device5, After: withMAC(device5, "02:00:00:00:00:cc")}, Want: "in one step"},
			"twice":     {Edit: deviceEdit{After: &device5}, Want: "already in the list"},
			"bad":       {Edit: add("nope"), Want: "not a MAC"},
			"zero":      {Edit: add("00:00:00:00:00:00"), Want: "single device"},
			"broadcast": {Edit: add("ff:ff:ff:ff:ff:ff"), Want: "single device"},
		},
	})
}

func TestFilterForms(t *testing.T) {
	f := newFakeWiFi()
	r := openWiFi(t, f)
	filters := untested[router.Editor[router.WiFiFilter]](t)(router.Editable(r.WiFi.Filters))
	devices := untested[router.Editor[router.WiFiFilterDevice]](t)(router.Editable(r.WiFi.FilterDevices))
	for _, err := range []error{
		router.Save(t.Context(), devices, deviceEdit{After: &device24}),
		router.Save(t.Context(), filters, wifiFilterEdit{Before: &filter24, After: withMode(filter24, router.FilterDeny)}),
		router.Save(t.Context(), devices, deviceEdit{Before: &device24}),
		router.Save(t.Context(), devices, deviceEdit{Before: &device5}),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	equal(t, f.forms, []string{
		"wlan_MACAuthentication.cgi MACAddr=02:00:00:00:00:21&saveflag=1&wlSsidIdx=0&wlanWEPFlag=3",
		"wlan_MACAuthentication.cgi disableWPS=1&saveflag=1&wlFltMacMode=1&wlSsidIdx=0&wlanWEPFlag=1",
		"wlan_MACAuthentication.cgi delMAC=02:00:00:00:00:21&disableWPS=1&empty=&saveflag=1&wlSsidIdx=0&wlanWEPFlag=4",
		"wlan5_MACAuthentication.cgi delMAC=02:00:00:00:00:AA&disableWPS=1&saveflag=1&wlSsidIdx=1&wlanWEPFlag=4",
	})
	last := withMAC(device5, "02:00:00:00:00:bb")
	if err := devices.Check(t.Context(), deviceEdit{Before: last}); !contains(err, "last device") {
		t.Errorf("last allowed device: got %v", err)
	}
	for i := range maxFilterDevices {
		f.Radios[0].Networks[0].MACs = append(f.Radios[0].Networks[0].MACs, fmt.Sprintf("02:00:00:00:01:%02X", i))
	}
	if err := devices.Check(t.Context(), deviceEdit{After: &device24}); !contains(err, "maximum") {
		t.Errorf("full list: got %v", err)
	}
}

// A filter must not shut out the computer that sets it without a warning.
func TestFilterLockout(t *testing.T) {
	const own, other = "02:00:00:00:00:21", "02:00:00:00:00:AA"
	for name, tc := range map[string]struct {
		mode    int
		macs    []string
		filter  router.FilterMode // or else
		device  deviceEdit
		lockout bool
	}{
		"allow others":     {macs: []string{other}, filter: router.FilterAllow, lockout: true},
		"allow it too":     {macs: []string{other, own}, filter: router.FilterAllow},
		"deny it":          {macs: []string{own}, filter: router.FilterDeny, lockout: true},
		"deny others":      {macs: []string{other}, filter: router.FilterDeny},
		"add to deny":      {mode: 1, device: deviceEdit{After: &device24}, lockout: true},
		"add to allow":     {mode: 2, macs: []string{other}, device: deviceEdit{After: &device24}},
		"remove, allowing": {mode: 2, macs: []string{other, own}, device: deviceEdit{Before: &device24}, lockout: true},
		"add while off":    {device: deviceEdit{After: &device24}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWiFi()
			f.Radios[0].Networks[0].Filter, f.Radios[0].Networks[0].MACs = tc.mode, tc.macs
			r := openWiFi(t, f)
			check := func() router.Impact {
				if tc.filter != "" {
					return impact(t, r.WiFi.Filters, wifiFilterEdit{Before: &filter24, After: withMode(filter24, tc.filter)})
				}
				return impact(t, r.WiFi.FilterDevices, tc.device)
			}
			if got := check(); got.Lockout || got.Reconnect != nil || got.Warning == "" {
				t.Errorf("by cable: got %+v", got)
			}
			onWiFi(t)
			if got := check(); got.Lockout != tc.lockout || got.Reconnect == nil {
				t.Errorf("got %+v", got)
			}
		})
	}
}
