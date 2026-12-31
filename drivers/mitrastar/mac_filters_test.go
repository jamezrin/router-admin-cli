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
	ownFilter   = router.MACFilter{ID: "1", MAC: "02:00:00:00:00:10", Interface: "LAN", Direction: router.FilterIn, Enabled: true}
	oldFilter   = router.MACFilter{ID: "3", MAC: "02:00:00:00:00:20", Interface: "Internet", Direction: router.FilterBoth}
	extraFilter = router.MACFilter{MAC: "02:00:00:00:00:30", Interface: "LAN", Direction: router.FilterIn, Enabled: true}
)

func (f *fakeSecurity) serveFilters(form url.Values) string {
	v := form.Get
	switch v("RuleTypeChange") {
	case "1":
		f.mode = v("RuleTypeSEL")
		f.filters[v("RuleIndexSEL")] = strings.Join([]string{v("RuleActiveRDO_H"), v("InterfaceSEL"), v("DirectionSEL"), v("MacAddrTXT")}, "|")
	case "2":
		delete(f.filters, v("RuleIndexSEL"))
	}
	return f.page(macFiltersPage, `value="0" selected`, `value="0"`, fmt.Sprintf(`value="%s"`, f.mode), fmt.Sprintf(`value="%s" selected`, f.mode))
}

func (f *fakeSecurity) filterList(url.Values) string {
	var b strings.Builder
	for i := range 28 {
		if row, ok := f.filters[strconv.Itoa(i+1)]; ok {
			fmt.Fprintf(&b, "<tr><td>%d</td><td>%s</td></tr>", i+1, strings.ReplaceAll(row, "|", "</td><td>"))
		}
	}
	return f.page(macFilterListPage, "</table>", b.String()+"</table>")
}

type filterEdit = router.Edit[router.MACFilter]

func TestMACFilterPages(t *testing.T) {
	s := saved(t, nil).Security
	if got := list(t, s.MACFilters); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	equal(t, get(t, s.MACFilterMode), router.MACFilterMode{Mode: router.FilterOff})
	equal(t, list(t, openSecurity(t, newFakeSecurity(t)).MACFilters), []router.MACFilter{ownFilter, oldFilter})

	for _, row := range []string{"Maybe|LAN|Incoming|m", "Yes|LAN|Sideways|m", "Yes|eth9|Incoming|m", "Yes|LAN|Incoming"} {
		f := newFakeSecurity(t)
		f.filters["2"] = row
		if v, err := openSecurity(t, f).MACFilters.List(t.Context()); err == nil {
			t.Errorf("got %v for the row %s, want an error", v, row)
		}
	}
}

func TestMACFilterEditor(t *testing.T) {
	t.Parallel()
	add := func(change func(*router.MACFilter)) filterEdit {
		return filterEdit{After: edited(extraFilter, change)}
	}
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.MACFilter] { return r.Security.MACFilters }, drivertest.Edits[router.MACFilter]{
		Valid: map[string]filterEdit{
			"add":     {After: &extraFilter},
			"replace": {Before: &oldFilter, After: edited(oldFilter, func(f *router.MACFilter) { f.Enabled, f.Interface = true, "IPTV_interface" })},
			"remove":  {Before: &oldFilter},
		},
		Stale: filterEdit{Before: edited(oldFilter, func(f *router.MACFilter) { f.Enabled = true })},
		Refused: map[string]drivertest.Refusal[router.MACFilter]{
			"empty":         {Want: "empty edit"},
			"bad mac":       {Edit: add(func(f *router.MACFilter) { f.MAC = "nope" }), Want: "not a MAC"},
			"multicast mac": {Edit: add(func(f *router.MACFilter) { f.MAC = "01:00:5e:00:00:01" }), Want: "single device"},
			"interface":     {Edit: add(func(f *router.MACFilter) { f.Interface = "DMZ" }), Want: "LAN, Internet, VoIP_interface"},
			"direction":     {Edit: add(func(f *router.MACFilter) { f.Direction = "" }), Want: "unknown direction"},
			"same filter":   {Edit: add(func(f *router.MACFilter) { f.MAC = ownFilter.MAC }), Want: "filter 1 is the same"},
		}})
}

func TestMACFilterForms(t *testing.T) {
	f := newFakeSecurity(t)
	f.mode = "1"
	delete(f.filters, "1")
	ed := editorOf(t, openSecurity(t, f).MACFilters)
	added := *edited(extraFilter, func(f *router.MACFilter) { f.ID = "1" })
	off := *edited(added, func(f *router.MACFilter) { f.Enabled = false })
	for _, e := range []filterEdit{{After: &extraFilter}, {Before: &added, After: &off}, {Before: &off}} {
		if err := router.Save(t.Context(), ed, e); err != nil {
			t.Fatal(err)
		}
	}
	const add = "DirectionSEL=Incoming&HiddenRuleTypeIndex=1&InterfaceSEL=br0&MacAddrTXT=02%3A00%3A00%3A00%3A00%3A30&RuleActiveRDO_H=Yes&RuleIndexSEL=1&RuleTypeChange=1&RuleTypeSEL=1"
	equal(t, f.forms, []string{add, strings.Replace(add, "=Yes", "=No", 1),
		"HiddenRuleTypeIndex=1&MacAddrTXT=02%3A00%3A00%3A00%3A00%3A30&RuleIndexSEL=1&RuleTypeChange=2&RuleTypeSEL=1"})
}

func TestFullMACFilterTable(t *testing.T) {
	f := newFakeSecurity(t)
	for i := range 28 {
		f.filters[strconv.Itoa(i+1)] = fmt.Sprintf("Yes|LAN|Incoming|02:00:00:00:01:%02x", i)
	}
	err := router.Save(t.Context(), editorOf(t, openSecurity(t, f).MACFilters), filterEdit{After: &extraFilter})
	if err == nil || !strings.Contains(err.Error(), "already has 28") || len(f.forms) != 0 {
		t.Errorf("got %v after %d writes", err, len(f.forms))
	}
}

func modes(before, after router.FilterMode) router.Edit[router.MACFilterMode] {
	return router.Edit[router.MACFilterMode]{Before: &router.MACFilterMode{Mode: before}, After: &router.MACFilterMode{Mode: after}}
}

func TestMACFilterMode(t *testing.T) {
	t.Parallel()
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.MACFilterMode] { return r.Security.MACFilterMode }, drivertest.Edits[router.MACFilterMode]{
		Valid:   map[string]router.Edit[router.MACFilterMode]{"allow": modes("off", "allow"), "deny": modes("off", "deny")},
		Stale:   modes("deny", "off"),
		Refused: map[string]drivertest.Refusal[router.MACFilterMode]{"empty": {Want: "empty edit"}, "unknown": {Edit: modes("off", "some"), Want: "unknown filter mode"}},
	})
}

func TestMACFilterModeForm(t *testing.T) {
	f := newFakeSecurity(t)
	if err := router.SaveSetting(t.Context(), settingOf(t, openSecurity(t, f).MACFilterMode), modes("off", "allow")); err != nil {
		t.Fatal(err)
	}
	equal(t, f.forms, []string{"DirectionSEL=Incoming&HiddenRuleTypeIndex=1&InterfaceSEL=br0&MacAddrTXT=02%3A00%3A00%3A00%3A00%3A10&RuleActiveRDO_H=Yes&RuleIndexSEL=1&RuleTypeChange=1&RuleTypeSEL=2"})

	f = newFakeSecurity(t)
	f.filters = nil
	if err := settingOf(t, openSecurity(t, f).MACFilterMode).Check(t.Context(), modes("off", "deny")); err == nil || !strings.Contains(err.Error(), "add one first") {
		t.Errorf("got %v without filters", err)
	}
}

func TestMACFiltersProtectTheirUser(t *testing.T) {
	ownOff := edited(ownFilter, func(f *router.MACFilter) { f.Enabled = false })
	ownOut := edited(ownFilter, func(f *router.MACFilter) { f.Direction = router.FilterOut })
	for name, tc := range map[string]struct {
		mode    string
		own     string // the row of the user's computer, if any
		filter  filterEdit
		setMode router.FilterMode
		refused bool
		lockout bool
	}{
		"allow without own device":    {mode: "0", setMode: "allow", refused: true},
		"allow with own device off":   {mode: "0", own: "No|LAN|Incoming|02:00:00:00:00:10", setMode: "allow", refused: true},
		"allow with it on another":    {mode: "0", own: "Yes|ppp0|Incoming|02:00:00:00:00:10", setMode: "allow", refused: true},
		"allow with own device":       {mode: "0", own: "Yes|br0|All|02:00:00:00:00:10", setMode: "allow"},
		"deny with own device":        {mode: "0", own: "Yes|LAN|Incoming|02:00:00:00:00:10", setMode: "deny", lockout: true},
		"deny without it":             {mode: "0", setMode: "deny"},
		"remove own from allow list":  {mode: "2", own: "Yes|LAN|Incoming|02:00:00:00:00:10", filter: filterEdit{Before: &ownFilter}, refused: true},
		"disable own in allow list":   {mode: "2", own: "Yes|LAN|Incoming|02:00:00:00:00:10", filter: filterEdit{Before: &ownFilter, After: ownOff}, refused: true},
		"own only outgoing in allow":  {mode: "2", own: "Yes|LAN|Incoming|02:00:00:00:00:10", filter: filterEdit{Before: &ownFilter, After: ownOut}, refused: true},
		"add own to deny list":        {mode: "1", filter: filterEdit{After: &ownFilter}, lockout: true},
		"add own while off":           {mode: "0", filter: filterEdit{After: &ownFilter}},
		"add other to deny list":      {mode: "1", filter: filterEdit{After: &extraFilter}},
		"take own from the deny list": {mode: "1", own: "Yes|LAN|Incoming|02:00:00:00:00:10", filter: filterEdit{Before: &ownFilter}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSecurity(t)
			f.mode = tc.mode
			delete(f.filters, "1")
			if tc.own != "" {
				f.filters["1"] = tc.own
			}
			s := openSecurity(t, f)
			var (
				c   router.Change
				err error
			)
			if tc.setMode != "" {
				c, err = router.PlanSetting(t.Context(), settingOf(t, s.MACFilterMode), modes("off", tc.setMode))
			} else {
				c, err = router.Plan(t.Context(), editorOf(t, s.MACFilters), tc.filter)
			}
			if (err != nil) != tc.refused || c.Impact.Lockout != tc.lockout {
				t.Errorf("got %+v, %v", c.Impact, err)
			}
		})
	}
}
