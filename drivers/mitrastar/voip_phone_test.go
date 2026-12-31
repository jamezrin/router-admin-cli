package mitrastar

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

type phoneEdit = router.Edit[router.PhoneSettings]

func TestPhoneSettings(t *testing.T) {
	t.Parallel()
	spain := router.PhoneSettings{Region: "ES", CallService: router.CallServiceEurope}
	chile := router.PhoneSettings{Region: "CL", CallService: router.CallServiceEurope}
	usa := router.PhoneSettings{Region: "ES", CallService: router.CallServiceUSA}
	pick := func(r *router.Router) router.Reader[router.PhoneSettings] { return r.VoIP.Phone }

	equal(t, get(t, pick(saved(t, nil))), spain)
	page := strings.Replace(fixture(t, phonePage+".html"), `VALUE="ES"`, `VALUE="FR"`, 1)
	if got, err := pick(saved(t, map[string]string{phonePage: page})).Get(t.Context()); err == nil {
		t.Errorf("got %v for an unknown region, want an error", got)
	}

	drivertest.RunSetting(t, suite, pick, drivertest.Edits[router.PhoneSettings]{
		Valid: map[string]phoneEdit{"region": {Before: &spain, After: &chile}, "call service": {Before: &spain, After: &usa}},
		Stale: phoneEdit{Before: &chile, After: &spain},
		Refused: map[string]drivertest.Refusal[router.PhoneSettings]{
			"empty":   {Want: "empty edit"},
			"region":  {Edit: phoneEdit{Before: &spain, After: &router.PhoneSettings{Region: "FR", CallService: router.CallServiceEurope}}, Want: "unknown region"},
			"service": {Edit: phoneEdit{Before: &spain, After: &router.PhoneSettings{Region: "ES", CallService: "x"}}, Want: "unknown call service"},
			"both":    {Edit: phoneEdit{Before: &spain, After: &router.PhoneSettings{Region: "CL", CallService: router.CallServiceUSA}}, Want: "at once"},
		},
	})

	for want, after := range map[string]router.PhoneSettings{
		"ismodify=1 Call_Service_data=1":                                         usa,
		"Region_Setting_data=CL Country_code=45 rebootFlag=1 RestartBtn=RESTART": chile,
	} {
		s := pick(saved(t, nil)).(router.Setting[router.PhoneSettings])
		c, err := router.PlanSetting(t.Context(), s, phoneEdit{Before: &spain, After: &after})
		if restarts := after == chile; err != nil || (c.Impact.Reconnect != nil) != restarts || strings.Contains(c.Impact.Warning, "restarts") != restarts {
			t.Errorf("%v: got %+v, %v", after, c.Impact, err)
		}
		form := saveForm(t, func(r *router.Router) error {
			return router.SaveSetting(t.Context(), pick(r).(router.Setting[router.PhoneSettings]), phoneEdit{Before: &spain, After: &after})
		})
		equal(t, form, fields(t, want))
	}
}

func TestSpeedDial(t *testing.T) {
	t.Parallel()
	type edit = router.Edit[router.SpeedDial]
	home := router.SpeedDial{Key: 1, Number: "600000001", Name: "Home"}
	last := router.SpeedDial{Key: 10, Number: "600000010"}
	added := router.SpeedDial{Key: 3, Number: "*31#600", Name: "Mum & Dad"}
	moved := router.SpeedDial{Key: 2, Number: "600000002", Name: "Home"}
	pick := func(r *router.Router) router.Lister[router.SpeedDial] { return r.VoIP.SpeedDial }

	equal(t, list(t, pick(saved(t, nil))), []router.SpeedDial{home, last})

	valid := map[string]edit{"add": {After: &added}, "move": {Before: &home, After: &moved}, "remove": {Before: &last}}
	refuse := func(s router.SpeedDial, want string) drivertest.Refusal[router.SpeedDial] {
		return drivertest.Refusal[router.SpeedDial]{Edit: edit{After: &s}, Want: want}
	}
	drivertest.RunEditor(t, suite, pick, drivertest.Edits[router.SpeedDial]{
		Valid: valid,
		Stale: edit{Before: &added},
		Refused: map[string]drivertest.Refusal[router.SpeedDial]{
			"empty":       {Want: "empty edit"},
			"key 0":       refuse(router.SpeedDial{Number: "1"}, "1 to 10"),
			"key 11":      refuse(router.SpeedDial{Key: 11, Number: "1"}, "1 to 10"),
			"used key":    refuse(router.SpeedDial{Key: 10, Number: "1"}, "already used"),
			"no number":   refuse(router.SpeedDial{Key: 2, Name: "x"}, "1 to 15 digits"),
			"letters":     refuse(router.SpeedDial{Key: 2, Number: "12a"}, "1 to 15 digits"),
			"long number": refuse(router.SpeedDial{Key: 2, Number: strings.Repeat("1", 16)}, "1 to 15 digits"),
			"long name":   refuse(router.SpeedDial{Key: 2, Number: "1", Name: strings.Repeat("a", 32)}, "31 characters"),
		},
	})

	// Every key is sent, whatever changes.
	for name, now := range map[string][]router.SpeedDial{"add": {home, added, last}, "move": {moved, last}, "remove": {home}} {
		want := url.Values{"ismodify": {"1"}}
		for i := range speedDialKeys {
			want.Set("pborignum"+strconv.Itoa(i+1), "")
			want.Set("pbname"+strconv.Itoa(i+1), "")
		}
		for _, s := range now {
			want.Set("pborignum"+strconv.Itoa(s.Key), s.Number)
			want.Set("pbname"+strconv.Itoa(s.Key), s.Name)
		}
		equal(t, saveForm(t, func(r *router.Router) error {
			return router.Save(t.Context(), pick(r).(router.Editor[router.SpeedDial]), valid[name])
		}), want)
	}
}
