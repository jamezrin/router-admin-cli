package mitrastar

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// fakeSettings stores the values of the setting pages like the router.
type fakeSettings struct {
	t      testing.TB
	values map[string]string // by form field
	ignore bool              // accept writes without applying them
	forms  []string
}

func newFakeSettings(t testing.TB) *fakeSettings {
	return &fakeSettings{t: t, values: map[string]string{
		"enblUpnp": "0", "enblUpnpNotify": "1", "enblUpnpPortForward": "1", "ALG_SIP_H": "off", "dmzHostIP": noDMZ,
	}}
}

func (f *fakeSettings) serves(path string) bool {
	return slices.Contains([]string{upnpPage, sipALGPage, dmzPage}, strings.TrimPrefix(path, "/cgi-bin/"))
}

func (f *fakeSettings) serve(w http.ResponseWriter, r *http.Request) {
	v := f.values
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		f.forms = append(f.forms, r.URL.Path+"?"+r.PostForm.Encode())
		for k := range r.PostForm {
			if !f.ignore {
				v[k] = r.PostForm.Get(k)
			}
		}
		return
	}
	radio := func(id string, on bool) {
		state := map[bool]string{true: "checked"}
		fmt.Fprintf(w, `<input type="radio" id="%[1]s_Enable" %[2]s><input type="radio" id="%[1]s_Disable" %[3]s>`, id, state[on], state[!on])
	}
	switch strings.TrimPrefix(r.URL.Path, "/cgi-bin/") {
	case upnpPage:
		for _, id := range []string{"enblUpnp", "enblUpnpNotify", "enblUpnpPortForward"} {
			radio(id, v[id] == "1")
		}
	case sipALGPage:
		radio("ALG_SIP", v["ALG_SIP_H"] == "on")
	case dmzPage:
		fmt.Fprint(w, strings.Replace(fixture(f.t, dmzPage+".html"), `VALUE="0.0.0.0"`, `VALUE="`+v["dmzHostIP"]+`"`, 1))
	}
}

// save saves after over the current value and checks what was posted.
func save[T comparable](t *testing.T, f *fakeSettings, r router.Reader[T], after T, form string) {
	t.Helper()
	s, err := router.Changeable(r)
	if !errors.Is(err, router.ErrUntested) {
		t.Errorf("got %v, want ErrUntested until it is tried on a router", err)
	}
	before := get[T](t, s)
	if err := router.SaveSetting(t.Context(), s, router.Edit[T]{Before: &before, After: &after}); err != nil {
		t.Fatal(err)
	}
	equal(t, get[T](t, s), after)
	equal(t, f.forms[len(f.forms)-1], form)
}

func TestReadSettings(t *testing.T) {
	r := saved(t, nil)
	equal(t, get(t, r.NAT.UPnP), router.UPnP{Notify: true, PortForwarding: true})
	equal(t, get(t, r.NAT.SIPALG), router.SIPALG{})
	equal(t, get(t, r.NAT.DMZ), router.DMZ{Interface: "PPPoE-Internet"})

	alg := saved(t, map[string]string{sipALGPage: `<input id="ALG_SIP_Enable" value="No" checked><input id="ALG_SIP_Disable" value="Yes">`})
	equal(t, get(t, alg.NAT.SIPALG), router.SIPALG{Enabled: true})
}

func TestChangedSettingPagesFail(t *testing.T) {
	const both = `<input id="ALG_SIP_Enable" checked><input id="ALG_SIP_Disable" checked>`
	dmz := fixture(t, "dmz.cgi.html")
	for name, page := range map[string]string{
		"blank":           "<html></html>",
		"both":            both,
		"neither":         strings.ReplaceAll(both, "checked", ""),
		"several WANs":    strings.Replace(dmz, "<OPTION", `<OPTION value="2">Other</option><OPTION`, 1),
		"bad host":        strings.Replace(dmz, "0.0.0.0", "nope", 1),
		"no index in DMZ": strings.Replace(dmz, `NAME="DMZ_Index"`, "", 1),
	} {
		r := saved(t, map[string]string{upnpPage: page, sipALGPage: page, dmzPage: page})
		_, upnp := r.NAT.UPnP.Get(t.Context())
		_, alg := r.NAT.SIPALG.Get(t.Context())
		_, dmz := r.NAT.DMZ.Get(t.Context())
		if upnp == nil || alg == nil || dmz == nil {
			t.Errorf("%s: got %v, %v, %v, want errors", name, upnp, alg, dmz)
		}
	}
}

func TestSaveSettings(t *testing.T) {
	fake := newFakeRouter(t)
	f, r := fake.settings, open(t, fake)

	save(t, f, r.NAT.UPnP, router.UPnP{Enabled: true, Notify: true},
		"/cgi-bin/upnp.cgi?UPnP_auto=1&enblUpnp=1&enblUpnpNotify=1&enblUpnpPortForward=0&upnpFlag=1")
	save(t, f, r.NAT.UPnP, router.UPnP{Notify: true},
		"/cgi-bin/upnp.cgi?UPnP_auto=0&enblUpnp=0&enblUpnpNotify=1&enblUpnpPortForward=0&upnpFlag=1")

	save(t, f, r.NAT.SIPALG, router.SIPALG{Enabled: true}, "/cgi-bin/SIP_ALG.cgi?ALG_SIP_H=on&saveflag=1")
	save(t, f, r.NAT.SIPALG, router.SIPALG{}, "/cgi-bin/SIP_ALG.cgi?ALG_SIP_H=off&saveflag=1")

	save(t, f, r.NAT.DMZ, dmzOn, "/cgi-bin/dmz.cgi?dmzFlag=1&dmzHostIP=192.168.1.50&dmz_active=Yes&dmz_index=1&reloadFlag=1")
	save(t, f, r.NAT.DMZ, dmzOff, "/cgi-bin/dmz.cgi?dmzFlag=1&dmzHostIP=0.0.0.0&dmz_active=No&dmz_index=1&reloadFlag=1")
}

func TestUPnPSetting(t *testing.T) {
	off := router.UPnP{Notify: true, PortForwarding: true}
	on := router.UPnP{Enabled: true, Notify: true, PortForwarding: true}
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.UPnP] { return r.NAT.UPnP }, drivertest.Edits[router.UPnP]{
		Valid:   map[string]router.Edit[router.UPnP]{"turn on": {Before: &off, After: &on}},
		Stale:   router.Edit[router.UPnP]{Before: &on, After: &off},
		Refused: map[string]drivertest.Refusal[router.UPnP]{"empty": {Want: "empty edit"}},
	})
}

func TestSIPALGSetting(t *testing.T) {
	off, on := router.SIPALG{}, router.SIPALG{Enabled: true}
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.SIPALG] { return r.NAT.SIPALG }, drivertest.Edits[router.SIPALG]{
		Valid: map[string]router.Edit[router.SIPALG]{"turn on": {Before: &off, After: &on}},
		Stale: router.Edit[router.SIPALG]{Before: &on, After: &off},
	})
}

var (
	dmzOff = router.DMZ{Interface: "PPPoE-Internet"}
	dmzOn  = router.DMZ{Interface: "PPPoE-Internet", Host: ip("192.168.1.50")}
)

func TestDMZSetting(t *testing.T) {
	refuse := func(host, want string) drivertest.Refusal[router.DMZ] {
		after := router.DMZ{Interface: dmzOff.Interface, Host: ip(host)}
		return drivertest.Refusal[router.DMZ]{Edit: router.Edit[router.DMZ]{Before: &dmzOff, After: &after}, Want: want}
	}
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.DMZ] { return r.NAT.DMZ }, drivertest.Edits[router.DMZ]{
		Valid: map[string]router.Edit[router.DMZ]{"set": {Before: &dmzOff, After: &dmzOn}},
		Stale: router.Edit[router.DMZ]{Before: &dmzOn, After: &dmzOff},
		Refused: map[string]drivertest.Refusal[router.DMZ]{
			"other interface": {Edit: router.Edit[router.DMZ]{Before: &dmzOff, After: &router.DMZ{Interface: "x"}}, Want: "cannot be changed"},
			"router":          refuse("192.168.1.1", "router itself"),
			"unspecified":     refuse("0.0.0.0", "not a valid target"),
			"loopback":        refuse("127.0.0.1", "not a valid target"),
			"multicast":       refuse("224.0.0.1", "not a valid target"),
			"broadcast":       refuse("192.168.1.255", "not a valid target"),
			"ipv6":            refuse("fe80::1", "IPv4"),
		},
	})
}

func TestDMZWarning(t *testing.T) {
	s, err := router.Changeable(saved(t, nil).NAT.DMZ)
	if !errors.Is(err, router.ErrUntested) {
		t.Fatal(err)
	}
	c, err := router.PlanSetting(t.Context(), s, router.Edit[router.DMZ]{Before: &dmzOff, After: &dmzOn})
	if err != nil || !strings.Contains(c.Impact.Warning, "every port of 192.168.1.50 is exposed") {
		t.Errorf("got %+v, %v, want a warning", c.Impact, err)
	}
}

func TestForwardsMadeByUPnP(t *testing.T) {
	r := saved(t, map[string]string{forwardsPage: `parsePortMapping = '79|web|TCP|192.168.1.50|1|1|1|1|Yes&80|console|UDP|192.168.1.70|2|2|2|2|Yes';`})
	if v := list(t, r.NAT.Forwards); v[0].UPnP || !v[1].UPnP {
		t.Errorf("got %+v, want only the second made by UPnP", v)
	}
}
