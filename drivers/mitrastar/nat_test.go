package mitrastar

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// fakeNAT stores the NAT settings and address mappings like the router. No saved
// page has a mapping, so the rows imitate those of the native port forwarding
// table.
type fakeNAT struct {
	mappings       []string // cells from the set to the type
	full, loopback bool
	ignore         bool
	forms          []string
}

func newFakeNAT() *fakeNAT {
	return &fakeNAT{
		mappings: []string{"1|192.168.1.50|0.0.0.0|203.0.113.5|0.0.0.0|One-to-One",
			"2|192.168.1.60|192.168.1.69|203.0.113.10|203.0.113.19|Many-to-Many"},
		loopback: true,
	}
}

func (f *fakeNAT) serves(path string) bool {
	switch strings.TrimPrefix(path, "/cgi-bin/") {
	case natPage, mappingsPage, mappingAddDialog:
		return true
	}
	return false
}

func (f *fakeNAT) serve(t testing.TB, w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/cgi-bin/")
	if r.Method == http.MethodPost {
		f.write(name, r)
		return
	}
	switch name {
	case natPage:
		page := strings.Replace(fixture(t, name+".html"), " checked", "", 1)
		if f.loopback {
			page = strings.Replace(page, `name="natLoopback"`, `name="natLoopback" checked`, 1)
		}
		if f.full {
			page = strings.Replace(page, `name="FullNat"`, `name="FullNat" checked`, 1)
		}
		fmt.Fprint(w, page)
	case mappingsPage:
		fmt.Fprint(w, f.mappingTable(t))
	case mappingAddDialog:
		fmt.Fprint(w, `<INPUT TYPE="HIDDEN" NAME="add_flag" value="1">`)
	}
}

func (f *fakeNAT) mappingTable(t testing.TB) string {
	var rows string
	for i, s := range f.mappings {
		rows += tableRowHTML(i, strings.Split(s, "|"))
	}
	return strings.Replace(fixture(t, mappingsPage+".html"), "</table>", rows+"</table>", 1)
}

func (f *fakeNAT) write(name string, r *http.Request) {
	_ = r.ParseForm()
	f.forms = append(f.forms, r.PostForm.Encode())
	if f.ignore {
		return
	}
	v := r.PostForm.Get
	del, _ := strconv.Atoi(v("delnum"))
	switch {
	case name == natPage:
		f.full, f.loopback = v("FullNat") == "on", v("natLoopback") == "on"
	case name == mappingsPage && v("add_flag") == "1":
		n, _ := strconv.Atoi(v("RULETYPE"))
		f.mappings = append(f.mappings, strings.Join([]string{v("SetIndex"), v("LOCALSTARTIP"), v("LOCALENDIP"),
			v("PUBLICSTARTIP"), v("PUBLICENDIP"), mappingTypes[n].label}, "|"))
	case name == mappingsPage && v("delnum") != "":
		f.mappings = slices.Delete(f.mappings, del, del+1)
	}
}

var (
	pickNAT         = func(r *router.Router) router.Reader[router.NATSettings] { return r.NAT.Settings }
	pickFullFeature = drivertest.Extension[router.Reader[fullFeatureNAT]]("nat-full-feature")
	pickMappings    = drivertest.Extension[router.Lister[addressMapping]]("nat-mappings")
)

func openNAT(t *testing.T, f *fakeNAT) *router.Router {
	t.Helper()
	s := newFakeRouter(t)
	s.nat = f
	return open(t, s)
}

var (
	loopbackOn, loopbackOff = router.NATSettings{Loopback: true}, router.NATSettings{}
	fullOn, fullOff         = fullFeatureNAT{true}, fullFeatureNAT{}
)

func TestNATSettings(t *testing.T) {
	t.Parallel()
	drivertest.RunSetting(t, suite, pickNAT, drivertest.Edits[router.NATSettings]{
		Valid: map[string]router.Edit[router.NATSettings]{"turn off": {Before: &loopbackOn, After: &loopbackOff}},
		Stale: router.Edit[router.NATSettings]{Before: &loopbackOff, After: &loopbackOn},
	})
	drivertest.RunSetting(t, suite, pickFullFeature, drivertest.Edits[fullFeatureNAT]{
		Valid: map[string]router.Edit[fullFeatureNAT]{"turn on": {Before: &fullOff, After: &fullOn}},
		Stale: router.Edit[fullFeatureNAT]{Before: &fullOn, After: &fullOff},
	})
}

// Each setting is written with the current value of the other.
func TestNATSettingForms(t *testing.T) {
	f := newFakeNAT()
	r := openNAT(t, f)
	full := pickFullFeature(r).(fullFeatureSetting)
	if err := router.SaveSetting(t.Context(), full, router.Edit[fullFeatureNAT]{Before: &fullOff, After: &fullOn}); err != nil {
		t.Fatal(err)
	}
	if err := router.SaveSetting(t.Context(), r.NAT.Settings.(natSetting), router.Edit[router.NATSettings]{Before: &loopbackOn, After: &loopbackOff}); err != nil {
		t.Fatal(err)
	}
	equal(t, f.forms, []string{
		"ApplyFlag=1&FullNat=on&natActiveFlag=0&natLoopback=on&natPvcFlag=0",
		"ApplyFlag=1&FullNat=on&natActiveFlag=0&natLoopback=off&natPvcFlag=0",
	})
}

var (
	oneMapping   = addressMapping{ID: "0", Set: 1, Type: oneToOne, LocalStart: ip("192.168.1.50"), GlobalStart: ip("203.0.113.5")}
	rangeMapping = addressMapping{ID: "1", Set: 2, Type: manyToMany, LocalStart: ip("192.168.1.60"), LocalEnd: ip("192.168.1.69"),
		GlobalStart: ip("203.0.113.10"), GlobalEnd: ip("203.0.113.19")}
	newMapping = addressMapping{Set: 8, Type: manyToOne, LocalStart: ip("192.168.1.70"), LocalEnd: ip("192.168.1.79"), GlobalStart: ip("203.0.113.6")}
)

type mappingEdit = router.Edit[addressMapping]

func mapping(m addressMapping, change func(*addressMapping)) *addressMapping {
	change(&m)
	return &m
}

func TestMappings(t *testing.T) {
	read := func(page string) ([]addressMapping, error) {
		return device{fetch: func(context.Context, string) (string, error) { return page, nil }}.mappings(t.Context())
	}
	if got, err := read(fixture(t, mappingsPage+".html")); err != nil || len(got) != 0 {
		t.Errorf("got %v, %v, want none", got, err)
	}
	table := newFakeNAT().mappingTable(t)
	got, err := read(table)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, got, []addressMapping{oneMapping, rangeMapping})
	for _, page := range []string{"", strings.Replace(table, "Many-to-Many", "Server", 1), strings.Replace(table, "192.168.1.69", "-", 1)} {
		if got, err := read(page); err == nil {
			t.Errorf("got %v for an unrecognised page, want an error", got)
		}
	}
}

func TestMappingForms(t *testing.T) {
	f := newFakeNAT()
	ed := pickMappings(openNAT(t, f)).(mappingEditor)
	server := mapping(newMapping, func(m *addressMapping) {
		m.Type, m.LocalEnd, m.GlobalEnd = oneToMany, netip.Addr{}, ip("203.0.113.9")
	})
	for _, e := range []mappingEdit{{After: &newMapping}, {Before: &oneMapping}, {After: server}} {
		if err := router.Save(t.Context(), ed, e); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, f.forms, []string{
		"EditFlag=1&LOCALENDIP=192.168.1.79&LOCALSTARTIP=192.168.1.70&PUBLICENDIP=0.0.0.0&PUBLICSTARTIP=203.0.113.6&RULETYPE=1&SetIndex=8&add_flag=1",
		"delnum=0",
		"EditFlag=1&LOCALENDIP=0.0.0.0&LOCALSTARTIP=192.168.1.70&PUBLICENDIP=203.0.113.9&PUBLICSTARTIP=203.0.113.6&RULETYPE=3&SetIndex=8&add_flag=1",
	})
}

func TestMappingEditor(t *testing.T) {
	t.Parallel()
	add := func(want string, change func(*addressMapping)) drivertest.Refusal[addressMapping] {
		return drivertest.Refusal[addressMapping]{Edit: mappingEdit{After: mapping(newMapping, change)}, Want: want}
	}
	drivertest.RunEditor(t, suite, pickMappings, drivertest.Edits[addressMapping]{
		Valid: map[string]mappingEdit{"add": {After: &newMapping}, "remove": {Before: &rangeMapping}},
		Stale: mappingEdit{Before: mapping(oneMapping, func(m *addressMapping) { m.Set = 3 })},
		Refused: map[string]drivertest.Refusal[addressMapping]{
			"empty":        {Edit: mappingEdit{}, Want: "empty edit"},
			"edit":         {Edit: mappingEdit{Before: &oneMapping, After: mapping(oneMapping, func(m *addressMapping) { m.Set = 3 })}, Want: "remove it and add another"},
			"set zero":     add("from 1 to 8", func(m *addressMapping) { m.Set = 0 }),
			"set nine":     add("from 1 to 8", func(m *addressMapping) { m.Set = 9 }),
			"unknown type": add("unknown mapping type", func(m *addressMapping) { m.Type = "x" }),
			"no local":     add("local start", func(m *addressMapping) { m.LocalStart = netip.Addr{} }),
			"no local end": add("local end", func(m *addressMapping) { m.LocalEnd = netip.Addr{} }),
			"reversed":     add("before its start", func(m *addressMapping) { m.LocalEnd = ip("192.168.1.1") }),
			"extra end":    add("single global address", func(m *addressMapping) { m.GlobalEnd = ip("203.0.113.7") }),
			"broadcast":    add("global start", func(m *addressMapping) { m.GlobalStart = ip("203.0.113.255") }),
			"multicast":    add("global start", func(m *addressMapping) { m.GlobalStart = ip("224.0.0.1") }),
			"loopback":     add("local start", func(m *addressMapping) { m.LocalStart = ip("127.0.0.1") }),
			"ipv6":         add("global start", func(m *addressMapping) { m.GlobalStart = ip("2001:db8::1") }),
		}})
}

func TestFullMappingTable(t *testing.T) {
	f := newFakeNAT()
	for len(f.mappings) < maxMappings {
		f.mappings = append(f.mappings, f.mappings[0])
	}
	err := router.Save(t.Context(), pickMappings(openNAT(t, f)).(mappingEditor), mappingEdit{After: &newMapping})
	if err == nil || !strings.Contains(err.Error(), "maximum") || len(f.forms) != 0 {
		t.Errorf("got %v after %d writes", err, len(f.forms))
	}
}

func TestFullFeatureImpact(t *testing.T) {
	r := open(t, newFakeRouter(t))
	for after, warns := range map[fullFeatureNAT]bool{fullOn: false, fullOff: true} {
		got, err := pickFullFeature(r).(fullFeatureSetting).Impact(t.Context(), router.Edit[fullFeatureNAT]{After: &after})
		if err != nil || (got.Warning != "") != warns {
			t.Errorf("%+v: got %+v, %v", after, got, err)
		}
	}
}
