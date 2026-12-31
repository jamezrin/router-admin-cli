package mitrastar

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func net4(s string) netip.Prefix { return netip.MustParsePrefix(s) }

var (
	guest4 = router.FirewallRule{ID: "br0I4.1", Name: "guest", Interface: "br0", Direction: "in", Protocol: router.TCPUDP,
		Source: net4("192.168.1.66/32"), SourcePorts: ports(1000, 2000), Destination: net4("198.51.100.0/24"),
		Action: router.FirewallReject, RejectWith: "icmp-port-unreachable", Enabled: true}
	manage4 = router.FirewallRule{ID: "ppp0I4.1", Name: "Default_TR069", Interface: "ppp0", Direction: "in", Protocol: router.TCP,
		Source: net4("203.0.113.1/25"), DestinationPorts: ports(7547, 7547), Action: router.FirewallAllow, Enabled: true}
	ping4 = router.FirewallRule{ID: "ppp0I4.2", Name: "ICMP", Interface: "ppp0", Direction: "in", Protocol: router.ICMP, ICMPType: "echo-request",
		Action: router.FirewallAllow, Enabled: true}
	https4 = router.FirewallRule{ID: "ppp0I4.3", Name: "HTTPS", Interface: "ppp0", Direction: "in", Protocol: router.TCP,
		Source: net4("203.0.113.1/25"), DestinationPorts: ports(443, 443), Action: router.FirewallAllow}
	extra4 = router.FirewallRule{Name: "extra", Interface: "ppp0", Direction: "in", Protocol: router.UDP,
		Source: net4("192.0.2.0/24"), Destination: net4("192.0.2.9/32"), DestinationPorts: ports(9000, 9001), Action: router.FirewallDrop}
	lanDrop = router.FirewallRule{Name: "block", Interface: "br0", Direction: "in", Protocol: router.TCP, Action: router.FirewallDrop, Enabled: true}
)

// fakeFirewallRules keeps the rules as the dialog sends them, by policy.
type fakeFirewallRules struct {
	policy map[string][]url.Values
	view   string
	views  []string // chosen so far
	dialog url.Values
}

func newFakeFirewallRules() fakeFirewallRules {
	rule := func(s string) url.Values {
		v, err := url.ParseQuery(s)
		if err != nil {
			panic(err)
		}
		return v
	}
	return fakeFirewallRules{
		view: "none",
		policy: map[string][]url.Values{
			"br0I4": {rule("cusSrvName=guest&FWRCfg_Active_H=Yes&FWRCfg_Proto_H=TCPorUDP&FWRCfg_SrcIP=192.168.1.66&FWRCfg_SrcSPort=1000&FWRCfg_SrcEPort=2000&FWRCfg_DestIP=198.51.100.0&FWRCfg_DestSubnetMask=255.255.255.0&FWRCfg_Action_H=Reject&FWRCfg_RejectType=icmp-port-unreachable")},
			"ppp0I4": {
				rule("cusSrvName=Default_TR069&FWRCfg_Active_H=Yes&FWRCfg_Proto_H=TCP&FWRCfg_SrcIP=203.0.113.1&FWRCfg_SrcSubnetMask=255.255.255.128&FWRCfg_DstSPort=7547&FWRCfg_DstEPort=7547&FWRCfg_Action_H=Permit"),
				rule("cusSrvName=ICMP&FWRCfg_Active_H=Yes&FWRCfg_Proto_H=ICMP&icmptype=echo-request&FWRCfg_Action_H=Permit"),
				rule("cusSrvName=HTTPS&FWRCfg_Active_H=No&FWRCfg_Proto_H=TCP&FWRCfg_SrcIP=203.0.113.1&FWRCfg_SrcSubnetMask=255.255.255.128&FWRCfg_DstSPort=443&FWRCfg_Action_H=Permit"),
			},
		},
	}
}

// choosesFirewallView recognises the form that chooses the rules to show, which
// changes nothing else.
func choosesFirewallView(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/cgi-bin/"+firewallRuleTarget && r.PostFormValue("dirChange") == "1"
}

func (f *fakeSecurity) policies(url.Values) string {
	return f.page(firewallPoliciesPage, `Num_1">0<`, fmt.Sprintf(`Num_1">%d<`, len(f.rules.policy["br0I4"])),
		`IPVersion_2">IPv6<`, `IPVersion_2">IPv4<`, `Num_2">10<`, fmt.Sprintf(`Num_2">%d<`, len(f.rules.policy["ppp0I4"])))
}

func (f *fakeSecurity) view(url.Values) string {
	if f.rules.view == "none" {
		return f.page(firewallViewPage)
	}
	v := `"` + f.rules.view + `"`
	return f.page(firewallViewPage, v, v+` selected="selected"`)
}

func (f *fakeSecurity) ruleTable(url.Values) string {
	var rows strings.Builder
	for i, r := range f.rules.policy[f.rules.view] {
		criteria := ""
		for _, x := range []struct{ field, label string }{
			{"FWRCfg_Proto_H", " Protocol:"}, {"icmptype", " IcmpType:"},
			{"FWRCfg_SrcIP", " Src IP:"}, {"FWRCfg_SrcSubnetMask", " Src Mask:"}, {"FWRCfg_SrcSPort", " Src Port:"}, {"FWRCfg_SrcEPort", ":"},
			{"FWRCfg_DestIP", " Dst IP:"}, {"FWRCfg_DestSubnetMask", " Dst Mask:"}, {"FWRCfg_DstSPort", " Dst Port:"}, {"FWRCfg_DstEPort", ":"},
		} {
			if v := r.Get(x.field); v != "" && (x.field != "icmptype" || r.Get("FWRCfg_Proto_H") == "ICMP") {
				criteria += x.label + v
			}
		}
		action := "Action:" + r.Get("FWRCfg_Action_H")
		if action == "Action:Reject" {
			action += " RejectType:" + r.Get("FWRCfg_RejectType")
		}
		name, _, _ := strings.Cut(f.rules.view, "I")
		fmt.Fprintf(&rows, `<tr><td id="FrwlRule_No_%[1]d">%[1]d</td><td id="FrwlRule_Active_%[1]d">%[3]s</td><td id="FrwlRule_Name_%[1]d">%[4]s</td>`+
			`<td id="FrwlRule_IfName_%[1]d">%[5]s</td><td id="FrwlRule_Filter_Criteria_%[1]d">%[6]s</td><td id="FrwlRule_Action_%[1]d">%[7]s</td>`+
			`<td><a onclick="editClick(%[2]d);"></a><a onclick="deleteClick(%[2]d);"></a></td></tr>`,
			i+1, i, r.Get("FWRCfg_Active_H"), r.Get("cusSrvName"), name, criteria, action)
	}
	return f.page(firewallRulesPage, "</table>", rows.String()+"</table>")
}

// ruleDialog gets the parameters in the address of the dialog.
func (f *fakeSecurity) ruleDialog(q url.Values) string {
	f.rules.dialog = q
	index := `FirewallRuleIndexFlag" value="`
	swap := []string{index + "0", index + q.Get("Index")}
	if q.Get("Action") == "0" {
		return f.page(firewallRuleDialog, swap...)
	}
	i, _ := strconv.Atoi(q.Get("Index"))
	r := f.rules.policy[f.rules.view][i]
	swap = append(swap, "ruleActionFlag = 0", "ruleActionFlag = 2")
	if r.Get("FWRCfg_Active_H") == "Yes" {
		swap = append(swap, `value="checkbox" >`, `value="checkbox" checked>`)
	}
	for name, v := range r {
		option := v[0]
		switch name {
		case "cusSrvName", "FWRCfg_SrcIP", "FWRCfg_SrcSubnetMask", "FWRCfg_SrcSPort", "FWRCfg_SrcEPort", "FWRCfg_DestIP", "FWRCfg_DestSubnetMask", "FWRCfg_DstSPort", "FWRCfg_DstEPort":
			swap = append(swap, `name="`+name+`" value="`, `name="`+name+`" value="`+option)
			continue
		case "FWRCfg_Action_H":
			option = map[string]string{"Permit": "0", "Drop": "1", "Reject": "2"}[option]
			swap = append(swap, `value="0"selected>Permit`, `value="0">Permit`, `<option value="`+option+`">`, `<option value="`+option+`"selected>`)
		case "FWRCfg_Proto_H":
			swap = append(swap, `"TCP"selected`, `"TCP"`, `<option value="`+option+`">`, `<option value="`+option+`"selected>`)
		case "icmptype", "FWRCfg_RejectType":
			// Like the router, leave the default marked too.
			if o := `<option value='` + option + `'>`; strings.Contains(fixture(f.t, firewallRuleDialog+".html"), o) {
				swap = append(swap, o, strings.Replace(o, ">", "selected>", 1))
			}
		}
	}
	return f.page(firewallRuleDialog, swap...)
}

// writeRules tells adding from editing by the last dialog.
func (f *fakeSecurity) writeRules(form url.Values) string {
	p := f.rules.policy[f.rules.view]
	i, err := strconv.Atoi(form.Get("FirewallRuleIndexFlag"))
	switch {
	case err != nil:
		f.t.Errorf("no index in %v", form)
	case form.Get("FirewallActionFlag") == "1":
		p = slices.Delete(p, i, i+1)
	case form.Get("FirewallRuleEditFlag") != "1" || f.rules.dialog.Get("Index") != strconv.Itoa(i):
		f.t.Errorf("sent %v after the dialog %v", form, f.rules.dialog)
	case f.rules.dialog.Get("Action") == "0":
		p = slices.Insert(p, i, form)
	default:
		p[i] = form
	}
	f.rules.policy[f.rules.view] = p
	return ""
}

type rule4Edit = router.Edit[router.FirewallRule]

func pickRules(r *router.Router) router.Lister[router.FirewallRule] { return r.Security.Rules }

func TestFirewallRulePages(t *testing.T) {
	f := newFakeSecurity(t)
	equal(t, list(t, openSecurity(t, f).Rules), []router.FirewallRule{guest4, manage4, ping4, https4})
	equal(t, f.rules.views, []string{"br0I4", "ppp0I4", "none"})

	// The router may show the only rules already.
	f = newFakeSecurity(t)
	f.rules.policy["br0I4"], f.rules.view = nil, "ppp0I4"
	if got := list(t, openSecurity(t, f).Rules); len(got) != 3 || f.rules.views != nil {
		t.Errorf("got %v after choosing %v", got, f.rules.views)
	}

	for _, change := range []string{"FWRCfg_Active_H=Maybe", "FWRCfg_Action_H=Log", "FWRCfg_SrcSubnetMask=255.0.255.0", "FWRCfg_SrcIP=", "FWRCfg_DstSPort=web", "FWRCfg_DstSPort=70000", "FWRCfg_Proto_H=TCP Length:7"} {
		f := newFakeSecurity(t)
		name, value, _ := strings.Cut(change, "=")
		f.rules.policy["ppp0I4"][0].Set(name, value)
		if v, err := openSecurity(t, f).Rules.List(t.Context()); err == nil {
			t.Errorf("got %v with %s, want an error", v, change)
		}
	}
}

// The router may still show the rules of another policy.
func TestFirewallRulesOfAnotherPolicy(t *testing.T) {
	f := newFakeSecurity(t)
	s := newFakeRouter(t)
	s.security = f
	ignored := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !choosesFirewallView(r) {
			s.ServeHTTP(w, r)
		}
	})
	if _, err := openAt(t, ignored).Security.Rules.List(t.Context()); err == nil || !strings.Contains(err.Error(), "shows the firewall rules for none") {
		t.Errorf("got %v", err)
	}
}

func TestFirewallRuleEditor(t *testing.T) {
	t.Parallel()
	add := func(change func(*router.FirewallRule)) rule4Edit { return rule4Edit{After: edited(extra4, change)} }
	change := func(r router.FirewallRule, change func(*router.FirewallRule)) rule4Edit {
		return rule4Edit{Before: &r, After: edited(r, change)}
	}
	drivertest.RunEditor(t, suite, pickRules, drivertest.Edits[router.FirewallRule]{
		Valid: map[string]rule4Edit{
			"add last":         {After: &extra4},
			"add between":      {After: &extra4, At: new(2)},
			"add to the first": {After: edited(lanDrop, func(r *router.FirewallRule) { r.Enabled = false }), At: new(0)},
			"add icmp": add(func(r *router.FirewallRule) {
				r.Protocol, r.ICMPType, r.DestinationPorts = router.ICMP, "any", router.PortRange{}
			}),
			"enable":            change(https4, func(r *router.FirewallRule) { r.Enabled = true }),
			"disable":           change(guest4, func(r *router.FirewallRule) { r.Enabled = false }),
			"change everything": change(guest4, func(r *router.FirewallRule) { *r = extra4; r.ID, r.Interface = guest4.ID, "br0" }),
			"icmp to tcp":       change(ping4, func(r *router.FirewallRule) { r.Protocol, r.ICMPType = router.TCP, "" }),
			"any":               change(https4, func(r *router.FirewallRule) { r.Source, r.DestinationPorts = netip.Prefix{}, router.PortRange{} }),
			"remove":            {Before: &ping4},
		},
		Stale: rule4Edit{Before: edited(https4, func(r *router.FirewallRule) { r.Name = "old" })},
		Refused: map[string]drivertest.Refusal[router.FirewallRule]{
			"empty":              {Want: "empty edit"},
			"other policy":       {Edit: add(func(r *router.FirewallRule) { r.Interface = "ppp9" }), Want: "no IPv4 policy"},
			"place of others":    {Edit: rule4Edit{After: &extra4, At: new(0)}, Want: "from position 2 to 5"},
			"move":               {Edit: rule4Edit{Before: &ping4, After: &ping4, At: new(1)}, Want: "cannot move"},
			"new direction":      {Edit: change(ping4, func(r *router.FirewallRule) { r.Interface = "br0" }), Want: "direction"},
			"no name":            {Edit: add(func(r *router.FirewallRule) { r.Name = "" }), Want: "name must"},
			"markup in name":     {Edit: add(func(r *router.FirewallRule) { r.Name = "<b>" }), Want: "name must"},
			"long name":          {Edit: add(func(r *router.FirewallRule) { r.Name = strings.Repeat("a", 41) }), Want: "name must"},
			"protocol":           {Edit: add(func(r *router.FirewallRule) { r.Protocol = "GRE" }), Want: "unsupported protocol"},
			"no action":          {Edit: add(func(r *router.FirewallRule) { r.Action = "" }), Want: "unsupported action"},
			"icmp type for udp":  {Edit: add(func(r *router.FirewallRule) { r.ICMPType = "any" }), Want: "only rules for ICMP"},
			"unknown icmp type":  {Edit: change(ping4, func(r *router.FirewallRule) { r.ICMPType = "x" }), Want: "one of any, host-unreachable"},
			"no icmp type":       {Edit: add(func(r *router.FirewallRule) { r.Protocol, r.DestinationPorts = router.ICMP, router.PortRange{} }), Want: "choose the ICMP type"},
			"icmp with ports":    {Edit: add(func(r *router.FirewallRule) { r.Protocol, r.ICMPType = router.ICMP, "any" }), Want: "no ports"},
			"invalid ports":      {Edit: add(func(r *router.FirewallRule) { r.SourcePorts = ports(9, 8) }), Want: "invalid source ports"},
			"ipv6":               {Edit: add(func(r *router.FirewallRule) { r.Source = net4("2001:db8::/32") }), Want: "IPv4 address"},
			"local address":      {Edit: add(func(r *router.FirewallRule) { r.Source = net4("127.0.0.1/8") }), Want: "does not accept"},
			"address of network": {Edit: add(func(r *router.FirewallRule) { r.Destination = net4("192.0.2.0/32") }), Want: "does not accept"},
			"broadcast":          {Edit: add(func(r *router.FirewallRule) { r.Destination = net4("192.0.2.255/24") }), Want: "does not accept"},
			"no answer":          {Edit: add(func(r *router.FirewallRule) { r.Action = router.FirewallReject }), Want: "one of icmp-net-unreachable"},
			"answer to a drop":   {Edit: add(func(r *router.FirewallRule) { r.RejectWith = "tcp-reset" }), Want: "only rules that reject"},
			"reset udp":          {Edit: add(func(r *router.FirewallRule) { r.Action, r.RejectWith = router.FirewallReject, "tcp-reset" }), Want: "only TCP"},
			"same rule":          {Edit: add(func(r *router.FirewallRule) { *r = https4; r.ID, r.Name = "", "copy" }), Want: `rule "HTTPS" is the same`},
			"management port":    {Edit: add(func(r *router.FirewallRule) { r.DestinationPorts = ports(7547, 7547) }), Want: "remote management"},
		}})
}

func TestFirewallRuleForms(t *testing.T) {
	f := newFakeSecurity(t)
	ed := editorOf(t, openSecurity(t, f).Rules)
	for _, e := range []rule4Edit{
		{After: &extra4, At: new(2)},
		{Before: &manage4, After: edited(manage4, func(r *router.FirewallRule) { r.Enabled = false })},
		{Before: &guest4, After: edited(guest4, func(r *router.FirewallRule) { r.SourcePorts = ports(80, 80) })},
		{Before: &guest4},
	} {
		if e.After == nil {
			e.Before = edited(guest4, func(r *router.FirewallRule) { r.SourcePorts = ports(80, 80) })
		}
		if err := router.Save(t.Context(), ed, e); err != nil {
			t.Fatal(err)
		}
	}
	const (
		ipv6     = "FWRCfg_DestIP_IPv6=&FWRCfg_DestSubnetMask=%s&FWRCfg_DestSubnetMask_IPv6="
		constant = "&FirewallRuleEditFlag=1&FirewallRuleIPTypeFlag=0&FirewallRuleIndexFlag="
	)
	equal(t, f.forms, []string{
		"FWRCfg_Action_H=Drop&FWRCfg_Active_H=No&FWRCfg_DestIP=192.0.2.9&" + fmt.Sprintf(ipv6, "255.255.255.255") +
			"&FWRCfg_DstEPort=9001&FWRCfg_DstSPort=9000&FWRCfg_Proto_H=UDP&FWRCfg_Reject6Type=icmp6-no-route&FWRCfg_RejectType=icmp-net-unreachable" +
			"&FWRCfg_ServiceSelect=Any%5BAll%5D&FWRCfg_ServiceSelectFlag=0&FWRCfg_SrcEPort=&FWRCfg_SrcIP=192.0.2.0&FWRCfg_SrcIP_IPv6=&FWRCfg_SrcSPort=" +
			"&FWRCfg_SrcSubnetMask=255.255.255.0&FWRCfg_SrcSubnetMask_IPv6=" + constant + "1&cusSrvName=extra&icmp6sample=destination-unreachable&icmptype=any",
		"FWRCfg_Action_H=Permit&FWRCfg_Active_H=No&FWRCfg_DestIP=&" + fmt.Sprintf(ipv6, "") +
			"&FWRCfg_DstEPort=7547&FWRCfg_DstSPort=7547&FWRCfg_Proto_H=TCP&FWRCfg_Reject6Type=icmp6-no-route&FWRCfg_RejectType=icmp-net-unreachable" +
			"&FWRCfg_ServiceSelect=Any%5BAll%5D&FWRCfg_ServiceSelectFlag=0&FWRCfg_SrcEPort=&FWRCfg_SrcIP=203.0.113.1&FWRCfg_SrcIP_IPv6=&FWRCfg_SrcSPort=" +
			"&FWRCfg_SrcSubnetMask=255.255.255.128&FWRCfg_SrcSubnetMask_IPv6=" + constant + "0&cusSrvName=Default_TR069&icmp6sample=destination-unreachable&icmptype=any",
		"FWRCfg_Action_H=Reject&FWRCfg_Active_H=Yes&FWRCfg_DestIP=198.51.100.0&" + fmt.Sprintf(ipv6, "255.255.255.0") +
			"&FWRCfg_DstEPort=&FWRCfg_DstSPort=&FWRCfg_Proto_H=TCPorUDP&FWRCfg_Reject6Type=icmp6-no-route&FWRCfg_RejectType=icmp-port-unreachable" +
			"&FWRCfg_ServiceSelect=Any%5BAll%5D&FWRCfg_ServiceSelectFlag=0&FWRCfg_SrcEPort=&FWRCfg_SrcIP=192.168.1.66&FWRCfg_SrcIP_IPv6=&FWRCfg_SrcSPort=80" +
			"&FWRCfg_SrcSubnetMask=&FWRCfg_SrcSubnetMask_IPv6=" + constant + "0&cusSrvName=guest&icmp6sample=destination-unreachable&icmptype=any",
		"FirewallActionFlag=1&FirewallRuleFlag=1&FirewallRuleIndexFlag=0",
	})
}

func TestFirewallRulesFull(t *testing.T) {
	f := newFakeSecurity(t)
	for i := range 37 {
		r, _ := url.ParseQuery(f.rules.policy["ppp0I4"][2].Encode())
		r.Set("FWRCfg_DstSPort", strconv.Itoa(1000+i))
		f.rules.policy["ppp0I4"] = append(f.rules.policy["ppp0I4"], r)
	}
	if err := editorOf(t, openSecurity(t, f).Rules).Check(t.Context(), rule4Edit{After: &extra4}); err == nil || !strings.Contains(err.Error(), "already has 40") {
		t.Errorf("got %v", err)
	}
}

// A rule with something that the dialog would change must stay as it is.
func TestFirewallRuleThatTheDialogCannotShow(t *testing.T) {
	f := newFakeSecurity(t)
	f.rules.policy["ppp0I4"][2].Del("FWRCfg_Proto_H")
	ed := editorOf(t, openSecurity(t, f).Rules)
	odd := edited(https4, func(r *router.FirewallRule) { r.Protocol = "" })
	if err := ed.Check(t.Context(), rule4Edit{Before: odd, After: edited(*odd, func(r *router.FirewallRule) { r.Enabled = true })}); err == nil || !strings.Contains(err.Error(), "would lose them") {
		t.Errorf("got %v", err)
	}
}

func TestFirewallRuleImpact(t *testing.T) {
	set := func(r router.FirewallRule, change func(*router.FirewallRule)) *router.FirewallRule {
		return edited(r, change)
	}
	on := func(r *router.FirewallRule) { r.Enabled = true }
	for name, tc := range map[string]struct {
		edit    rule4Edit
		warning string
		lockout bool
	}{
		"rename":                    {edit: rule4Edit{Before: &manage4, After: set(manage4, func(r *router.FirewallRule) { r.Name = "new" })}},
		"remove what is off":        {edit: rule4Edit{Before: &https4}},
		"add turned off":            {edit: rule4Edit{After: &extra4}},
		"remove management":         {edit: rule4Edit{Before: &manage4}, warning: "operator may need"},
		"change management":         {edit: rule4Edit{Before: &manage4, After: set(manage4, func(r *router.FirewallRule) { r.Enabled = false })}, warning: "operator may need"},
		"block from the internet":   {edit: rule4Edit{After: set(extra4, on)}, warning: "does not reach"},
		"allow a network":           {edit: rule4Edit{After: set(extra4, func(r *router.FirewallRule) { r.Enabled, r.Action = true, router.FirewallAllow })}},
		"allow everyone":            {edit: rule4Edit{Before: &https4, After: set(https4, func(r *router.FirewallRule) { r.Enabled, r.Source = true, netip.Prefix{} })}, warning: "anyone on the internet"},
		"block the panel":           {edit: rule4Edit{After: &lanDrop, At: new(1)}, lockout: true},
		"block the panel by source": {edit: rule4Edit{After: set(lanDrop, func(r *router.FirewallRule) { r.Source = net4("192.168.1.64/28") }), At: new(1)}, lockout: true},
		"block another port":        {edit: rule4Edit{After: set(lanDrop, func(r *router.FirewallRule) { r.DestinationPorts = ports(25, 25) }), At: new(1)}},
		"block another network":     {edit: rule4Edit{After: set(lanDrop, func(r *router.FirewallRule) { r.Source = net4("192.0.2.0/24") }), At: new(1)}},
		"block another destination": {edit: rule4Edit{After: set(lanDrop, func(r *router.FirewallRule) { r.Destination = net4("192.0.2.0/24") }), At: new(1)}},
	} {
		c, err := router.Plan(t.Context(), editorOf(t, openSecurity(t, newFakeSecurity(t)).Rules), tc.edit)
		if err != nil || c.Impact.Lockout != tc.lockout || !strings.Contains(c.Impact.Warning, tc.warning) || (!tc.lockout && tc.warning == "" && c.Impact.Warning != "") {
			t.Errorf("%s: got %+v, %v", name, c.Impact, err)
		}
	}
}

func TestBlocksPort(t *testing.T) {
	lan := net4("192.168.1.1/24")
	allow := router.FirewallRule{Protocol: router.TCP, Action: router.FirewallAllow, Enabled: true}
	some := *edited(allow, func(r *router.FirewallRule) { r.Source = net4("192.168.1.10/32") })
	permit, drop := router.FirewallPolicy{Action: router.FirewallAllow}, router.FirewallPolicy{Action: router.FirewallDrop}
	for name, tc := range map[string]struct {
		rules  []router.FirewallRule
		policy router.FirewallPolicy
		want   bool
	}{
		"no rules":              {nil, permit, false},
		"no rules, closed":      {nil, drop, true},
		"allowed first":         {[]router.FirewallRule{allow, lanDrop}, drop, false},
		"allowed too late":      {[]router.FirewallRule{lanDrop, allow}, permit, true},
		"only one allowed":      {[]router.FirewallRule{some, lanDrop}, permit, true},
		"only one, then policy": {[]router.FirewallRule{some}, drop, true},
	} {
		if got := blocksPort(tc.rules, tc.policy, lan, 443); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
