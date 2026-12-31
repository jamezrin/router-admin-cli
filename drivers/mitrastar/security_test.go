package mitrastar

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// fakeSecurity keeps the security settings like the router. Its pages are the
// saved ones with other values.
type fakeSecurity struct {
	t      testing.TB
	ignore bool // accept writes without applying them
	forms  []string

	firewallOff bool
	dos         router.DoSProtection
	mode        string
	filters     map[string]string   // the cells after the id
	parental    []map[string]string // forms, nil if the position is free
	ipv6        []string
	rules       fakeFirewallRules
}

func newFakeSecurity(t testing.TB) *fakeSecurity {
	return &fakeSecurity{
		t: t, dos: dosOff, mode: "0",
		filters:  map[string]string{"1": "Yes|LAN|Incoming|02:00:00:00:00:10", "3": "No|ppp0|All|02:00:00:00:00:20"},
		parental: []map[string]string{nil, savedParental},
		rules:    newFakeFirewallRules(),
		ipv6:     []string{"web|TCP|443|443|2001:db8::50|Yes|ppp0|In|Permit", "game|TCPorUDP|7000|7010|NA|N/A|ppp0|In|Permit", "ping|ICMPv6|||NA|Yes|br0|Out|Reject"},
	}
}

func (f *fakeSecurity) handler(path string) func(url.Values) string {
	return map[string]func(url.Values) string{
		firewallPage:         f.serveFirewall,
		dosPage:              f.serveDoS,
		dosLimitsPage:        f.dosLimits,
		macFiltersPage:       f.serveFilters,
		firewallPoliciesPage: f.policies,
		firewallViewPage:     f.view,
		firewallRulesPage:    f.ruleTable,
		firewallRuleTarget:   f.writeRules,
		firewallRuleFrame:    func(url.Values) string { return f.page(firewallRuleFrame) },
		firewallRuleDialog:   f.ruleDialog,
		macFilterListPage:    f.filterList,
		parentalPage:         f.serveParental,
		parentalAddPage:      f.addParental,
		ipv6Page:             f.serveIPv6,
	}[strings.TrimPrefix(path, "/cgi-bin/")]
}

func (f *fakeSecurity) serves(path string) bool { return f.handler(path) != nil }

// serve gives the handler of a page the form, or nil to read.
func (f *fakeSecurity) serve(w http.ResponseWriter, r *http.Request) {
	var form url.Values
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		form = r.PostForm
		if choosesFirewallView(r) {
			f.rules.view = form.Get("RuleIntfDir")
			f.rules.views = append(f.rules.views, f.rules.view)
			return
		}
		f.forms = append(f.forms, form.Encode())
		if f.ignore {
			return
		}
	}
	if strings.HasSuffix(r.URL.Path, firewallRuleDialog) {
		form = r.URL.Query()
	}
	fmt.Fprint(w, f.handler(r.URL.Path)(form))
}

// page returns a saved page with replacements, each of which must have effect.
func (f *fakeSecurity) page(name string, oldNew ...string) string {
	s := fixture(f.t, name+".html")
	for i := 0; i < len(oldNew); i += 2 {
		if !strings.Contains(s, oldNew[i]) {
			f.t.Errorf("%s does not contain %q", name, oldNew[i])
		}
		s = strings.Replace(s, oldNew[i], oldNew[i+1], 1)
	}
	return s
}

func openSecurity(t *testing.T, f *fakeSecurity) router.Security {
	t.Helper()
	s := newFakeRouter(t)
	s.security = f
	return open(t, s).Security
}

// editorOf returns a list whose changes are still untested on real hardware.
func editorOf[T any](t *testing.T, l router.Lister[T]) router.Editor[T] {
	t.Helper()
	ed, _ := router.Editable(l)
	if ed == nil {
		t.Fatal("cannot be changed")
	}
	return ed
}

func settingOf[T any](t *testing.T, r router.Reader[T]) router.Setting[T] {
	t.Helper()
	s, _ := router.Changeable(r)
	if s == nil {
		t.Fatal("cannot be changed")
	}
	return s
}

// edited returns a changed copy of v.
func edited[T any](v T, change func(*T)) *T {
	change(&v)
	return &v
}
