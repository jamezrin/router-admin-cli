package mitrastar

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// fakeTriggers stores port triggers like the router, one per slot. No saved page
// has a trigger, so the rows imitate those of the native port forwarding table.
type fakeTriggers struct {
	slots  [triggerSlots]string // cells from the name to the last protocol
	off    [triggerSlots]bool
	ignore bool // accept writes without applying them
	forms  []string
}

func newFakeTriggers() *fakeTriggers {
	f := &fakeTriggers{}
	f.slots[0] = "game|6112|6112|TCP|6112|6119|UDP"
	f.slots[2] = "irc|6660|6669|ALL|113|113|TCP"
	f.off[2] = true
	return f
}

func (f *fakeTriggers) serves(path string) bool {
	switch strings.TrimPrefix(path, "/cgi-bin/") {
	case triggersPage, triggerListPage, triggerAddDialog:
		return true
	}
	return false
}

func (f *fakeTriggers) serve(t testing.TB, w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/cgi-bin/")
	switch {
	case r.Method == http.MethodPost:
		f.write(r)
	case name == triggersPage:
		fmt.Fprint(w, fixture(t, name+".html"))
	case name == triggerListPage:
		fmt.Fprint(w, f.table(t))
	default:
		var names []string
		for _, s := range f.slots {
			n, _, _ := strings.Cut(s, "|")
			names = append(names, `"`+n+`"`)
		}
		fmt.Fprintf(w, "var conReqPort=\"7547\";\nvar ptArr = new Array(%s\n);", strings.Join(names, ",\n"))
	}
}

func (f *fakeTriggers) write(r *http.Request) {
	_ = r.ParseForm()
	f.forms = append(f.forms, r.PostForm.Encode())
	if f.ignore {
		return
	}
	v := r.PostForm.Get
	if v("delFlag") == "1" {
		i, _ := strconv.Atoi(v("delnum"))
		f.slots[i] = ""
	} else if v("editFlag") == "1" {
		i, _ := strconv.Atoi(v("editnum"))
		f.slots[i] = strings.Join([]string{v("ServiceName"), v("TriggerStartPort"), v("TriggerEndPort"), v("TriggerProtocol"),
			v("OpenStartPort"), v("OpenEndPort"), v("OpenProtocol")}, "|")
		f.off[i] = v("PT_Active") == "No"
	}
}

func (f *fakeTriggers) table(t testing.TB) string {
	var rows string
	for i, s := range f.slots {
		if s == "" {
			continue
		}
		icon := `<img src="/html/images/i_active_on.gif">`
		if f.off[i] {
			icon = `<img src="/html/images/i_active_off.gif">`
		}
		rows += tableRowHTML(i, append([]string{icon}, strings.Split(s, "|")...))
	}
	return strings.Replace(fixture(t, triggerListPage+".html"), "</table>", rows+"</table>", 1)
}

// tableRowHTML returns row n of a native table, from 0.
func tableRowHTML(n int, cells []string) string {
	return fmt.Sprintf(`<tr align="center"><td>%d</td><td>%s</td><td><ul><li><a class="edit" onclick="editClick(%d);"></a></li>`+
		`<li><a class="delete" onclick="deleteClick(%[3]d);"></a></li></ul></td></tr>`, n+1, strings.Join(cells, "</td><td>"), n)
}

func pickTriggers(r *router.Router) router.Lister[router.PortTrigger] { return r.NAT.Triggers }

func openTriggers(t *testing.T, f *fakeTriggers) *router.Router {
	t.Helper()
	s := newFakeRouter(t)
	s.triggers = f
	return open(t, s)
}

var (
	gameTrigger = router.PortTrigger{ID: "0", Name: "game", Trigger: ports(6112, 6112), TriggerProtocol: router.TCP,
		Open: ports(6112, 6119), OpenProtocol: router.UDP, Enabled: true}
	ircTrigger = router.PortTrigger{ID: "2", Name: "irc", Trigger: ports(6660, 6669), TriggerProtocol: router.TCPUDP,
		Open: ports(113, 113), OpenProtocol: router.TCP}
	newTrigger = router.PortTrigger{Name: "new one", Trigger: ports(5000, 5001), TriggerProtocol: router.TCPUDP,
		Open: ports(5100, 5110), OpenProtocol: router.TCP, Enabled: true}
)

type triggerEdit = router.Edit[router.PortTrigger]

func trigger(t router.PortTrigger, change func(*router.PortTrigger)) *router.PortTrigger {
	change(&t)
	return &t
}

func TestTriggers(t *testing.T) {
	if got := list(t, saved(t, nil).NAT.Triggers); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	table := newFakeTriggers().table(t)
	read := func(page string) router.Lister[router.PortTrigger] {
		return saved(t, map[string]string{triggerListPage: page}).NAT.Triggers
	}
	equal(t, list(t, read(table)), []router.PortTrigger{gameTrigger, ircTrigger})
	for name, change := range map[string][2]string{
		"missing cell":     {"<td>6119</td>", ""},
		"unknown protocol": {"<td>UDP</td>", "<td>SCTP</td>"},
		"bad port":         {"<td>6112</td>", "<td>x</td>"},
		"no icon":          {"<img", "<b"},
		"no delete button": {"deleteClick(2)", "remove(2)"},
	} {
		if got, err := read(strings.Replace(table, change[0], change[1], 1)).List(t.Context()); err == nil {
			t.Errorf("%s: got %v, want an error", name, got)
		}
	}
}

var triggerEdits = map[string]triggerEdit{
	"add":     {After: &newTrigger},
	"replace": {Before: &ircTrigger, After: trigger(ircTrigger, func(x *router.PortTrigger) { x.Enabled = true })},
	"remove":  {Before: &ircTrigger},
}

func TestTriggerForms(t *testing.T) {
	for name, tc := range map[string]struct {
		want []router.PortTrigger
		form string
	}{
		"add": {[]router.PortTrigger{gameTrigger, *trigger(newTrigger, func(x *router.PortTrigger) { x.ID = "1" }), ircTrigger},
			"OpenEndPort=5110&OpenProtocol=TCP&OpenStartPort=5100&PT_Active=Yes&ServiceName=new+one&TriggerEndPort=5001&TriggerProtocol=ALL&TriggerStartPort=5000&editFlag=1&editnum=1&reloadFlag=1"},
		"replace": {[]router.PortTrigger{gameTrigger, *triggerEdits["replace"].After},
			"OpenEndPort=113&OpenProtocol=TCP&OpenStartPort=113&PT_Active=Yes&ServiceName=irc&TriggerEndPort=6669&TriggerProtocol=ALL&TriggerStartPort=6660&editFlag=1&editnum=2&reloadFlag=1"},
		"remove": {[]router.PortTrigger{gameTrigger}, "delFlag=1&delnum=2&pt_pvc=1&reloadFlag=1"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeTriggers()
			ed := pickTriggers(openTriggers(t, f)).(triggerEditor)
			if err := router.Save(t.Context(), ed, triggerEdits[name]); err != nil {
				t.Fatal(err)
			}
			equal(t, list(t, ed), tc.want)
			equal(t, f.forms, []string{tc.form})
		})
	}
}

func TestTriggerEditor(t *testing.T) {
	t.Parallel()
	add := func(want string, change func(*router.PortTrigger)) drivertest.Refusal[router.PortTrigger] {
		return drivertest.Refusal[router.PortTrigger]{Edit: triggerEdit{After: trigger(newTrigger, change)}, Want: want}
	}
	drivertest.RunEditor(t, suite, pickTriggers, drivertest.Edits[router.PortTrigger]{
		Valid: triggerEdits,
		Stale: triggerEdit{Before: trigger(gameTrigger, func(x *router.PortTrigger) { x.Name = "old" })},
		Refused: map[string]drivertest.Refusal[router.PortTrigger]{
			"empty":               {Edit: triggerEdit{}, Want: "empty edit"},
			"no name":             add("name must", func(x *router.PortTrigger) { x.Name = "" }),
			"long name":           add("name must", func(x *router.PortTrigger) { x.Name = strings.Repeat("a", 21) }),
			"quote in name":       add("name must", func(x *router.PortTrigger) { x.Name = `a"b` }),
			"unknown protocol":    add("unknown protocol", func(x *router.PortTrigger) { x.OpenProtocol = "SCTP" }),
			"port zero":           add("invalid port", func(x *router.PortTrigger) { x.Open = ports(0, 1) }),
			"management trigger":  add("remote management", func(x *router.PortTrigger) { x.Trigger = ports(7547, 7547) }),
			"management open":     add("remote management", func(x *router.PortTrigger) { x.Open = ports(7540, 7550) }),
			"used trigger":        add(`used by rule "game"`, func(x *router.PortTrigger) { x.Trigger, x.TriggerProtocol = ports(6100, 6112), router.UDP }),
			"too many open":       add("at most 999", func(x *router.PortTrigger) { x.Open = ports(1000, 1999) }),
			"too many open twice": add("at most 999", func(x *router.PortTrigger) { x.Open, x.OpenProtocol = ports(1000, 1499), router.TCPUDP }),
			// 1 of "game", 20 of "irc" and 979.
			"too many triggers": add("all rules together", func(x *router.PortTrigger) { x.Trigger, x.TriggerProtocol = ports(1001, 1979), router.TCP }),
			"clash on replace": {Edit: triggerEdit{Before: &gameTrigger, After: trigger(gameTrigger, func(x *router.PortTrigger) { x.Trigger = ports(6669, 6669) })},
				Want: `used by rule "irc"`},
		}})
}

func TestTriggerLimits(t *testing.T) {
	r := openTriggers(t, newFakeTriggers())
	most := trigger(newTrigger, func(x *router.PortTrigger) {
		x.Trigger, x.TriggerProtocol, x.Open = ports(1001, 1978), router.TCP, ports(1000, 1998)
	})
	if err := pickTriggers(r).(triggerEditor).Check(t.Context(), triggerEdit{After: most}); err != nil {
		t.Errorf("as many ports as possible: %v", err)
	}

	f := newFakeTriggers()
	for i := range f.slots {
		f.slots[i] = fmt.Sprintf("odd!%d|%d|%[2]d|TCP|7547|7547|TCP", i, 100+i)
	}
	ed := pickTriggers(openTriggers(t, f)).(triggerEditor)
	if err := ed.Check(t.Context(), triggerEdit{After: &newTrigger}); err == nil || !strings.Contains(err.Error(), "maximum") {
		t.Errorf("full table: got %v", err)
	}
	odd := list(t, ed)[0]
	off := trigger(odd, func(x *router.PortTrigger) { x.Enabled = false })
	if err := ed.Check(t.Context(), triggerEdit{Before: &odd, After: off}); err != nil {
		t.Errorf("turning off an odd rule: %v", err)
	}
}
