package mitrastar

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func ports(from, to uint16) router.PortRange { return router.PortRange{From: from, To: to} }

var (
	web = router.PortForward{ID: "0", Name: "web", Protocol: router.TCP, Target: ip("192.168.1.50"),
		External: ports(443, 443), Internal: ports(8443, 8443), Enabled: true}
	game = router.PortForward{ID: "1", Name: "game", Protocol: router.UDP, Target: ip("192.168.1.51"),
		External: ports(7000, 7010), Internal: ports(7000, 7010)}
	extra = router.PortForward{Name: "extra", Protocol: router.TCPUDP, Target: ip("192.168.1.60"),
		External: ports(9000, 9001), Internal: ports(9100, 9101)}
)

// with returns a changed copy of r.
func with(r router.PortForward, change func(*router.PortForward)) *router.PortForward {
	change(&r)
	return &r
}

func TestForwards(t *testing.T) {
	r := saved(t, nil)
	equal(t, list(t, r.NAT.Forwards), []router.PortForward{web, game})

	none := saved(t, map[string]string{forwardsPage: `parsePortMapping = '';`})
	if got := list(t, none.NAT.Forwards); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	if _, err := router.Editable(r.NAT.Forwards); !errors.Is(err, router.ErrReadOnly) {
		t.Errorf("got %v, want ErrReadOnly without a way to write", err)
	}
}

// fakeRules stores port rules like the router, one per slot.
type fakeRules struct {
	slots  [80]string
	upnp   string
	ignore bool   // accept writes without applying them
	onPost func() // runs before a write is handled
	forms  []string
}

func newFakeRules() *fakeRules {
	f := &fakeRules{}
	f.slots[0] = "web|TCP|192.168.1.50|443|443|8443|8443|Yes"
	f.slots[1] = "game|UDP|192.168.1.51|7000|7010|7000|7010|N/A"
	return f
}

func (f *fakeRules) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		f.forms = append(f.forms, r.PostForm.Encode())
		if f.onPost != nil {
			f.onPost()
		}
		if f.ignore {
			return
		}
		v := r.PostForm.Get
		switch v("actionFlag") {
		case "1":
			i, _ := strconv.Atoi(v("ruleindex"))
			active := "Yes"
			if v("PortRule_Active") == "No" {
				active = "N/A" // what the router shows for disabled rules
			}
			f.slots[i] = strings.Join([]string{v("appName"), v("PortRule_Protocol"), v("Addr"), v("start_port"), v("end_port"),
				v("oStart"), v("oEnd"), active}, "|")
		case "3":
			i, _ := strconv.Atoi(v("delnum"))
			f.slots[i] = ""
		}
		return
	}
	var names, rows []string
	for i, s := range f.slots {
		name := freeSlot
		if s != "" {
			name, _, _ = strings.Cut(s, "|")
			rows = append(rows, fmt.Sprintf("%d|%s", i, s))
		}
		names = append(names, "'"+name+"'")
	}
	if f.upnp != "" {
		rows = append(rows, f.upnp)
	}
	fmt.Fprintf(w, "var gatewayIP = '192.168.1.1';\nvar conReqPort = '7547';\nvar ServiceNameArr =\n new Array(%s);\nparsePortMapping = '%s';\n",
		strings.Join(names, ",\n"), strings.Join(rows, "&"))
}

func openEditor(t *testing.T, f *fakeRules) router.Editor[router.PortForward] {
	t.Helper()
	s := newFakeRouter(t)
	s.rules = f
	ed, err := router.Editable(open(t, s).NAT.Forwards)
	if err != nil {
		t.Fatal(err)
	}
	return ed
}

type edit = router.Edit[router.PortForward]

var (
	renamed      = with(web, func(r *router.PortForward) { r.Name = "https"; r.Enabled = false })
	forwardEdits = map[string]edit{
		"add":     {After: &extra},
		"replace": {Before: &web, After: renamed},
		"remove":  {Before: &web},
	}
)

func TestSaveForwards(t *testing.T) {
	for name, want := range map[string][]router.PortForward{
		"add":     {web, game, *with(extra, func(r *router.PortForward) { r.ID = "2" })},
		"replace": {*renamed, game},
		"remove":  {game},
	} {
		t.Run(name, func(t *testing.T) {
			ed := openEditor(t, newFakeRules())
			if err := router.Save(t.Context(), ed, forwardEdits[name]); err != nil {
				t.Fatal(err)
			}
			equal(t, list(t, ed), want)
		})
	}
}

func TestAddReusesFreedSlot(t *testing.T) {
	f := newFakeRules()
	f.slots[0] = ""
	ed := openEditor(t, f)
	if err := router.Save(t.Context(), ed, edit{After: &extra}); err != nil {
		t.Fatal(err)
	}
	equal(t, list(t, ed)[0], *with(extra, func(r *router.PortForward) { r.ID = "0" }))
}

func TestForwardEditor(t *testing.T) {
	t.Parallel()
	upnp := router.PortForward{ID: "80", Name: "console", Protocol: router.UDP, Target: ip("192.168.1.70"),
		External: ports(3074, 3074), Internal: ports(3074, 3074), Enabled: true, UPnP: true}
	add := func(change func(*router.PortForward)) edit { return edit{After: with(extra, change)} }
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.PortForward] { return r.NAT.Forwards }, drivertest.Edits[router.PortForward]{
		Valid: forwardEdits,
		Stale: edit{Before: with(web, func(r *router.PortForward) { r.Name = "old" })},
		Refused: map[string]drivertest.Refusal[router.PortForward]{
			"upnp rule":          {Edit: edit{Before: &upnp}, Want: "UPnP"},
			"empty":              {Edit: edit{}, Want: "empty edit"},
			"separator in name":  {Edit: add(func(r *router.PortForward) { r.Name = "a|b" }), Want: "name must"},
			"quote in name":      {Edit: add(func(r *router.PortForward) { r.Name = "a'b" }), Want: "name must"},
			"used external port": {Edit: add(func(r *router.PortForward) { r.External, r.Internal = ports(443, 443), ports(1, 1) }), Want: `used by rule "web"`},
			"overlapping range":  {Edit: add(func(r *router.PortForward) { r.External, r.Internal = ports(6990, 7000), ports(6990, 7000) }), Want: `used by rule "game"`},
			"used internal port": {Edit: add(func(r *router.PortForward) { r.Target, r.Internal = web.Target, ports(8442, 8443) }), Want: `used by rule "web"`},
			"management port":    {Edit: add(func(r *router.PortForward) { r.External, r.Internal = ports(7547, 7547), ports(1, 1) }), Want: "remote management"},
			"router as target":   {Edit: add(func(r *router.PortForward) { r.Target = ip("192.168.1.1") }), Want: "router itself"},
			"broadcast target":   {Edit: add(func(r *router.PortForward) { r.Target = ip("192.168.1.255") }), Want: "not a valid target"},
			"ipv6 target":        {Edit: add(func(r *router.PortForward) { r.Target = ip("fe80::1") }), Want: "IPv4"},
			"range sizes differ": {Edit: add(func(r *router.PortForward) { r.Internal = ports(1, 1) }), Want: "same size"},
			"restriction":        {Edit: add(func(r *router.PortForward) { r.Restriction = "x" }), Want: "cannot restrict"},
			"port zero":          {Edit: add(func(r *router.PortForward) { r.External = ports(0, 1) }), Want: "invalid port"},
			"clash on replace":   {Edit: edit{Before: &web, After: with(web, func(r *router.PortForward) { r.Protocol, r.External = router.UDP, ports(7005, 7005) })}, Want: `used by rule "game"`},
		}})
}

// The form is the one that the page submits to turn a rule on. The rule is read
// back as "N/A" while it is off.
func TestEnableForm(t *testing.T) {
	f := newFakeRules()
	ed := openEditor(t, f)
	on := with(game, func(r *router.PortForward) { r.Enabled = true })
	if err := router.Save(t.Context(), ed, edit{Before: &game, After: on}); err != nil {
		t.Fatal(err)
	}
	equal(t, list(t, ed), []router.PortForward{web, *on})
	equal(t, f.forms, []string{"Addr=192.168.1.51&PortRule_Active=Yes&PortRule_Protocol=UDP&actionFlag=1&appName=game&end_port=7010" +
		"&oEnd=7010&oStart=7000&reloadFlag=1&ruleindex=1&sessionKey=&start_port=7000&submitValue=1"})
}

func TestFullTable(t *testing.T) {
	f := newFakeRules()
	for i := range f.slots {
		f.slots[i] = fmt.Sprintf("r%d|TCP|192.168.1.50|%d|%d|%d|%d|Yes", i, 100+i, 100+i, 100+i, 100+i)
	}
	err := router.Save(t.Context(), openEditor(t, f), edit{After: &extra})
	if err == nil || !strings.Contains(err.Error(), "maximum") || len(f.forms) != 0 {
		t.Errorf("got %v after %d writes", err, len(f.forms))
	}
}

func TestOddRuleCanBeDisabled(t *testing.T) {
	f := newFakeRules()
	f.slots[2] = "clash!|TCP|192.168.1.52|443|443|443|443|Yes"
	ed := openEditor(t, f)
	before := list(t, ed)[2]
	if err := router.Save(t.Context(), ed, edit{Before: &before, After: with(before, func(r *router.PortForward) { r.Enabled = false })}); err != nil {
		t.Error(err)
	}
}

func TestSaveNoticesOtherChanges(t *testing.T) {
	t.Parallel()
	f := newFakeRules()
	f.onPost = func() { f.slots[1] = "" }
	err := router.Save(t.Context(), openEditor(t, f), edit{After: &extra})
	if !errors.Is(err, router.ErrUnverified) {
		t.Errorf("got %v, want ErrUnverified", err)
	}
	if len(f.forms) != 1 {
		t.Errorf("wrote %d times, want 1", len(f.forms))
	}
}

func TestUntestedModelIsReadOnly(t *testing.T) {
	if id, err := identify(`var sid = 'x' <div class="sampleImg_GPT9999X">`); err != nil || id.Tested {
		t.Errorf("got %+v, %v, want an untested model", id, err)
	}
}
