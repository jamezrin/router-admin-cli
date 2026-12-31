package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	plain24 = advanced24{FragmentThreshold: 2346, Preamble: "short", DTIM: 3, GuardInterval: "auto", Coexistence: true, PMF: "disabled"}
	plain5  = advanced5{DTIM: 3, GuardInterval: "auto", PMF: "disabled", Beamforming: true, AirtimeFairness: true, SCS: true, TDWR: true, Roaming: true}
	other24 = advanced24{FragmentThreshold: 1000, Preamble: "long", DTIM: 5, GuardInterval: "short", PMF: "optional", UniqueSSID: true}
	other5  = advanced5{DTIM: 1, GuardInterval: "long", PMF: "required", SmartDFS: true}

	advancedOf24 = drivertest.Extension[router.Reader[advanced24]]("wifi-advanced-2.4")
	advancedOf5  = drivertest.Extension[router.Reader[advanced5]]("wifi-advanced-5")
)

func TestAdvanced(t *testing.T) {
	t.Parallel()
	refused24 := map[string]drivertest.Refusal[advanced24]{"empty": {Want: "empty edit"}}
	for want, change := range map[string]func(*advanced24){
		"fragment-threshold must": func(a *advanced24) { a.FragmentThreshold = 1001 },
		"fragment-threshold":      func(a *advanced24) { a.FragmentThreshold = 254 },
		"dtim":                    func(a *advanced24) { a.DTIM = 11 },
		"preamble":                func(a *advanced24) { a.Preamble = "x" },
		"guard-interval":          func(a *advanced24) { a.GuardInterval = "x" },
		"pmf":                     func(a *advanced24) { a.PMF = "x" },
	} {
		after := plain24
		change(&after)
		refused24[want] = drivertest.Refusal[advanced24]{Edit: router.Edit[advanced24]{Before: &plain24, After: &after}, Want: want}
	}
	drivertest.RunSetting(t, suite, advancedOf24, drivertest.Edits[advanced24]{
		Valid:   map[string]router.Edit[advanced24]{"all": {Before: &plain24, After: &other24}},
		Stale:   router.Edit[advanced24]{Before: &other24, After: &plain24},
		Refused: refused24,
	})
	drivertest.RunSetting(t, suite, advancedOf5, drivertest.Edits[advanced5]{
		Valid: map[string]router.Edit[advanced5]{"all": {Before: &plain5, After: &other5}},
		Stale: router.Edit[advanced5]{Before: &other5, After: &plain5},
	})
}

func TestAdvancedForms(t *testing.T) {
	f := newFakeWiFi()
	r := openWiFi(t, f)
	s24 := untested[router.Setting[advanced24]](t)(router.Changeable(advancedOf24(r)))
	if err := router.SaveSetting(t.Context(), s24, router.Edit[advanced24]{Before: &plain24, After: &other24}); err != nil {
		t.Error(err)
	}
	s5 := untested[router.Setting[advanced5]](t)(router.Changeable(advancedOf5(r)))
	if err := router.SaveSetting(t.Context(), s5, router.Edit[advanced5]{Before: &plain5, After: &other5}); err != nil {
		t.Error(err)
	}
	// The second form keeps unique-ssid, which the first one turned on.
	equal(t, f.forms, []string{
		`wlan_others.cgi BeaconInterval=100&Coexistence=0&ControlSideband=0&DtimPeriod=5&EnableUniqueSSID=1&FragThreshold=1000&GlobalMaxClients=64&HT_BW=0&HT_GI=2&Pmf=optional&RTS_Threshold=2347&TxPower=100&TxPreamble=0&WirelessMode=12&sysSubmit=Apply`,
		`wlan5_others.cgi AirtimeFairness=0&Bandwidth=80&BeaconInterval=100&Beamforming=0&Country=0&DtimInterval=1&EnableRoaming=0&EnableRoaming_flag=1&EnableSDfs=1&EnableScs=false&EnableTDWR=0&EnableUniqueSSID=1&Pmf=required&ShortGI=0&Wirelessband=11ax&sysSubmit=Apply`,
	})
}

func TestAdvancedNeedsAutomaticChannel(t *testing.T) {
	f := newFakeWiFi()
	f.Radios[1].Channel = 44
	f.Radios[1].Others["EnableScs"] = "false"
	off := plain5
	off.SCS = false
	s := untested[router.Setting[advanced5]](t)(router.Changeable(advancedOf5(openWiFi(t, f))))
	err := s.Check(t.Context(), router.Edit[advanced5]{Before: &off, After: &plain5})
	if err == nil || !strings.Contains(err.Error(), "automatic channel") {
		t.Errorf("got %v", err)
	}
}

func TestAdvancedImpact(t *testing.T) {
	r := openWiFi(t, newFakeWiFi())
	onWiFi(t)
	unique := plain24
	unique.UniqueSSID = true
	if got := impact(t, advancedOf24(r), router.Edit[advanced24]{Before: &plain24, After: &unique}); !got.Lockout || got.Reconnect == nil || !strings.Contains(got.Warning, "join again") {
		t.Errorf("unique-ssid: got %+v", got)
	}
	if got := impact(t, advancedOf5(r), router.Edit[advanced5]{Before: &plain5, After: &other5}); got.Lockout || got.Reconnect == nil {
		t.Errorf("5GHz: got %+v", got)
	}
}
