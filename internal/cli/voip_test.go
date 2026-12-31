package cli

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestVoIPPhone(t *testing.T) {
	phone := &memSetting[router.PhoneSettings]{router.PhoneSettings{Region: "ES", CallService: router.CallServiceEurope}}
	d := &fakeDriver{extend: func(r *router.Router) { r.VoIP.Phone = phone }}
	if out, err := runOn(t, d, "voip", "phone", "set", "--region", "cl", "--yes"); err != nil {
		t.Fatal(out, err)
	}
	if want := (router.PhoneSettings{Region: "CL", CallService: router.CallServiceEurope}); phone.v != want {
		t.Errorf("got %+v, want %+v", phone.v, want)
	}
}

func TestSpeedDial(t *testing.T) {
	home := router.SpeedDial{Key: 1, Number: "600000001", Name: "Home"}
	list := &fakeList[router.SpeedDial]{items: []router.SpeedDial{home}}
	d := &fakeDriver{extend: func(r *router.Router) { r.VoIP.SpeedDial = list }}
	for _, tc := range []struct {
		args []string
		want []router.SpeedDial
	}{
		{[]string{"set", "2", "600000002", "--name", "Work"}, []router.SpeedDial{home, {Key: 2, Number: "600000002", Name: "Work"}}},
		{[]string{"set", "2", "600000003"}, []router.SpeedDial{home, {Key: 2, Number: "600000003", Name: "Work"}}}, // keeps the name
		{[]string{"rm", "1"}, []router.SpeedDial{{Key: 2, Number: "600000003", Name: "Work"}}},
		{[]string{"clear", "--dry-run"}, []router.SpeedDial{{Key: 2, Number: "600000003", Name: "Work"}}},
		{[]string{"set", "1", "600000001", "--name", "Home"}, []router.SpeedDial{{Key: 2, Number: "600000003", Name: "Work"}, home}},
		{[]string{"clear"}, nil},
		{[]string{"clear"}, nil},
	} {
		out, err := runOn(t, d, append(append([]string{"voip", "speed-dial"}, tc.args...), "--yes")...)
		if err != nil || !slices.Equal(list.items, tc.want) {
			t.Errorf("%v: got %+v, %v, want %+v\n%s", tc.args, list.items, err, tc.want, out)
		}
	}
}

func TestVoIPProviders(t *testing.T) {
	d := &fakeDriver{extend: func(r *router.Router) {
		r.VoIP.Providers = router.ListerFunc[router.VoIPProvider](func(context.Context) ([]router.VoIPProvider, error) {
			return []router.VoIPProvider{{Name: "operator", ExpirySeconds: 600}}, nil
		})
	}}
	out, err := runOn(t, d, "voip", "providers")
	if err != nil || !strings.Contains(out, "Registers every  10m0s") || !strings.Contains(out, "Outbound proxy   -") {
		t.Errorf("got %q, %v", out, err)
	}
}
