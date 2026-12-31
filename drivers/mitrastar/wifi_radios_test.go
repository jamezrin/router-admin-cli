package mitrastar

import (
	"strings"
	"testing"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

type radioEdit = router.Edit[router.Radio]

var (
	radio24 = router.Radio{Name: "wlan", Band: router.Band24, Enabled: true, Channel: 11, AutoChannel: true, WidthMHz: 20, Mode: "ax", TxPowerPercent: 100, MAC: "02:00:00:00:00:02"}
	radio5  = router.Radio{Name: "wlan5", Band: router.Band5, Enabled: true, Channel: 100, AutoChannel: true, WidthMHz: 80, Mode: "ax", MAC: "02:00:00:00:00:03"}
)

func changeRadio(r router.Radio, change func(*router.Radio)) radioEdit {
	after := r
	change(&after)
	return radioEdit{Before: &r, After: &after}
}

func fixChannel(r router.Radio, channel int) radioEdit {
	return changeRadio(r, func(r *router.Radio) { r.AutoChannel, r.Channel = false, channel })
}

func TestRadios(t *testing.T) {
	equal(t, list(t, saved(t, nil).WiFi.Radios), []router.Radio{radio24, radio5})
	f := newFakeWiFi()
	f.Radios[0].On = false
	f.Radios[1].Channel = 44
	f.Radios[1].Others["Wirelessband"] = "11an"
	off, fixed := radio24, radio5
	off.Enabled, off.Channel = false, 0
	fixed.AutoChannel, fixed.Channel, fixed.Mode = false, 44, "a+n"
	equal(t, list(t, openWiFi(t, f).WiFi.Radios), []router.Radio{off, fixed})
}

var radioEdits = map[string]struct {
	edit radioEdit
	form string
}{
	"2.4GHz channel": {
		fixChannel(radio24, 8),
		`wlan_general.cgi APOn=1&AuthMode=WPA2PSK&AutoWepKey=0&Channel=8&CurSecurityMode=3&DefWEPKey=1&EncrypTypeMode=AESEncryption&Group_Key_Update_Timer=3600&HideSSID=0&HtExtcha=0&PreSharedKey=correct horse battery&SSID=HomeNet&SSID_INDEX=0&WEP_Key1=&WPSConfStatus=2&WPSIsConfigured=1&saveflag=1&wlRadio=1`,
	},
	"5GHz channel": {
		fixChannel(radio5, 100),
		`wlan5_general.cgi BeaconType=11i&Channel=100&EnableHideSsid=0&EnableSDfs=0&EnableScs=false&EnblAutoGenerateKeyPassphrase=0&Group_Key_Update_Timer=3600&PreSharedKey=correct horse battery&SSID=HomeNet&SSID_INDEX=0&WPSActiveFlag=&WlEnbl=1&WpaAuthMode=psk2&WpaEncryMode=AESEncryption&sysSubmit=Apply&wlRadio=1`,
	},
	"5GHz off": {
		changeRadio(radio5, func(r *router.Radio) { r.Enabled = false }),
		`wlan5_general.cgi BeaconType=11i&Channel=0&EnableHideSsid=0&EnableSDfs=&EnableScs=&EnblAutoGenerateKeyPassphrase=0&Group_Key_Update_Timer=3600&PreSharedKey=correct horse battery&SSID=HomeNet&SSID_INDEX=0&WPSActiveFlag=&WlEnbl=1&WpaAuthMode=psk2&WpaEncryMode=AESEncryption&sysSubmit=Apply&wlRadio=0`,
	},
	"2.4GHz mode, width and power": {
		changeRadio(radio24, func(r *router.Radio) { r.Mode, r.WidthMHz, r.TxPowerPercent = "b+g+n", 40, 60 }),
		`wlan_others.cgi BeaconInterval=100&Coexistence=1&ControlSideband=0&DtimPeriod=3&EnableUniqueSSID=0&FragThreshold=2346&GlobalMaxClients=64&HT_BW=1&HT_GI=1&Pmf=disabled&RTS_Threshold=2347&TxPower=60&TxPreamble=1&WirelessMode=9&sysSubmit=Apply`,
	},
	"5GHz mode and width": {
		changeRadio(radio5, func(r *router.Radio) { r.Mode, r.WidthMHz = "ac", 40 }),
		`wlan5_others.cgi AirtimeFairness=1&Bandwidth=40&BeaconInterval=100&Beamforming=1&Country=0&DtimInterval=3&EnableRoaming=1&EnableRoaming_flag=1&EnableSDfs=0&EnableScs=true&EnableTDWR=1&EnableUniqueSSID=0&Pmf=disabled&ShortGI=1&Wirelessband=11ac&sysSubmit=Apply`,
	},
}

func TestSaveRadios(t *testing.T) {
	for name, tc := range radioEdits {
		t.Run(name, func(t *testing.T) {
			f := newFakeWiFi()
			ed := untested[router.Editor[router.Radio]](t)(router.Editable(openWiFi(t, f).WiFi.Radios))
			if err := router.Save(t.Context(), ed, tc.edit); err != nil {
				t.Error(err)
			}
			equal(t, f.forms, []string{tc.form})
		})
	}
}

func TestRadioEditor(t *testing.T) {
	t.Parallel()
	valid := map[string]radioEdit{}
	for name, tc := range radioEdits {
		valid[name] = tc.edit
	}
	old := radio5
	old.WidthMHz = 40
	refuse := func(r router.Radio, want string, change func(*router.Radio)) drivertest.Refusal[router.Radio] {
		return drivertest.Refusal[router.Radio]{Edit: changeRadio(r, change), Want: want}
	}
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.Radio] { return r.WiFi.Radios }, drivertest.Edits[router.Radio]{
		Valid: valid,
		Stale: radioEdit{Before: &old, After: &radio5},
		Refused: map[string]drivertest.Refusal[router.Radio]{
			"empty":       {Edit: radioEdit{}, Want: "empty edit"},
			"remove":      {Edit: radioEdit{Before: &radio5}, Want: "added or removed"},
			"channel 14":  {Edit: fixChannel(radio24, 14), Want: "no channel 14; use one of 1, 2"},
			"channel 132": {Edit: fixChannel(radio5, 132), Want: "no channel 132"},
			"both pages":  refuse(radio5, "two changes", func(r *router.Radio) { r.Enabled, r.WidthMHz = false, 40 }),
			"width":       refuse(radio5, "160 MHz in mode ax; use one of 20, 40, 80", func(r *router.Radio) { r.WidthMHz = 160 }),
			"old mode":    refuse(radio24, "40 MHz in mode b+g", func(r *router.Radio) { r.Mode, r.WidthMHz = "b+g", 40 }),
			"mode":        refuse(radio5, `no mode "be"; use one of ax, ac, a+n`, func(r *router.Radio) { r.Mode = "be" }),
			"power":       refuse(radio24, "50% of its power", func(r *router.Radio) { r.TxPowerPercent = 50 }),
			"5GHz power":  refuse(radio5, "cannot change the power", func(r *router.Radio) { r.TxPowerPercent = 50 }),
			"mac":         refuse(radio5, "cannot change", func(r *router.Radio) { r.MAC = "02:00:00:00:00:99" }),
		}})
}

func TestRadioImpact(t *testing.T) {
	r := openWiFi(t, newFakeWiFi())
	if got := impact(t, r.WiFi.Radios, fixChannel(radio5, 52)); got.Reconnect != nil || !strings.Contains(got.Warning, "radars also use channel 52") {
		t.Errorf("by cable: got %+v", got)
	}
	onWiFi(t)
	if got := impact(t, r.WiFi.Radios, fixChannel(radio5, 120)); got.Lockout || got.Reconnect == nil || got.Reconnect.Timeout != 12*time.Minute {
		t.Errorf("channel: got %+v", got)
	}
	if got := impact(t, r.WiFi.Radios, radioEdits["5GHz off"].edit); !got.Lockout || !strings.Contains(got.Warning, "disconnected") {
		t.Errorf("off: got %+v", got)
	}
}
