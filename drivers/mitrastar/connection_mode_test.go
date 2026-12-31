package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func replaceAll(s string, pairs ...string) string { return strings.NewReplacer(pairs...).Replace(s) }

var modeOf = drivertest.Extension[router.Reader[ConnectionMode]]("connection-mode")

func modeEdit(before, after string) router.Edit[ConnectionMode] {
	return router.Edit[ConnectionMode]{Before: &ConnectionMode{before}, After: &ConnectionMode{after}}
}

func TestConnectionMode(t *testing.T) {
	f := newFakeWAN(t)
	s, _ := router.Changeable(modeOf(openWAN(t, f)))
	form := map[string]string{
		"submitSave": "1", "sessionKey": "", "wan_dhcpEnable": "1", "natEnable": "Disabled", "mode": "2", "wan_PPPGetIP": "Dynamic",
		"wanTypeRadio": "3", "wan_ENCAP": "1483 Bridged Only LLC", "WAN_IPAddr": "0.0.0.0", "WAN_Subnet": "0.0.0.0", "WAN_Gateway": "0.0.0.0",
		"pppUserName": "user@example", "pppPassword": "made-up", "restoreFlag": "1",
	}
	if err := router.SaveSetting(t.Context(), s, modeEdit("multi", "single")); err != nil {
		t.Fatal(err)
	}
	wantForm(t, f, connectionModePage, form)
	f.forms, f.paths = nil, nil
	if err := router.SaveSetting(t.Context(), s, modeEdit("single", "multi")); err != nil {
		t.Fatal(err)
	}
	wantForm(t, f, connectionModePage, overlay(form, map[string]string{"natEnable": "Enable", "mode": "0", "wanTypeRadio": "2", "wan_ENCAP": "PPPoE LLC"}))

	for after, lockout := range map[string]bool{"single": true, "multi": false} {
		i, err := connectionMode{}.Impact(t.Context(), modeEdit("", after))
		if err != nil || i.Lockout != lockout || i.Reconnect == nil {
			t.Errorf("%s: got %+v, %v", after, i, err)
		}
	}
}

func TestConnectionModeSetting(t *testing.T) {
	drivertest.RunSetting(t, suite, modeOf, drivertest.Edits[ConnectionMode]{
		Valid:   map[string]router.Edit[ConnectionMode]{"single": modeEdit("multi", "single")},
		Stale:   modeEdit("single", "multi"),
		Refused: map[string]drivertest.Refusal[ConnectionMode]{"unknown": {Edit: modeEdit("multi", "x"), Want: "multi or single"}},
	})
}

func TestPPPoEPassthrough(t *testing.T) {
	of := drivertest.Extension[router.Reader[PPPoEPassthrough]]("pppoe-passthrough")
	turnOn := router.Edit[PPPoEPassthrough]{Before: &PPPoEPassthrough{}, After: &PPPoEPassthrough{true}}
	f := newFakeWAN(t)
	s, _ := router.Changeable(of(openWAN(t, f)))
	if err := router.SaveSetting(t.Context(), s, turnOn); err != nil {
		t.Fatal(err)
	}
	wantForm(t, f, passthroughPage, map[string]string{"enableFlag": "1"})
	drivertest.RunSetting(t, suite, of, drivertest.Edits[PPPoEPassthrough]{
		Valid: map[string]router.Edit[PPPoEPassthrough]{"on": turnOn},
		Stale: router.Edit[PPPoEPassthrough]{Before: turnOn.After, After: turnOn.Before},
	})
}
