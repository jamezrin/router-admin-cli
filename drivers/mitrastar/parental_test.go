package mitrastar

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	savedParental = map[string]string{"pcpname": "tablet", "UserCustom": "02:00:00:00:00:20",
		"FWRCfg_Mon_H": "Yes", "FWRCfg_Fri_H": "Yes", "FWRCfg_Start_hour": "8", "FWRCfg_Start_minute": "0", "FWRCfg_End_hour": "14", "FWRCfg_End_minute": "5"}
	tablet = router.ParentalRule{ID: "2", Name: "tablet", MAC: "02:00:00:00:00:20", Days: router.Monday | router.Friday, From: 8 * 60, To: 14*60 + 5}
	night  = router.ParentalRule{Name: "night", MAC: "02:00:00:00:00:30", Days: router.EveryDay &^ router.Sunday, From: 22 * 60, To: 23*60 + 59}
)

// serveParental imitates the rows, which were not seen: they are what the headings and
// the page's scripts suggest.
func (f *fakeSecurity) serveParental(form url.Values) string {
	if form.Get("delFlag") == "1" {
		for id := range strings.SplitSeq(strings.TrimSuffix(form.Get("rm_lst"), ","), ",") {
			n, _ := strconv.Atoi(id)
			f.parental[n-1] = nil
		}
	}
	var b strings.Builder
	count := 0
	for i, r := range f.parental {
		if r == nil {
			continue
		}
		count++
		fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td>", r["pcpname"], strings.ToUpper(r["UserCustom"]))
		for _, d := range parentalDays {
			mark := "&nbsp;"
			if r["FWRCfg_"+d+"_H"] == "Yes" {
				mark = "x"
			}
			fmt.Fprintf(&b, "<td>%s</td>", mark)
		}
		fmt.Fprintf(&b, `<td>%s:%s</td><td>%s:%s</td><td><input type="checkbox" onclick="removeEntry(%d);"></td></tr>`,
			r["FWRCfg_Start_hour"], r["FWRCfg_Start_minute"], r["FWRCfg_End_hour"], r["FWRCfg_End_minute"], i+1)
	}
	return f.page(parentalPage, `currentCount = parseInt("0"`, fmt.Sprintf(`currentCount = parseInt("%d"`, count), "</tbody>", b.String()+"</tbody>")
}

func (f *fakeSecurity) addParental(form url.Values) string {
	if form.Get("Addflag") == "1" {
		n, _ := strconv.Atoi(form.Get("CAEntry"))
		rule := map[string]string{}
		for k := range form {
			rule[k] = form.Get(k)
		}
		for len(f.parental) <= n {
			f.parental = append(f.parental, nil)
		}
		f.parental[n] = rule
	}
	free := 0
	for free < len(f.parental) && f.parental[free] != nil {
		free++
	}
	return f.page(parentalAddPage, `parseInt("1"`, fmt.Sprintf(`parseInt("%d"`, free+1))
}

type parentalEdit = router.Edit[router.ParentalRule]

func TestParentalPages(t *testing.T) {
	if got := list(t, saved(t, nil).Security.Parental); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	page := newFakeSecurity(t).serveParental(nil)
	read := func(page string) ([]router.ParentalRule, error) {
		return saved(t, map[string]string{parentalPage: page}).Security.Parental.List(t.Context())
	}
	got, err := read(page)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, got, []router.ParentalRule{tablet})
	for old, new := range map[string]string{
		"<td>x</td>": "<td>?</td>", "14:5": "late", "removeEntry(2)": "", `currentCount = parseInt("1"`: `currentCount = parseInt("2"`, "<td>tablet</td>": "",
	} {
		if v, err := read(strings.Replace(page, old, new, 1)); err == nil {
			t.Errorf("got %v with %q instead of %q, want an error", v, new, old)
		}
	}
}

func TestParentalEditor(t *testing.T) {
	t.Parallel()
	add := func(change func(*router.ParentalRule)) parentalEdit {
		return parentalEdit{After: edited(night, change)}
	}
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.ParentalRule] { return r.Security.Parental }, drivertest.Edits[router.ParentalRule]{
		Valid: map[string]parentalEdit{"add": {After: &night}, "remove": {Before: &tablet}},
		Stale: parentalEdit{Before: edited(tablet, func(r *router.ParentalRule) { r.To++ })},
		Refused: map[string]drivertest.Refusal[router.ParentalRule]{
			"empty":             {Want: "empty edit"},
			"replace":           {Edit: parentalEdit{Before: &tablet, After: edited(tablet, func(r *router.ParentalRule) { r.To++ })}, Want: "remove it and add another"},
			"long name":         {Edit: add(func(r *router.ParentalRule) { r.Name = strings.Repeat("a", 18) }), Want: "1 to 17"},
			"markup in name":    {Edit: add(func(r *router.ParentalRule) { r.Name = "a<b" }), Want: "name must"},
			"bad mac":           {Edit: add(func(r *router.ParentalRule) { r.MAC = "" }), Want: "not a MAC"},
			"no days":           {Edit: add(func(r *router.ParentalRule) { r.Days = 0 }), Want: "one day"},
			"past midnight":     {Edit: add(func(r *router.ParentalRule) { r.To = 7 * 60 }), Want: "from 22:00 to 23:59, and another from 00:00 to 07:00"},
			"ends as it starts": {Edit: add(func(r *router.ParentalRule) { r.To = r.From }), Want: "end after"},
		}})
}

func TestParentalForms(t *testing.T) {
	f := newFakeSecurity(t)
	ed := editorOf(t, openSecurity(t, f).Parental)
	for _, e := range []parentalEdit{{After: &night}, {Before: &tablet}} {
		if err := router.Save(t.Context(), ed, e); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, f.forms, []string{
		"Addflag=1&CAEntry=0&FWRCfg_End_hour=23&FWRCfg_End_minute=59&FWRCfg_Fri_H=Yes&FWRCfg_Mon_H=Yes&FWRCfg_Sat_H=Yes" +
			"&FWRCfg_Start_hour=22&FWRCfg_Start_minute=0&FWRCfg_Sun_H=No&FWRCfg_Thu_H=Yes&FWRCfg_Tue_H=Yes&FWRCfg_Wed_H=Yes" +
			"&PCPenableck=Enable&UserCustom=02%3A00%3A00%3A00%3A00%3A30&pcpname=night&serviceAction=Block&userselect=1",
		"delFlag=1&rm_lst=2%2C",
	})
}

func TestFullParentalTable(t *testing.T) {
	f := newFakeSecurity(t)
	f.parental = nil
	for range 20 {
		f.parental = append(f.parental, savedParental)
	}
	err := router.Save(t.Context(), editorOf(t, openSecurity(t, f).Parental), parentalEdit{After: &night})
	if err == nil || !strings.Contains(err.Error(), "already has 20") || len(f.forms) != 0 {
		t.Errorf("got %v after %d writes", err, len(f.forms))
	}
}

func TestParentalRuleForOwnComputer(t *testing.T) {
	ed := editorOf(t, openSecurity(t, newFakeSecurity(t)).Parental)
	for mac, lockout := range map[string]bool{"02:00:00:00:00:10": true, "02:00:00:00:00:30": false} {
		c, err := router.Plan(t.Context(), ed, parentalEdit{After: edited(night, func(r *router.ParentalRule) { r.MAC = mac })})
		if err != nil || c.Impact.Lockout != lockout {
			t.Errorf("%s: got %+v, %v", mac, c.Impact, err)
		}
	}
}
