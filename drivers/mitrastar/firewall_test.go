package mitrastar

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	dosOff      = router.DoSProtection{TCP: 500, UDP: 5000, ICMP: 5}
	dosOn       = *edited(dosOff, func(v *router.DoSProtection) { v.Enabled = true })
	dosLimited  = *edited(dosOff, func(v *router.DoSProtection) { v.TCP, v.Log = 600, true })
	firewallOn  = router.Firewall{Enabled: true}
	firewallOff = router.Firewall{}
)

const checkedOn, checkedOff = `_ON" checked>`, `_OFF" >`

func (f *fakeSecurity) serveFirewall(form url.Values) string {
	if form.Get("FirewallFlag") == "1" {
		f.firewallOff = form.Get("FirewallRadioFlag") == "No"
	}
	if f.firewallOff {
		return f.page(firewallPage, checkedOn, `_ON">`, checkedOff, `_OFF" checked>`)
	}
	return f.page(firewallPage)
}

func (f *fakeSecurity) serveDoS(form url.Values) string {
	if form.Get("FirewallDosFlag") == "1" {
		f.dos.Enabled = form.Get("firewallDosRadioFlag") == "1"
	}
	if form.Get("FirewallDosAdvFlag") == "1" {
		f.dos.TCP, _ = strconv.Atoi(form.Get("fwTcpSecCount"))
		f.dos.UDP, _ = strconv.Atoi(form.Get("fwUdpSecCount"))
		f.dos.ICMP, _ = strconv.Atoi(form.Get("fwIcmpSecCount"))
		f.dos.ICMPRedirect = form.Get("icmpRedirect_Active_H") == "Enable"
		f.dos.Log = form.Get("DoS_LOG_Active_H") == "Enable"
	}
	if f.dos.Enabled {
		return f.page(dosPage, `value="1" >`, `value="1" checked>`, `value="0" checked>`, `value="0">`)
	}
	return f.page(dosPage)
}

func (f *fakeSecurity) dosLimits(url.Values) string {
	swap := []string{`"500"`, strconv.Quote(strconv.Itoa(f.dos.TCP)), `"5000"`, strconv.Quote(strconv.Itoa(f.dos.UDP)), `value="5"`, `value="` + strconv.Itoa(f.dos.ICMP) + `"`}
	for _, o := range []struct {
		on   bool
		name string
	}{{f.dos.ICMPRedirect, "icmpRedirect_Active"}, {f.dos.Log, "DoS_LOG_Active"}} {
		if o.on {
			on, off := `name="`+o.name+`" value="Enable"  />`, `name="`+o.name+`" value="Disable" checked />`
			swap = append(swap, on, strings.Replace(on, "/>", "checked />", 1), off, strings.Replace(off, "checked ", "", 1))
		}
	}
	return f.page(dosLimitsPage, swap...)
}

func TestFirewallPages(t *testing.T) {
	s := saved(t, nil).Security
	equal(t, get(t, s.Firewall), firewallOn)
	equal(t, get(t, s.DoS), dosOff)
	equal(t, list(t, s.Policies), []router.FirewallPolicy{
		{ID: "1", Name: "lan4", IPVersion: 4, Interface: "br0", Direction: "in", Action: router.FirewallAllow},
		{ID: "2", Name: "wan6", IPVersion: 6, Interface: "ppp0", Direction: "in", Action: router.FirewallDrop, Rules: 10},
	})

	both := strings.Replace(fixture(t, firewallPage+".html"), checkedOff, `_OFF" checked>`, 1)
	if v, err := saved(t, map[string]string{firewallPage: both}).Security.Firewall.Get(t.Context()); err == nil {
		t.Errorf("got %v for a page with both options checked, want an error", v)
	}
	for _, old := range []string{"Firewall_No_2", ">Permit<"} {
		page := strings.Replace(fixture(t, firewallPoliciesPage+".html"), old, ">?<", 1)
		if v, err := saved(t, map[string]string{firewallPoliciesPage: page}).Security.Policies.List(t.Context()); err == nil {
			t.Errorf("got %v without %s, want an error", v, old)
		}
	}
}

func TestFirewallSwitch(t *testing.T) {
	t.Parallel()
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.Firewall] { return r.Security.Firewall }, drivertest.Edits[router.Firewall]{
		Valid:   map[string]router.Edit[router.Firewall]{"turn off": {Before: &firewallOn, After: &firewallOff}},
		Stale:   router.Edit[router.Firewall]{Before: &firewallOff, After: &firewallOn},
		Refused: map[string]drivertest.Refusal[router.Firewall]{"empty": {Want: "empty edit"}},
	})
}

func TestDoSProtection(t *testing.T) {
	t.Parallel()
	to := func(change func(*router.DoSProtection)) router.Edit[router.DoSProtection] {
		return router.Edit[router.DoSProtection]{Before: &dosOff, After: edited(dosOff, change)}
	}
	drivertest.RunSetting(t, suite, func(r *router.Router) router.Reader[router.DoSProtection] { return r.Security.DoS }, drivertest.Edits[router.DoSProtection]{
		Valid: map[string]router.Edit[router.DoSProtection]{
			"turn on": {Before: &dosOff, After: &dosOn},
			"limits":  {Before: &dosOff, After: &dosLimited},
		},
		Stale: router.Edit[router.DoSProtection]{Before: &dosOn, After: &dosOff},
		Refused: map[string]drivertest.Refusal[router.DoSProtection]{
			"both forms": {Edit: to(func(v *router.DoSProtection) { v.Enabled, v.TCP = true, 1 }), Want: "separate steps"},
			"zero":       {Edit: to(func(v *router.DoSProtection) { v.UDP = 0 }), Want: "between 1 and 9999"},
			"too high":   {Edit: to(func(v *router.DoSProtection) { v.ICMP = 10000 }), Want: "between 1 and 9999"},
		}})
}

func TestFirewallForms(t *testing.T) {
	f := newFakeSecurity(t)
	s := openSecurity(t, f)
	fw, dos := settingOf(t, s.Firewall), settingOf(t, s.DoS)
	c, err := router.PlanSetting(t.Context(), fw, router.Edit[router.Firewall]{Before: &firewallOn, After: &firewallOff})
	if err != nil || !strings.Contains(c.Impact.Warning, "anyone on the internet") {
		t.Errorf("got %+v, %v, want a warning about what is exposed", c.Impact, err)
	}
	for _, err := range []error{
		c.Do(t.Context()),
		router.SaveSetting(t.Context(), dos, router.Edit[router.DoSProtection]{Before: &dosOff, After: &dosLimited}),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	on := *edited(dosLimited, func(v *router.DoSProtection) { v.Enabled = true })
	if err := router.SaveSetting(t.Context(), dos, router.Edit[router.DoSProtection]{Before: &dosLimited, After: &on}); err != nil {
		t.Error(err)
	}
	equal(t, f.forms, []string{
		"FirewallFlag=1&FirewallRadioFlag=No",
		"DoS_LOG_Active_H=Enable&FirewallDosAdvFlag=1&fwIcmpSecCount=5&fwTcpSecCount=600&fwUdpSecCount=5000&icmpRedirect_Active_H=Disable",
		"FirewallDosFlag=1&firewallDosRadioFlag=1",
	})
}
