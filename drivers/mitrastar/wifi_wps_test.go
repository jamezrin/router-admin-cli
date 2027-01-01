package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

type wpsEdit = router.Edit[router.WPS]

var (
	wps24    = router.WPS{Radio: "wlan", Band: router.Band24, Enabled: true}
	wps5     = router.WPS{Radio: "wlan5", Band: router.Band5, Enabled: true}
	wps24Off = router.WPS{Radio: "wlan", Band: router.Band24}
	wps5Off  = router.WPS{Radio: "wlan5", Band: router.Band5}
)

func TestWPS(t *testing.T) {
	t.Parallel()
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.WPS] { return r.WiFi.WPS }, drivertest.Edits[router.WPS]{
		Valid: map[string]wpsEdit{"2.4GHz off": {Before: &wps24, After: &wps24Off}, "5GHz off": {Before: &wps5, After: &wps5Off}},
		Stale: wpsEdit{Before: &wps5Off, After: &wps5},
		Refused: map[string]drivertest.Refusal[router.WPS]{
			"empty":        {Want: "empty edit"},
			"remove":       {Edit: wpsEdit{Before: &wps5}, Want: "only be turned"},
			"another band": {Edit: wpsEdit{Before: &wps5, After: &wps24}, Want: "only be turned"},
		},
	})
}

func TestWPSForms(t *testing.T) {
	f := newFakeWiFi()
	f.Radios[1].WPS = false
	r := openWiFi(t, f)
	equal(t, list(t, r.WiFi.WPS), []router.WPS{wps24, wps5Off})
	ed := untested[router.Editor[router.WPS]](t)(router.Editable(r.WiFi.WPS))
	for _, e := range []wpsEdit{{Before: &wps24, After: &wps24Off}, {Before: &wps24Off, After: &wps24}, {Before: &wps5Off, After: &wps5}} {
		if err := router.Save(t.Context(), ed, e); err != nil {
			t.Error(err)
		}
	}
	const common = "NewPinCode=12345670&SSID_INDEX=0&"
	const rest = "&WPSConfigured=&WPSLocked=No&WPSMode_Selection=0&WPSStatus_UnConfigured=1&WpsConfModeAll=7&WpsConfModeNone=0&WpsFlag=4&WpsReleaseConfig=0&WpsStart=0&saveflag=1"
	equal(t, f.forms, []string{
		"wlan_wps.cgi " + common + "UseWPS_Selection=0&WPSActiveFlag=0" + rest,
		"wlan_wps.cgi " + common + "UseWPS_Selection=1&WPSActiveFlag=7" + rest,
		"wlan5_wps.cgi APMode=Configured&ConfigState=WPSProcess&EnabledWPS=1&SetupLock=&SetupLockedState=&TriggerType=none&WscConfigState=2&saveflag=1",
	})
}

func TestWPSNeedsAVisibleNetwork(t *testing.T) {
	for want, change := range map[string]func(*fakeRadio){
		"hidden":   func(r *fakeRadio) { r.Networks[0].Hidden = true },
		"is off":   func(r *fakeRadio) { r.On = false },
		"security": func(r *fakeRadio) { r.Networks[0].Mode = "WPA2" },
	} {
		f := newFakeWiFi()
		f.Radios[1].WPS = false
		change(&f.Radios[1])
		r := openWiFi(t, f)
		if err := r.WiFi.WPS.(wpsEditor).Check(t.Context(), wpsEdit{Before: &wps5Off, After: &wps5}); !contains(err, want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

func TestWPSPairing(t *testing.T) {
	t.Parallel()
	drivertest.RunAction(t, suite, func(r *router.Router) router.Action[router.WPSPairing, router.None] { return r.WiFi.WPSPair }, drivertest.Inputs[router.WPSPairing]{
		Valid: map[string]router.WPSPairing{"5GHz": {Band: router.Band5}, "by name": {Band: router.Band5, Radio: "wlan5"}},
		Refused: map[string]drivertest.RefusedInput[router.WPSPairing]{
			"2.4GHz":  {In: router.WPSPairing{Band: router.Band24}, Want: "only start a pairing on 5GHz"},
			"unknown": {In: router.WPSPairing{Band: router.Band6}, Want: "no such radio"},
		},
	})
	f := newFakeWiFi()
	r := openWiFi(t, f)
	if err := router.Run(t.Context(), r.WiFi.WPSPair, router.WPSPairing{Band: router.Band5}, nil); err != nil {
		t.Error(err)
	}
	equal(t, f.forms, []string{"wlan5_wps.cgi APMode=Configured&ConfigState=WPSProcess&EnabledWPS=1&SetupLock=&SetupLockedState=&TriggerType=pbc&WscConfigState=2&saveflag=1"})
	f.Radios[1].WPS = false
	if err := r.WiFi.WPSPair.Check(t.Context(), router.WPSPairing{Band: router.Band5}); !contains(err, "WPS is off") {
		t.Errorf("got %v", err)
	}
}

// With WPS off, the page of the main network lacks some fields.
func TestSaveNetworkWithoutWPS(t *testing.T) {
	f := newFakeWiFi()
	f.Radios[0].WPS = false
	r := openWiFi(t, f)
	hide := replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Hidden = true })
	ed := untested[router.Editor[router.WiFiNetwork]](t)(router.Editable(r.WiFi.Networks))
	if err := router.Save(t.Context(), ed, hide); err != nil {
		t.Fatal(err)
	}
	if form := f.forms[0]; strings.Contains(form, "WPSConfStatus") || strings.Contains(form, "WPSIsConfigured") {
		t.Errorf("got %s", form)
	}
}

func TestChangesThatReachAllNetworks(t *testing.T) {
	f := newFakeWiFi()
	f.Shared = true
	f.Radios[1].Networks[1].MACs = nil
	r := openWiFi(t, f)
	wps := untested[router.Editor[router.WPS]](t)(router.Editable(r.WiFi.WPS))
	devices := untested[router.Editor[router.WiFiFilterDevice]](t)(router.Editable(r.WiFi.FilterDevices))
	for name, err := range map[string]error{
		"WPS":    router.Save(t.Context(), wps, wpsEdit{Before: &wps24, After: &wps24Off}),
		"add":    router.Save(t.Context(), devices, deviceEdit{After: &device24}),
		"remove": router.Save(t.Context(), devices, deviceEdit{Before: &device24}),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	equal(t, list(t, r.WiFi.WPS), []router.WPS{wps24Off, wps5Off})
}
