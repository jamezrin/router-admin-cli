package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	schedulePage     = "wlan_scheduling.cgi"
	scheduleListPage = "schedule_list.cgi"

	maxOffTimes = 20
)

// The pages write names in JavaScript without escaping them, so other
// characters could break the panel.
var offTimeNameRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9 _.,:-]{0,29}[A-Za-z0-9])?$`)

// Names of the days in the pages, in the order of router.Days.
var scheduleDays = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

func (d device) offTimes(ctx context.Context) ([]router.WiFiOffTime, error) {
	p, err := d.page(ctx, scheduleListPage)
	if err != nil {
		return nil, err
	}
	if !p.has("WLAN_ScheduleList_RuleName_text") {
		p.fail("schedule not found")
	}
	var out []router.WiFiOffTime
	for i := 1; p.has(fmt.Sprintf("Rule_Name_%d", i)); i++ {
		t := router.WiFiOffTime{
			ID:      strconv.Itoa(i),
			Name:    p.text(fmt.Sprintf("Rule_Name_%d", i)),
			Enabled: iconOn(p.attr(fmt.Sprintf("Status_icon_%d", i), "src")),
			From:    p.timeOfDay(fmt.Sprintf("start_time_value_%d", i)),
			To:      p.timeOfDay(fmt.Sprintf("end_time_value_%d", i)),
		}
		for n, day := range scheduleDays {
			switch class := p.attr(fmt.Sprintf("%s_icon_%d", day, i), "class"); class {
			case "on":
				t.Days |= 1 << n
			case "off":
			default:
				p.fail("unknown state %q of a day", class)
			}
		}
		out = append(out, t)
	}
	if rows := p.doc.Find("tr").Length() - 1; p.err == nil && rows != len(out) {
		p.fail("read %d times out of %d", len(out), rows)
	}
	return out, p.err
}

func (p *page) timeOfDay(id string) router.TimeOfDay {
	t, err := router.ParseTimeOfDay(p.text(id))
	if err != nil {
		p.fail("%s is not a time", id)
	}
	return t
}

// clock reads the time of the router, such as "Thu Dec 31 19:47:58 UTC 2026".
func (d device) clock(ctx context.Context) (router.Clock, error) {
	p, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return router.Clock{}, err
	}
	t, err := time.Parse(time.UnixDate, p.text("MLG_Current_Time_Date_Value"))
	if err != nil {
		p.fail("the time is not readable")
	}
	return router.Clock{Time: t}, p.err
}

// offTimeEditor implements router.Editor.
type offTimeEditor struct{ writer }

var _ router.Impacter[router.Edit[router.WiFiOffTime]] = offTimeEditor{}

func (w offTimeEditor) Limits(context.Context) (any, error) {
	return router.ListLimits{MaxItems: maxOffTimes}, nil
}

func (w offTimeEditor) List(ctx context.Context) ([]router.WiFiOffTime, error) {
	return w.offTimes(ctx)
}

func (w offTimeEditor) Check(ctx context.Context, e router.Edit[router.WiFiOffTime]) error {
	_, err := w.prepare(ctx, e)
	return err
}

func (w offTimeEditor) Apply(ctx context.Context, e router.Edit[router.WiFiOffTime]) error {
	form, err := w.prepare(ctx, e)
	if err != nil {
		return err
	}
	return w.post(ctx, "/cgi-bin/"+schedulePage, form)
}

func (w offTimeEditor) prepare(ctx context.Context, e router.Edit[router.WiFiOffTime]) (url.Values, error) {
	if e.Before == nil && e.After == nil {
		return nil, errEmptyEdit
	}
	all, err := w.offTimes(ctx)
	if err != nil {
		return nil, err
	}
	found := e.Before == nil
	for _, t := range all {
		found = found || t == *e.Before
	}
	if !found {
		return nil, router.ErrStale
	}
	if e.After == nil {
		return nil, errors.New("this program does not know how to delete a time from this router: turn it off, or delete it in the web panel")
	}
	a := *e.After
	if err := checkOffTime(all, e); err != nil {
		return nil, err
	}
	form := url.Values{
		"activeflag":  {"0"},
		"addflag":     {bit(e.Before == nil)},
		"editflag":    {bit(e.Before != nil)},
		"delflag":     {"0"},
		"rulename":    {a.Name},
		"starthour":   {fmt.Sprintf("%02d", a.From.Hour())},
		"startminute": {fmt.Sprintf("%02d", a.From.Minute())},
		"endhour":     {fmt.Sprintf("%02d", a.To.Hour())},
		"endminute":   {fmt.Sprintf("%02d", a.To.Minute())},
	}
	for i, day := range scheduleDays {
		form.Set(day, yesNo(a.Days.Has(1<<i)))
	}
	if e.Before != nil {
		form.Set("editnum", e.Before.ID)
		form.Set("rule_active", bit(a.Enabled))
	}
	return form, nil
}

func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

func checkOffTime(all []router.WiFiOffTime, e router.Edit[router.WiFiOffTime]) error {
	a := *e.After
	if e.Before == nil && len(all) >= maxOffTimes {
		return fmt.Errorf("the schedule already has %d times, its maximum", maxOffTimes)
	}
	if e.Before == nil && !a.Enabled {
		return errors.New("this router cannot add a time turned off: add it and then turn it off")
	}
	if a.Days == 0 {
		return errors.New("choose at least one day")
	}
	if a.To <= a.From {
		return errors.New("the end must be after the start: to cross midnight, add one time until 23:59 and another one from 00:00 for the next days")
	}
	if e.Before != nil && a.Name == e.Before.Name {
		return nil
	}
	if !offTimeNameRe.MatchString(a.Name) {
		return errors.New("a name must have 1 to 31 letters, digits, spaces or _.,:- and start and end with a letter or digit")
	}
	for _, t := range all {
		if t.Name == a.Name {
			return fmt.Errorf("there is already a time called %q", a.Name)
		}
	}
	return nil
}

// Impact implements router.Impacter.
func (w offTimeEditor) Impact(ctx context.Context, e router.Edit[router.WiFiOffTime]) (router.Impact, error) {
	s, err := w.schedule(ctx)
	if err != nil || !s.Enabled || !e.After.Enabled {
		return router.Impact{}, err
	}
	return w.scheduleImpact(ctx, s.Force, fmt.Sprintf("there is no WiFi on %s from %s to %s", e.After.Days, e.After.From, e.After.To))
}

// scheduleImpact tells if this computer depends on the WiFi.
func (d device) scheduleImpact(ctx context.Context, force bool, warning string) (router.Impact, error) {
	if force {
		warning += ", even for the devices that are using it"
	}
	own, err := d.ownStations(ctx)
	return router.Impact{Warning: warning, Lockout: len(own) > 0}, err
}

func (d device) schedule(ctx context.Context) (router.WiFiSchedule, error) {
	p, err := d.page(ctx, schedulePage)
	if err != nil {
		return router.WiFiSchedule{}, err
	}
	s := router.WiFiSchedule{Enabled: p.checked("radio"), Force: p.checked("wlan_force_off")}
	if s.Enabled == p.checked("radio2") {
		p.fail("it is not clear whether the schedule is on")
	}
	return s, p.err
}

// scheduleSwitch implements router.Setting.
type scheduleSwitch struct{ writer }

var _ router.Impacter[router.Edit[router.WiFiSchedule]] = scheduleSwitch{}

func (w scheduleSwitch) Get(ctx context.Context) (router.WiFiSchedule, error) { return w.schedule(ctx) }

func (w scheduleSwitch) Check(ctx context.Context, e router.Edit[router.WiFiSchedule]) error {
	if e.Before == nil || e.After == nil {
		return errEmptyEdit
	}
	now, err := w.schedule(ctx)
	if err == nil && now != *e.Before {
		err = router.ErrStale
	}
	return err
}

func (w scheduleSwitch) Apply(ctx context.Context, e router.Edit[router.WiFiSchedule]) error {
	if err := w.Check(ctx, e); err != nil {
		return err
	}
	return w.post(ctx, "/cgi-bin/"+schedulePage, url.Values{
		"activeflag":         {"1"},
		"addflag":            {"0"},
		"editflag":           {"0"},
		"delflag":            {"0"},
		"wlan_force":         {bit(e.After.Force)},
		"EnableScheduleFlag": {yesNo(e.After.Enabled)},
	})
}

// Impact implements router.Impacter.
func (w scheduleSwitch) Impact(ctx context.Context, e router.Edit[router.WiFiSchedule]) (router.Impact, error) {
	if !e.After.Enabled {
		return router.Impact{}, nil
	}
	all, err := w.offTimes(ctx)
	if err != nil {
		return router.Impact{}, err
	}
	on := 0
	for _, t := range all {
		if t.Enabled {
			on++
		}
	}
	if on == 0 {
		return router.Impact{Warning: "no time of the schedule is turned on, so it has no effect"}, nil
	}
	return w.scheduleImpact(ctx, e.After.Force, fmt.Sprintf("there is no WiFi during the times that are on (%d), which may be now", on))
}
