package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

type networkEdit = router.Edit[router.WiFiNetwork]

func wifiNetwork(id string, band router.Band, ssid, key string, enabled bool) router.WiFiNetwork {
	radio, _, _ := strings.Cut(id, "-")
	return router.WiFiNetwork{ID: id, SSID: ssid, Radio: radio, Band: band, Enabled: enabled, Security: router.SecurityWPA2, Key: router.NewSecret(key)}
}

var (
	home24   = wifiNetwork("wlan-0", router.Band24, "HomeNet", homeKey, true)
	guest24  = wifiNetwork("wlan-1", router.Band24, "Guest1", guestKey, false)
	guest24b = wifiNetwork("wlan-2", router.Band24, "Guest2", guestKey, false)
	home5    = wifiNetwork("wlan5-0", router.Band5, "HomeNet", homeKey, true)
	guest5   = wifiNetwork("wlan5-1", router.Band5, "Guest1", guestKey, true)
	guest5b  = wifiNetwork("wlan5-2", router.Band5, "Guest2", guestKey, false)
)

func replaceNetwork(n router.WiFiNetwork, change func(*router.WiFiNetwork)) networkEdit {
	after := n
	change(&after)
	return networkEdit{Before: &n, After: &after}
}

func networksOf(r *router.Router) router.Lister[router.WiFiNetwork] { return r.WiFi.Networks }

func TestNetworks(t *testing.T) {
	want := []router.WiFiNetwork{home24, guest24, guest24b, home5, guest5, guest5b}
	equal(t, list(t, saved(t, nil).WiFi.Networks), want)

	f := newFakeWiFi()
	f.Radios[1].On = false
	f.Radios[0].Networks[0] = fakeNetwork{SSID: `Ñandú "50%"`, Key: "left over", Mode: "OPEN", On: true, Hidden: true}
	f.Radios[0].Networks[1].Mode = "WPA2"
	f.Radios[0].Networks[2].Mode = "WPA2/WPA3"
	want[0] = router.WiFiNetwork{ID: "wlan-0", SSID: `Ñandú "50%"`, Radio: "wlan", Band: router.Band24, Enabled: true, Security: router.SecurityOpen, Hidden: true}
	want[1].Security, want[1].Key = "wpa2", router.Secret{} // enterprise
	want[2].Security = router.SecurityWPA2WPA3
	want[3].Enabled, want[4].Enabled = false, false
	equal(t, list(t, openWiFi(t, f).WiFi.Networks), want)
}

var networkEdits = map[string]struct {
	edit networkEdit
	form string
}{
	"2.4GHz main": {
		replaceNetwork(home24, func(n *router.WiFiNetwork) {
			n.SSID, n.Key, n.Security, n.Hidden = "Casa Ñ", router.NewSecret(`a+b=c&d "%"`), router.SecurityWPA3, true
		}),
		`wlan_general.cgi APOn=1&AuthMode=WPA3&AutoWepKey=0&Channel=0&CurSecurityMode=3&DefWEPKey=1&EncrypTypeMode=AES&Group_Key_Update_Timer=3600&HideSSID=1&HtExtcha=1&PreSharedKey=a+b=c&d "%"&SSID=Casa Ñ&SSID_INDEX=0&WEP_Key1=&WPSConfStatus=2&WPSIsConfigured=1&saveflag=1&wlRadio=1`,
	},
	"2.4GHz main off": {
		replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Enabled = false }),
		`wlan_general.cgi APOn=0&AuthMode=WPA2PSK&AutoWepKey=0&Channel=0&CurSecurityMode=3&DefWEPKey=1&EncrypTypeMode=AESEncryption&Group_Key_Update_Timer=3600&HideSSID=0&HtExtcha=1&PreSharedKey=correct horse battery&SSID=HomeNet&SSID_INDEX=0&WEP_Key1=&WPSConfStatus=2&WPSIsConfigured=1&saveflag=1&wlRadio=1`,
	},
	"2.4GHz guest": {
		replaceNetwork(guest24, func(n *router.WiFiNetwork) { n.Enabled, n.Isolated = true, true }),
		`wlan_moreAP.cgi APOn=1&AuthMode=WPA2PSK&AutoWepKey=0&BssidNum=4&CurSSIDIdx=1&CurSecurityMode=3&DefWEPKey=1&EncrypTypeMode=AESEncryption&Group_Key_Update_Timer=3600&HideSSID=0&IoT=1&IsDelSSID=0&Isolation=1&PreSharedKey=guests & friends 100%&SSID=Guest1&WEP_Key1=&WPA2_Pre_Authentication=0&saveflag=1&timeLimit=0`,
	},
	// Its page has no time limit.
	"2.4GHz second guest": {
		replaceNetwork(guest24b, func(n *router.WiFiNetwork) { n.Enabled = true }),
		`wlan_moreAP.cgi APOn=1&AuthMode=WPA2PSK&AutoWepKey=0&BssidNum=4&CurSSIDIdx=2&CurSecurityMode=3&DefWEPKey=1&EncrypTypeMode=AESEncryption&Group_Key_Update_Timer=3600&HideSSID=0&IoT=1&IsDelSSID=0&Isolation=0&PreSharedKey=guests & friends 100%&SSID=Guest2&WEP_Key1=&WPA2_Pre_Authentication=0&saveflag=1`,
	},
	"5GHz main": {
		replaceNetwork(home5, func(n *router.WiFiNetwork) { n.SSID, n.Security = "HomeNet5", router.SecurityWPA2WPA3 }),
		`wlan5_general.cgi BeaconType=WPA2/WPA3&Channel=0&EnableHideSsid=0&EnableSDfs=&EnableScs=&EnblAutoGenerateKeyPassphrase=0&Group_Key_Update_Timer=3600&PreSharedKey=correct horse battery&SSID=HomeNet5&SSID_INDEX=0&WPSActiveFlag=&WlEnbl=1&WpaAuthMode=WPA2/WPA3&WpaEncryMode=&sysSubmit=Apply&wlRadio=1`,
	},
	"5GHz guest": {
		replaceNetwork(guest5, func(n *router.WiFiNetwork) { n.Hidden = true }),
		`wlan5_moreAP.cgi BeaconType=11i&CurSSIDIdx=1&CurSecurityMode=3&EnableHideSsid=1&EnblAutoGenerateKeyPassphrase=0&EncrypTypeMode=AESEncryption&Group_Key_Update_Timer=3600&IsDelSSID=0&Isolation=0&MaxAssoc=64&MbssMaxNum=4&PreSharedKey=guests & friends 100%&SSID=Guest1&WEP_Key1=&WlEnable=1&WpaAuthMode=psk2&WpaEncryMode=AESEncryption&saveflag=1`,
	},
	// The stored key goes along, as the page does.
	"5GHz guest open": {
		replaceNetwork(guest5, func(n *router.WiFiNetwork) { n.Security, n.Key = router.SecurityOpenOWE, router.Secret{} }),
		`wlan5_moreAP.cgi BeaconType=Open/EnhancedOpen&CurSSIDIdx=1&CurSecurityMode=3&EnableHideSsid=0&EnblAutoGenerateKeyPassphrase=0&EncrypTypeMode=AES&Group_Key_Update_Timer=3600&IsDelSSID=0&Isolation=0&MaxAssoc=64&MbssMaxNum=4&PreSharedKey=guests & friends 100%&SSID=Guest1&WEP_Key1=&WlEnable=1&WpaAuthMode=Open/EnhancedOpen&saveflag=1`,
	},
}

func TestSaveNetworks(t *testing.T) {
	for name, tc := range networkEdits {
		t.Run(name, func(t *testing.T) {
			f := newFakeWiFi()
			ed := untested[router.Editor[router.WiFiNetwork]](t)(router.Editable(openWiFi(t, f).WiFi.Networks))
			if err := router.Save(t.Context(), ed, tc.edit); err != nil {
				t.Error(err)
			}
			equal(t, f.forms, []string{tc.form})
		})
	}
}

// The panel has settings that this program does not know: they must survive.
func TestUnknownNetworkSettingsAreKept(t *testing.T) {
	f := newFakeWiFi()
	f.TimeLimit = "7200"
	f.Radios[0].Channel = 9
	r := openWiFi(t, f)
	ed := untested[router.Editor[router.WiFiNetwork]](t)(router.Editable(r.WiFi.Networks))
	for _, n := range []router.WiFiNetwork{home24, guest24} {
		if err := router.Save(t.Context(), ed, replaceNetwork(n, func(n *router.WiFiNetwork) { n.Hidden, n.Enabled = true, true })); err != nil {
			t.Error(err)
		}
	}
	if !strings.Contains(f.forms[0], "Channel=9&") || !strings.Contains(f.forms[0], "HtExtcha=0&") || !strings.HasSuffix(f.forms[1], "timeLimit=120") {
		t.Errorf("wrote %v", f.forms)
	}
}

func TestNetworkEditor(t *testing.T) {
	t.Parallel()
	valid := map[string]networkEdit{}
	for name, tc := range networkEdits {
		valid[name] = tc.edit
	}
	key := func(s string) networkEdit {
		return replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Key = router.NewSecret(s) })
	}
	ssid := func(s string) networkEdit {
		return replaceNetwork(home24, func(n *router.WiFiNetwork) { n.SSID = s })
	}
	security := func(s string) networkEdit {
		return replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Security = s })
	}
	old := home24
	old.Key = router.NewSecret("an older key")
	drivertest.RunEditor(t, suite, networksOf, drivertest.Edits[router.WiFiNetwork]{
		Valid: valid,
		Stale: networkEdit{Before: &old, After: &home24},
		Refused: map[string]drivertest.Refusal[router.WiFiNetwork]{
			"empty":                 {Edit: networkEdit{}, Want: "empty edit"},
			"add":                   {Edit: networkEdit{After: &home24}, Want: "fixed number"},
			"remove":                {Edit: networkEdit{Before: &home24}, Want: "fixed number"},
			"move":                  {Edit: replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Radio = "wlan5" }), Want: "another radio"},
			"isolate main":          {Edit: replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Isolated = true }), Want: "guest"},
			"no name":               {Edit: ssid(""), Want: "1 to 32"},
			"long name":             {Edit: ssid("ñññññññññññññññññ"), Want: "1 to 32"},
			"space first":           {Edit: ssid(" x"), Want: "space"},
			"two spaces":            {Edit: ssid("a  b"), Want: "two together"},
			"reserved name":         {Edit: ssid("Quantenna"), Want: "reserves"},
			"emoji":                 {Edit: ssid("🏠"), Want: "does not accept"},
			"name in use":           {Edit: ssid("Guest1"), Want: "already called"},
			"name of hidden":        {Edit: ssid("Backhaul"), Want: "already called"},
			"short key":             {Edit: key("1234567"), Want: "8 to 63"},
			"long key":              {Edit: key(strings.Repeat("x", 64)), Want: "8 to 63"},
			"key with accent":       {Edit: key("contraseña"), Want: "English letters"},
			"no key":                {Edit: key(""), Want: "8 to 63"},
			"key without security":  {Edit: security(router.SecurityOpen), Want: "not possible"},
			"old security":          {Edit: security(router.SecurityWEP), Want: "use one of: wpa2, open+owe, owe, wpa2+wpa3, wpa3"},
			"open network with key": {Edit: security(router.SecurityOWE), Want: "has no key"},
		}})
}

func TestNetworksThatCannotBeWrittenBack(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*fakeWiFi)
		id     int
		edit   func(*router.WiFiNetwork)
		want   string
	}{
		"radius":           {func(f *fakeWiFi) { f.Radios[0].Networks[0].Mode = "WPA2" }, 0, func(n *router.WiFiNetwork) { n.Hidden = true }, "cannot be written back"},
		"wep":              {func(f *fakeWiFi) { f.Radios[0].Networks[1].Mode = "WEP-64Bits" }, 1, func(n *router.WiFiNetwork) { n.Hidden = true }, "cannot be written back"},
		"radio off":        {func(f *fakeWiFi) { f.Radios[0].On = false }, 1, func(n *router.WiFiNetwork) { n.Enabled = true }, "radio is off"},
		"stays off":        {func(*fakeWiFi) {}, 1, func(n *router.WiFiNetwork) { n.SSID = "x" }, "that is off"},
		"goes off":         {func(*fakeWiFi) {}, 4, func(n *router.WiFiNetwork) { n.Enabled, n.SSID = false, "x" }, "that is off"},
		"shared 5GHz name": {func(f *fakeWiFi) { f.Unique = true }, 3, func(n *router.WiFiNetwork) { n.SSID = "x" }, "unique-ssid"},
	} {
		f := newFakeWiFi()
		tc.change(f)
		ed := untested[router.Editor[router.WiFiNetwork]](t)(router.Editable(openWiFi(t, f).WiFi.Networks))
		n := list(t, ed)[tc.id]
		if err := router.Save(t.Context(), ed, replaceNetwork(n, tc.edit)); err == nil || !strings.Contains(err.Error(), tc.want) || len(f.forms) != 0 {
			t.Errorf("%s: got %v after %d writes, want %q", name, err, len(f.forms), tc.want)
		}
	}
}

// onWiFi makes this computer one of the stations in testdata, which is on the
// main networks of both bands.
func onWiFi(t *testing.T) {
	t.Helper()
	old := interfaceMACs
	interfaceMACs = func() []string { return []string{"02:00:00:00:00:21"} }
	t.Cleanup(func() { interfaceMACs = old })
}

func impact[T any](t *testing.T, w any, e router.Edit[T]) router.Impact {
	t.Helper()
	i, err := w.(router.Impacter[router.Edit[T]]).Impact(t.Context(), e)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func TestNetworkImpact(t *testing.T) {
	f := newFakeWiFi()
	r := openWiFi(t, f)
	rename := replaceNetwork(home24, func(n *router.WiFiNetwork) { n.SSID = "x" })
	if got := impact(t, r.WiFi.Networks, rename); got.Lockout || got.Reconnect != nil || !strings.Contains(got.Warning, "must join it again") {
		t.Errorf("by cable: got %+v", got)
	}

	onWiFi(t)
	hide := replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Hidden = true })
	other := replaceNetwork(guest24, func(n *router.WiFiNetwork) { n.SSID = "x" })
	off := replaceNetwork(home24, func(n *router.WiFiNetwork) { n.Enabled = false })
	for name, tc := range map[string]struct {
		edit    networkEdit
		lockout bool
	}{"rename": {rename, true}, "off": {off, true}, "hide": {hide, false}, "other network": {other, false}} {
		if got := impact(t, r.WiFi.Networks, tc.edit); got.Lockout != tc.lockout || got.Reconnect == nil {
			t.Errorf("%s: got %+v", name, got)
		}
	}

	f.Unique, f.Radios[0].WPS = true, false
	r = openWiFi(t, f) // the first one remembers the page
	if got := impact(t, r.WiFi.Networks, rename); !strings.Contains(got.Warning, "5GHz network probably changes too") || !strings.Contains(got.Warning, "turns WPS on") {
		t.Errorf("shared settings: got %+v", got)
	}
}

func TestUnreadableNetworkPages(t *testing.T) {
	f := newFakeWiFi()
	for path, parts := range map[string][]string{
		"wlan_general.cgi":                    {"PossibleSecurityList", "SecMode", ".SSID.value", ".PreSharedKey.value", `id="HideSSID"`, "WPSConfStatus", "CountryRegion", "var Channel"},
		"wlan5_general.cgi":                   {".SSID.setAttribute", "EnableScs", `id="wlRadio_5G"`},
		"wlan_moreap_edit.cgi?EditSSIDIdx=1":  {"CurSSIDIdx", "wlWpaGtkRekey", "assoc_time_limit", `id="IoT_CheckBox"`},
		"wlan5_moreap_edit.cgi?EditSSIDIdx=2": {"MaxAssoc", "OldSSID", `id="wl_hide_5GMore"`},
	} {
		page, _ := f.page(t, path)
		for _, part := range parts {
			r := saved(t, map[string]string{path: strings.ReplaceAll(page, part, "renamed")})
			if got, err := r.WiFi.Networks.List(t.Context()); err == nil {
				t.Errorf("%s without %s: got %v, want an error", path, part, got)
			}
		}
	}
}
