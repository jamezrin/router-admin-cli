package mitrastar

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

type offTimeEdit = router.Edit[router.WiFiOffTime]

const weekend = router.Saturday | router.Sunday

var (
	nightOff = router.WiFiOffTime{ID: "1", Name: "Night", Enabled: true, Days: router.EveryDay, From: 60, To: 7 * 60}
	nap      = router.WiFiOffTime{ID: "2", Name: "Nap & rest", Days: weekend, From: 15*60 + 30, To: 23*60 + 59}
	lunch    = router.WiFiOffTime{Name: "mon-fri 14:00-15:05", Enabled: true, Days: router.EveryDay &^ weekend, From: 14 * 60, To: 15*60 + 5}
)

func offTime(t router.WiFiOffTime, change func(*router.WiFiOffTime)) *router.WiFiOffTime {
	change(&t)
	return &t
}

func TestOffTimes(t *testing.T) {
	r := saved(t, nil)
	equal(t, list(t, r.WiFi.OffTimes), []router.WiFiOffTime{nightOff, nap})
	equal(t, get(t, r.WiFi.Schedule), router.WiFiSchedule{})
	equal(t, get(t, r.WiFi.ScheduleClock), router.Clock{Time: time.Date(2026, 12, 31, 19, 47, 58, 0, time.UTC)})

	page, _ := newFakeWiFi().page(t, scheduleListPage)
	for _, part := range []string{"Rule_Name_2", "Tue_icon_1", "class='off'", "15:30", "Status_icon_1", "WLAN_ScheduleList_RuleName_text"} {
		r := saved(t, map[string]string{scheduleListPage: strings.ReplaceAll(page, part, "renamed")})
		if got, err := r.WiFi.OffTimes.List(t.Context()); err == nil {
			t.Errorf("without %s: got %v", part, got)
		}
	}
}

func TestOffTimeEditor(t *testing.T) {
	t.Parallel()
	add := func(change func(*router.WiFiOffTime)) offTimeEdit { return offTimeEdit{After: offTime(lunch, change)} }
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.WiFiOffTime] { return r.WiFi.OffTimes }, drivertest.Edits[router.WiFiOffTime]{
		Valid: map[string]offTimeEdit{
			"add":  {After: &lunch},
			"edit": {Before: &nightOff, After: offTime(nightOff, func(t *router.WiFiOffTime) { t.Enabled, t.To = false, 8*60 })},
			// A name that the panel took stays as it is.
			"turn on": {Before: &nap, After: offTime(nap, func(t *router.WiFiOffTime) { t.Enabled = true })},
		},
		Stale: offTimeEdit{Before: offTime(nightOff, func(t *router.WiFiOffTime) { t.To = 9 * 60 }), After: &nightOff},
		Refused: map[string]drivertest.Refusal[router.WiFiOffTime]{
			"empty":          {Want: "empty edit"},
			"delete":         {Edit: offTimeEdit{Before: &nightOff}, Want: "does not know how to delete"},
			"no days":        {Edit: add(func(t *router.WiFiOffTime) { t.Days = 0 }), Want: "at least one day"},
			"after midnight": {Edit: add(func(t *router.WiFiOffTime) { t.From, t.To = 23*60, 60 }), Want: "cross midnight"},
			"no name":        {Edit: add(func(t *router.WiFiOffTime) { t.Name = "" }), Want: "a name must"},
			"quote":          {Edit: add(func(t *router.WiFiOffTime) { t.Name = `a"b` }), Want: "a name must"},
			"long name":      {Edit: add(func(t *router.WiFiOffTime) { t.Name = strings.Repeat("x", 32) }), Want: "a name must"},
			"same name":      {Edit: add(func(t *router.WiFiOffTime) { t.Name = "Night" }), Want: "already a time"},
			"added off":      {Edit: add(func(t *router.WiFiOffTime) { t.Enabled = false }), Want: "cannot add a time turned off"},
		},
	})
	off := router.WiFiSchedule{}
	on := router.WiFiSchedule{Enabled: true, Force: true}
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.WiFiSchedule] { return r.WiFi.Schedule }, drivertest.Edits[router.WiFiSchedule]{
		Valid: map[string]router.Edit[router.WiFiSchedule]{"on": {Before: &off, After: &on}},
		Stale: router.Edit[router.WiFiSchedule]{Before: &on, After: &off},
	})
}

func TestScheduleForms(t *testing.T) {
	f := newFakeWiFi()
	r := openWiFi(t, f)
	times := untested[router.Editor[router.WiFiOffTime]](t)(router.Editable(r.WiFi.OffTimes))
	schedule := untested[router.Setting[router.WiFiSchedule]](t)(router.Changeable(r.WiFi.Schedule))
	for _, err := range []error{
		router.Save(t.Context(), times, offTimeEdit{After: &lunch}),
		router.Save(t.Context(), times, offTimeEdit{Before: &nap, After: offTime(nap, func(t *router.WiFiOffTime) { t.Enabled = true })}),
		router.SaveSetting(t.Context(), schedule, router.Edit[router.WiFiSchedule]{Before: &router.WiFiSchedule{}, After: &router.WiFiSchedule{Enabled: true}}),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	equal(t, f.forms, []string{
		"wlan_scheduling.cgi Fri=Yes&Mon=Yes&Sat=No&Sun=No&Thu=Yes&Tue=Yes&Wed=Yes&activeflag=0&addflag=1&delflag=0&editflag=0&endhour=15&endminute=05&rulename=mon-fri 14:00-15:05&starthour=14&startminute=00",
		"wlan_scheduling.cgi Fri=No&Mon=No&Sat=Yes&Sun=Yes&Thu=No&Tue=No&Wed=No&activeflag=0&addflag=0&delflag=0&editflag=1&editnum=2&endhour=23&endminute=59&rule_active=1&rulename=Nap & rest&starthour=15&startminute=30",
		"wlan_scheduling.cgi EnableScheduleFlag=Yes&activeflag=1&addflag=0&delflag=0&editflag=0&wlan_force=0",
	})

	for i := len(f.OffTimes); i < maxOffTimes; i++ {
		f.OffTimes = append(f.OffTimes, *offTime(nightOff, func(t *router.WiFiOffTime) { t.Name = fmt.Sprint("t", i) }))
	}
	if err := times.Check(t.Context(), offTimeEdit{After: offTime(lunch, func(t *router.WiFiOffTime) { t.Name = "new" })}); !contains(err, "maximum") {
		t.Errorf("full schedule: got %v", err)
	}
}

func TestScheduleImpact(t *testing.T) {
	f := newFakeWiFi()
	r := openWiFi(t, f)
	onWiFi(t)
	add := offTimeEdit{After: &lunch}
	turnOn := router.Edit[router.WiFiSchedule]{Before: &router.WiFiSchedule{}, After: &router.WiFiSchedule{Enabled: true, Force: true}}
	equal(t, impact(t, r.WiFi.OffTimes, add), router.Impact{}) // the schedule is off
	if got := impact(t, r.WiFi.Schedule, turnOn); !got.Lockout || !strings.Contains(got.Warning, "times that are on (1)") || !strings.Contains(got.Warning, "even for") {
		t.Errorf("turn on: got %+v", got)
	}
	f.Schedule.Enabled = true
	if got := impact(t, r.WiFi.OffTimes, add); !got.Lockout || !strings.Contains(got.Warning, "no WiFi on mon-fri from 14:00 to 15:05") {
		t.Errorf("add: got %+v", got)
	}
	f.OffTimes = nil
	if got := impact(t, r.WiFi.Schedule, turnOn); got.Lockout || !strings.Contains(got.Warning, "no effect") {
		t.Errorf("without times: got %+v", got)
	}
}
