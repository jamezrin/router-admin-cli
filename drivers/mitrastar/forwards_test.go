package mitrastar

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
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
	slots  [forwardSlots]string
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
	s := newFakeRouter(t, "s3cret")
	s.rules = f
	r, err := Driver{}.Open(t.Context(), s.URL, router.Credentials{Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	ed, err := router.Editable(r.NAT.Forwards)
	if err != nil {
		t.Fatal(err)
	}
	return ed
}

type edit = router.Edit[router.PortForward]

func TestSaveForwards(t *testing.T) {
	added := extra
	added.ID = "2"
	renamed := *with(web, func(r *router.PortForward) { r.Name = "https"; r.Enabled = false })
	for name, tc := range map[string]struct {
		edit edit
		want []router.PortForward
	}{
		"add":     {edit{After: &extra}, []router.PortForward{web, game, added}},
		"replace": {edit{Before: &web, After: &renamed}, []router.PortForward{renamed, game}},
		"remove":  {edit{Before: &web}, []router.PortForward{game}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRules()
			ed := openEditor(t, f)
			if err := router.Save(t.Context(), ed, tc.edit); err != nil {
				t.Fatal(err)
			}
			equal(t, list(t, ed), tc.want)
			if len(f.forms) != 1 {
				t.Errorf("wrote %d times, want 1", len(f.forms))
			}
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

func TestRefusedEditsWriteNothing(t *testing.T) {
	upnp := router.PortForward{ID: "80", Name: "console", Protocol: router.UDP, Target: ip("192.168.1.70"),
		External: ports(3074, 3074), Internal: ports(3074, 3074), Enabled: true}
	add := func(change func(*router.PortForward)) edit { return edit{After: with(extra, change)} }
	for name, tc := range map[string]struct {
		edit edit
		want string
	}{
		"stale rule":         {edit{Before: with(web, func(r *router.PortForward) { r.Name = "old" })}, router.ErrStale.Error()},
		"upnp rule":          {edit{Before: &upnp}, "UPnP"},
		"empty":              {edit{}, "empty edit"},
		"separator in name":  {add(func(r *router.PortForward) { r.Name = "a|b" }), "name must"},
		"quote in name":      {add(func(r *router.PortForward) { r.Name = "a'b" }), "name must"},
		"used external port": {add(func(r *router.PortForward) { r.External, r.Internal = ports(443, 443), ports(1, 1) }), `used by rule "web"`},
		"overlapping range":  {add(func(r *router.PortForward) { r.External, r.Internal = ports(6990, 7000), ports(6990, 7000) }), `used by rule "game"`},
		"used internal port": {add(func(r *router.PortForward) { r.Target, r.Internal = web.Target, ports(8442, 8443) }), `used by rule "web"`},
		"management port":    {add(func(r *router.PortForward) { r.External, r.Internal = ports(7547, 7547), ports(1, 1) }), "remote management"},
		"router as target":   {add(func(r *router.PortForward) { r.Target = ip("192.168.1.1") }), "router itself"},
		"broadcast target":   {add(func(r *router.PortForward) { r.Target = ip("192.168.1.255") }), "not a valid target"},
		"ipv6 target":        {add(func(r *router.PortForward) { r.Target = ip("fe80::1") }), "IPv4"},
		"range sizes differ": {add(func(r *router.PortForward) { r.Internal = ports(1, 1) }), "same size"},
		"port zero":          {add(func(r *router.PortForward) { r.External = ports(0, 1) }), "invalid port"},
		"clash on replace":   {edit{Before: &web, After: with(web, func(r *router.PortForward) { r.Protocol, r.External = router.UDP, ports(7005, 7005) })}, `used by rule "game"`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRules()
			f.upnp = "80|console|UDP|192.168.1.70|3074|3074|3074|3074|Yes"
			err := router.Save(t.Context(), openEditor(t, f), tc.edit)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
			if len(f.forms) != 0 {
				t.Errorf("wrote %v", f.forms)
			}
		})
	}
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

func TestSaveNoticesProblems(t *testing.T) {
	t.Parallel()
	for name, setup := range map[string]func(*fakeRules){
		"write ignored":      func(f *fakeRules) { f.ignore = true },
		"another rule wiped": func(f *fakeRules) { f.onPost = func() { f.slots[1] = "" } },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeRules()
			setup(f)
			err := router.Save(t.Context(), openEditor(t, f), edit{After: &extra})
			if !errors.Is(err, router.ErrUnverified) {
				t.Errorf("got %v, want ErrUnverified", err)
			}
			if len(f.forms) != 1 {
				t.Errorf("wrote %d times, want 1", len(f.forms))
			}
		})
	}
}

func TestUntestedModelIsReadOnly(t *testing.T) {
	if id, err := identify(`var sid = 'x' <div class="sampleImg_GPT9999X">`); err != nil || id.Tested {
		t.Errorf("got %+v, %v, want an untested model", id, err)
	}
}
