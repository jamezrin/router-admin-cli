package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// The operator's firewall.cgi shows the same policies without their IP version
// and number of rules.
const (
	firewallPage         = "TELFirewall_general.cgi"
	firewallPoliciesPage = "TELFirewall_Table.cgi"
	dosPage              = "TELFirewall_DoS.cgi"
	dosLimitsPage        = "TELFirewall_DoS_Adv.cgi"
	maxDoSLimit          = 9999 // the fields hold 4 digits
)

// firewallSwitch implements router.Setting.
type firewallSwitch struct{ writer }

var _ router.Impacter[router.Edit[router.Firewall]] = firewallSwitch{}

func (firewallSwitch) Impact(_ context.Context, e router.Edit[router.Firewall]) (i router.Impact, _ error) {
	if !e.After.Enabled {
		i.Warning = "without the firewall, anyone on the internet can try to connect to the router itself, and to every device that has a public IPv6 address"
	}
	return i, nil
}

func (f firewallSwitch) Get(ctx context.Context) (router.Firewall, error) {
	p, err := f.page(ctx, firewallPage)
	if err != nil {
		return router.Firewall{}, err
	}
	return router.Firewall{Enabled: p.radioPair("Firewall_General_ON", "Firewall_General_OFF")}, p.err
}

func (f firewallSwitch) Check(ctx context.Context, e router.Edit[router.Firewall]) error {
	return checkSetting(ctx, f, e)
}

func (f firewallSwitch) Apply(ctx context.Context, e router.Edit[router.Firewall]) error {
	if err := f.Check(ctx, e); err != nil {
		return err
	}
	return f.post(ctx, "/cgi-bin/"+firewallPage, url.Values{
		"FirewallFlag":      {"1"},
		"FirewallRadioFlag": {yesOrNo(e.After.Enabled)},
	})
}

func yesOrNo(v bool) string {
	if v {
		return "Yes"
	}
	return "No"
}

func enableOrDisable(v bool) string {
	if v {
		return "Enable"
	}
	return "Disable"
}

func (d device) firewallPolicies(ctx context.Context) ([]router.FirewallPolicy, error) {
	p, err := d.page(ctx, firewallPoliciesPage)
	if err != nil {
		return nil, err
	}
	if !p.has("Firewall_Def_Action_Text") {
		p.fail("firewall policies not found")
	}
	var out []router.FirewallPolicy
	for i := 1; p.has(fmt.Sprintf("Firewall_No_%d", i)); i++ {
		id := func(field string) string { return fmt.Sprintf("Firewall_%s_%d", field, i) }
		version := p.text(id("IPVersion"))
		out = append(out, router.FirewallPolicy{
			ID:        p.text(id("No")),
			Name:      p.text(id("Name")),
			IPVersion: p.atoi(id("IPVersion"), strings.TrimPrefix(version, "IPv")),
			Interface: p.text(id("IfName")),
			Direction: strings.ToLower(p.text(id("Direction"))),
			Action:    p.firewallAction(p.text(id("DefaultAction"))),
			Rules:     int(p.int(id("Num"))),
		})
	}
	if rows := p.doc.Find("tr").Length() - 1; p.err == nil && rows != len(out) {
		p.fail("read %d firewall policies out of %d", len(out), rows)
	}
	return out, p.err
}

var firewallActions = map[string]router.FirewallAction{
	"Permit": router.FirewallAllow,
	"Drop":   router.FirewallDrop,
	"Reject": router.FirewallReject,
}

func (p *page) firewallAction(s string) router.FirewallAction {
	a, ok := firewallActions[s]
	if !ok {
		p.fail("unknown firewall action %q", s)
	}
	return a
}

// dosProtection implements router.Setting.
type dosProtection struct{ writer }

var _ router.Impacter[router.Edit[router.DoSProtection]] = dosProtection{}

func (dosProtection) Impact(_ context.Context, e router.Edit[router.DoSProtection]) (i router.Impact, _ error) {
	if e.Before.Enabled && !e.After.Enabled {
		i.Warning = "without this protection, floods of packets from the internet can slow down or cut your connection"
	}
	return i, nil
}

func (s dosProtection) Get(ctx context.Context) (router.DoSProtection, error) {
	p, err := s.page(ctx, dosPage)
	if err != nil {
		return router.DoSProtection{}, err
	}
	v := router.DoSProtection{Enabled: p.radioPair("Firewall_Dos_ON", "Firewall_Dos_OFF")}
	if p.err != nil {
		return router.DoSProtection{}, p.err
	}
	if p, err = s.page(ctx, dosLimitsPage); err != nil {
		return router.DoSProtection{}, err
	}
	v.TCP = p.atoi("fwTcpSecCount", p.input("fwTcpSecCount"))
	v.UDP = p.atoi("fwUdpSecCount", p.input("fwUdpSecCount"))
	v.ICMP = p.atoi("fwIcmpSecCount", p.input("fwIcmpSecCount"))
	v.ICMPRedirect = p.radioPair("icmpRedirect_Active_Enable", "icmpRedirect_Active_Disable")
	v.Log = p.radioPair("DoS_LOG_Active_Enable", "DoS_LOG_Active_Disable")
	return v, p.err
}

func (s dosProtection) Check(ctx context.Context, e router.Edit[router.DoSProtection]) error {
	if err := checkSetting(ctx, s, e); err != nil {
		return err
	}
	// The router takes the switch and the limits in different forms, and a
	// change must be a single write.
	switched := *e.Before
	switched.Enabled = e.After.Enabled
	if switched != *e.Before && switched != *e.After {
		return errors.New("this router needs the protection to be switched and its limits to be changed in separate steps")
	}
	for _, n := range []int{e.After.TCP, e.After.UDP, e.After.ICMP} {
		if n < 1 || n > maxDoSLimit {
			return fmt.Errorf("limits must be between 1 and %d packets per second", maxDoSLimit)
		}
	}
	return nil
}

func (s dosProtection) Apply(ctx context.Context, e router.Edit[router.DoSProtection]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	a := e.After
	form := url.Values{"FirewallDosFlag": {"1"}, "firewallDosRadioFlag": {bit(a.Enabled)}}
	if a.Enabled == e.Before.Enabled {
		form = url.Values{
			"FirewallDosAdvFlag":    {"1"},
			"fwTcpSecCount":         {strconv.Itoa(a.TCP)},
			"fwUdpSecCount":         {strconv.Itoa(a.UDP)},
			"fwIcmpSecCount":        {strconv.Itoa(a.ICMP)},
			"icmpRedirect_Active_H": {enableOrDisable(a.ICMPRedirect)},
			"DoS_LOG_Active_H":      {enableOrDisable(a.Log)},
		}
	}
	return s.post(ctx, "/cgi-bin/"+dosPage, form) // both forms go here
}
