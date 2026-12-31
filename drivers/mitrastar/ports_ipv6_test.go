package mitrastar

import (
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var (
	web6 = router.IPv6Port{ID: "1.1", Name: "web", Protocol: router.TCP, Target: ip("2001:db8::50"),
		Ports: ports(443, 443), Action: router.FirewallAllow, Enabled: true}
	game6  = router.IPv6Port{ID: "1.2", Name: "game", Protocol: router.TCPUDP, Ports: ports(7000, 7010), Action: router.FirewallAllow}
	ping6  = router.IPv6Port{ID: "1.3", Name: "ping", Protocol: "ICMPv6", Action: router.FirewallReject, Scope: "br0 out", Enabled: true}
	extra6 = router.IPv6Port{Name: "extra", Protocol: router.UDP, Target: ip("2001:db8::60"),
		Ports: ports(9000, 9001), Action: router.FirewallAllow, Enabled: true}
)

func (f *fakeSecurity) serveIPv6(form url.Values) string {
	v := form.Get
	i, _ := strconv.Atoi(v("FirewallRuleIndexFlag"))
	chain, direction := strings.CutSuffix(v("dirName")+v("RuleIntfDir"), "I6")
	row := strings.Join([]string{v("appName"), v("protocol"), v("startWan"), v("endWan"), v("dstaddr"), v("active"), chain,
		map[bool]string{true: "In", false: "Out"}[direction], v("action")}, "|")
	switch v("submitSave") {
	case "Add":
		f.ipv6 = append(f.ipv6, row)
	case "Edit":
		f.ipv6[i-1] = row
	case "Delete":
		f.ipv6 = slices.Delete(f.ipv6, i-1, i)
	}
	var rows []string
	for i, r := range f.ipv6 {
		rows = append(rows, fmt.Sprintf("1|%d|%s", i+1, r))
	}
	return f.page(ipv6Page, "parsePortMapping = ''", "parsePortMapping = '"+strings.Join(rows, "&")+"'")
}

type ipv6Edit = router.Edit[router.IPv6Port]

func TestIPv6PortPages(t *testing.T) {
	if got := list(t, saved(t, nil).Security.IPv6Ports); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	equal(t, list(t, openSecurity(t, newFakeSecurity(t)).IPv6Ports), []router.IPv6Port{web6, game6, ping6})

	for _, row := range []string{"web|TCP|443", "web|TCP|443|443|nowhere|Yes|ppp0|In|Permit", "web|TCP|443|443|NA|Yes|ppp0|Up|Permit", "web|TCP|443|443|NA|Yes|ppp0|In|Maybe", "web|TCP|x|443|NA|Yes|ppp0|In|Permit"} {
		f := newFakeSecurity(t)
		f.ipv6 = []string{row}
		if v, err := openSecurity(t, f).IPv6Ports.List(t.Context()); err == nil {
			t.Errorf("got %v for the row %s, want an error", v, row)
		}
	}
}

func TestIPv6PortEditor(t *testing.T) {
	t.Parallel()
	add := func(change func(*router.IPv6Port)) ipv6Edit { return ipv6Edit{After: edited(extra6, change)} }
	first := 0
	drivertest.RunEditor(t, suite, func(r *router.Router) router.Lister[router.IPv6Port] { return r.Security.IPv6Ports }, drivertest.Edits[router.IPv6Port]{
		Valid: map[string]ipv6Edit{
			"add":     {After: &extra6},
			"disable": {Before: &web6, After: edited(web6, func(r *router.IPv6Port) { r.Enabled = false })},
			"remove":  {Before: &ping6},
		},
		Stale: ipv6Edit{Before: edited(web6, func(r *router.IPv6Port) { r.Name = "old" })},
		Refused: map[string]drivertest.Refusal[router.IPv6Port]{
			"empty":             {Want: "empty edit"},
			"change":            {Edit: ipv6Edit{Before: &web6, After: edited(web6, func(r *router.IPv6Port) { r.Ports = ports(80, 81) })}, Want: "remove it and add it"},
			"position":          {Edit: ipv6Edit{After: &extra6, At: &first}, Want: "at the end"},
			"separator in name": {Edit: add(func(r *router.IPv6Port) { r.Name = "a|b" }), Want: "name must"},
			"protocol":          {Edit: add(func(r *router.IPv6Port) { r.Protocol = "ICMP" }), Want: "unknown protocol"},
			"no action":         {Edit: add(func(r *router.IPv6Port) { r.Action = "" }), Want: "unsupported action"},
			"no port":           {Edit: add(func(r *router.IPv6Port) { r.Ports = router.PortRange{} }), Want: "invalid port"},
			"management port":   {Edit: add(func(r *router.IPv6Port) { r.Protocol, r.Ports = router.TCP, ports(7000, 8000) }), Want: "remote management"},
			"ipv4 target":       {Edit: add(func(r *router.IPv6Port) { r.Target = ip("192.168.1.50") }), Want: "IPv6 address"},
			"local target":      {Edit: add(func(r *router.IPv6Port) { r.Target = ip("fe80::1") }), Want: "public address"},
			"private target":    {Edit: add(func(r *router.IPv6Port) { r.Target = ip("fd00::1") }), Want: "public address"},
			"same rule":         {Edit: ipv6Edit{After: edited(web6, func(r *router.IPv6Port) { r.Name = "copy" })}, Want: `rule "web" is the same`},
			"other traffic":     {Edit: add(func(r *router.IPv6Port) { r.Scope = "br0 out" }), Want: "cannot be changed"},
			"hidden settings":   {Edit: ipv6Edit{Before: &ping6, After: edited(ping6, func(r *router.IPv6Port) { r.Enabled = false })}, Want: "web panel"},
		}})
}

func TestIPv6PortForms(t *testing.T) {
	f := newFakeSecurity(t)
	ed := editorOf(t, openSecurity(t, f).IPv6Ports)
	on := edited(game6, func(r *router.IPv6Port) { r.Enabled = true })
	for _, e := range []ipv6Edit{{After: &extra6}, {Before: &game6, After: on}, {Before: &ping6}} {
		if err := router.Save(t.Context(), ed, e); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, f.forms, []string{
		"action=Permit&active=Yes&appName=extra&appNameGen=UserDefined_IPv6In&dirName=ppp0I6&dstPrefix=128&dstaddr=2001%3Adb8%3A%3A60" +
			"&endLan=&endWan=9001&fwaction=Drop&icmptype=destination-unreachable&ipType=IPv6&protocol=UDP&pvcid=1&rejecttype=no-route" +
			"&ruleNum=0&sessionKey=&srcPrefix=128&srcaddr=&startLan=&startWan=9000&submitSave=Add&totNum=-1",
		"FirewallRuleIndexFlag=2&RuleIntfDir=ppp0I6&action=Permit&active=Yes&appName=game&dstPrefix=128&dstaddr=&endLan=&endWan=7010" +
			"&fwaction=Permit&icmptype=destination-unreachable&ipType=IPv6&protocol=TCPorUDP&rejecttype=no-route&sessionKey=&srcPrefix=128" +
			"&startLan=&startWan=7000&submitSave=Edit",
		"FirewallActionFlag=1&FirewallRuleFlag=1&FirewallRuleIndexFlag=3&RuleIntfDir=br0O6&sessionKey=&submitSave=Delete",
	})
}

func TestIPv6PolicyHasRoom(t *testing.T) {
	page := fixture(t, ipv6Page+".html")
	for name, tc := range map[string]struct{ old, new, want string }{
		"full":      {"'0',\n\t\t  '');\nvar ipver", "'40',\n\t\t  '');\nvar ipver", "already has 40"},
		"no policy": {"'IPv6',\n\t\t  '');", "'IPv4',\n\t\t  '');", "no policy"},
	} {
		changed := strings.Replace(page, tc.old, tc.new, 1)
		if changed == page {
			t.Fatalf("%s: nothing to replace", name)
		}
		ed := editorOf(t, saved(t, map[string]string{ipv6Page: changed}).Security.IPv6Ports)
		if err := ed.Check(t.Context(), ipv6Edit{After: &extra6}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestIPv6PortForEveryDeviceWarns(t *testing.T) {
	ed := editorOf(t, openSecurity(t, newFakeSecurity(t)).IPv6Ports)
	for _, e := range []struct {
		target netip.Addr
		warns  bool
	}{{netip.Addr{}, true}, {extra6.Target, false}} {
		c, err := router.Plan(t.Context(), ed, ipv6Edit{After: edited(extra6, func(r *router.IPv6Port) { r.Target = e.target })})
		if err != nil || (c.Impact.Warning != "") != e.warns {
			t.Errorf("%v: got %+v, %v", e.target, c.Impact, err)
		}
	}
}
