package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const ipv6Page = "lan_v6.cgi"

var (
	maxFirewallRulesRe = regexp.MustCompile(`max_sizeof_firewall_entry\s*=\s*(\d+)`)
	ipv6Protocols      = map[string]router.Protocol{"TCP": router.TCP, "UDP": router.UDP, "TCPorUDP": router.TCPUDP}
)

// ipv6Rule is a rule with what the router needs to find it.
type ipv6Rule struct {
	router.IPv6Port
	index int    // position in its policy
	chain string // the policy, such as "ppp0I6" for what enters ppp0
}

// ipv6RuleTable is the state needed to read and check IPv6 rules. They are the
// rules of the IPv6 policies of the firewall.
type ipv6RuleTable struct {
	page  *page
	rules []ipv6Rule
	wan   string // the interface that faces the internet
}

// ipv6RuleTable reads "policy|index|name|protocol|port from|port to|address|
// active|interface|direction|action", joined with "&".
func (d device) ipv6RuleTable(ctx context.Context) (t ipv6RuleTable, err error) {
	p, err := d.page(ctx, ipv6Page)
	if err != nil {
		return t, err
	}
	t = ipv6RuleTable{page: p, wan: p.doc.Find("#select_interfaceN option[selected]").AttrOr("value", "")}
	if t.wan == "" {
		p.fail("internet interface not found")
	}
	for row := range strings.SplitSeq(p.jsVar("parsePortMapping"), "&") {
		if row == "" {
			continue
		}
		f := strings.Split(row, "|")
		if len(f) != 11 {
			p.fail("IPv6 rule has %d fields instead of 11", len(f))
			break
		}
		r := ipv6Rule{index: p.atoi("IPv6 rule index", f[1]), chain: f[8] + "O6"}
		if f[9] == "In" {
			r.chain = f[8] + "I6"
		} else if f[9] != "Out" {
			p.fail("unknown direction %q of IPv6 rule", f[9])
		}
		r.IPv6Port = router.IPv6Port{
			ID:       f[0] + "." + f[1],
			Name:     f[2],
			Protocol: parseIPv6Protocol(f[3]),
			Ports:    p.ipv6Ports(f[4], f[5]),
			Enabled:  f[7] == "Yes",
			Action:   p.firewallAction(f[10]),
		}
		if !blank(f[6]) {
			r.Target = p.addr("IPv6 rule target", f[6])
		}
		if r.chain != t.wan+"I6" {
			r.Scope = f[8] + " " + strings.ToLower(f[9])
		}
		t.rules = append(t.rules, r)
	}
	return t, p.err
}

func portOrBlank(n uint16) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(int(n))
}

func blank(s string) bool { return s == "" || s == "NA" || s == "N/A" }

func (p *page) ipv6Ports(from, to string) router.PortRange {
	if blank(from) {
		return router.PortRange{}
	}
	if blank(to) || to == "0" {
		to = from
	}
	return router.PortRange{From: p.port(from), To: p.port(to)}
}

// parseIPv6Protocol keeps the name of others, such as ICMP, that only MitraStar's
// own pages can write.
func parseIPv6Protocol(s string) router.Protocol {
	if v, ok := ipv6Protocols[s]; ok {
		return v
	}
	return router.Protocol(s)
}

// jsArray returns the strings of an array that the page assigns to a variable.
func (p *page) jsArray(name string) []string {
	re := regexp.MustCompile(`(?s)var ` + regexp.QuoteMeta(name) + `\s*=\s*new Array\((.*?)\)`)
	var out []string
	for _, m := range quotedRe.FindAllStringSubmatch(p.find(re, name), -1) {
		out = append(out, m[1])
	}
	return out
}

// room returns how many rules the policy for IPv6 traffic from the internet
// has, or an error if it cannot take another.
func (t ipv6RuleTable) room() (int, error) {
	p := t.page
	interfaces, directions, counts, versions := p.jsArray("inf"), p.jsArray("dir"), p.jsArray("rulenum"), p.jsArray("ipver")
	max := p.atoi("maximum number of rules", p.find(maxFirewallRulesRe, "maximum number of rules"))
	if len(directions) != len(interfaces) || len(counts) != len(interfaces) || len(versions) != len(interfaces) {
		p.fail("incomplete firewall policies")
	}
	if p.err != nil {
		return 0, p.err
	}
	for i := range interfaces {
		if interfaces[i] != t.wan || directions[i] != "In" || versions[i] != "IPv6" {
			continue
		}
		n := p.atoi("number of rules", counts[i])
		if p.err == nil && n >= max {
			return 0, fmt.Errorf("the router already has %d rules for IPv6 traffic from the internet, its maximum", max)
		}
		return n, p.err
	}
	return 0, errors.New("the router's firewall has no policy for IPv6 traffic from the internet")
}

// ipv6PortEditor implements router.Editor.
type ipv6PortEditor struct{ writer }

var _ router.Impacter[router.Edit[router.IPv6Port]] = ipv6PortEditor{}

func (ipv6PortEditor) Impact(_ context.Context, e router.Edit[router.IPv6Port]) (i router.Impact, _ error) {
	if a := e.After; a != nil && a.Enabled && a.Action == router.FirewallAllow && !a.Target.IsValid() {
		i.Warning = "the rule opens the port on every device, not only on one"
	}
	return i, nil
}

// Ordered implements router.Ordered: the first rule that matches decides.
func (ipv6PortEditor) Ordered() {}

func (v ipv6PortEditor) List(ctx context.Context) ([]router.IPv6Port, error) {
	t, err := v.ipv6RuleTable(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.IPv6Port
	for _, r := range t.rules {
		out = append(out, r.IPv6Port)
	}
	return out, nil
}

func (v ipv6PortEditor) Check(ctx context.Context, e router.Edit[router.IPv6Port]) error {
	_, err := v.prepare(ctx, e)
	return err
}

func (v ipv6PortEditor) Apply(ctx context.Context, e router.Edit[router.IPv6Port]) error {
	form, err := v.prepare(ctx, e)
	if err != nil {
		return err
	}
	return v.post(ctx, "/cgi-bin/"+ipv6Page, form)
}

// prepare reads the current rules, checks e against them and returns the form
// that writes it.
func (v ipv6PortEditor) prepare(ctx context.Context, e router.Edit[router.IPv6Port]) (url.Values, error) {
	t, err := v.ipv6RuleTable(ctx)
	if err != nil {
		return nil, err
	}
	if e.Before == nil && e.After == nil {
		return nil, errEmptyEdit
	}
	if e.At != nil {
		return nil, errors.New("this router always adds IPv6 rules at the end")
	}
	at := -1
	if e.Before != nil {
		if at = slices.IndexFunc(t.rules, func(r ipv6Rule) bool { return r.IPv6Port == *e.Before }); at < 0 {
			return nil, router.ErrStale
		}
	}
	form := url.Values{"sessionKey": {""}}
	if e.After == nil {
		form.Set("submitSave", "Delete")
		form.Set("FirewallActionFlag", "1")
		form.Set("FirewallRuleFlag", "1")
		form.Set("FirewallRuleIndexFlag", strconv.Itoa(t.rules[at].index))
		form.Set("RuleIntfDir", t.rules[at].chain)
		return form, nil
	}

	a := *e.After
	if err := t.check(a, at); err != nil {
		return nil, err
	}
	for k, x := range map[string]string{
		"active":     yesOrNo(a.Enabled),
		"appName":    a.Name,
		"protocol":   keyOf(ipv6Protocols, a.Protocol),
		"dstaddr":    "",
		"startWan":   portOrBlank(a.Ports.From),
		"endWan":     portOrBlank(a.Ports.To),
		"startLan":   "",
		"endLan":     "",
		"action":     keyOf(firewallActions, a.Action),
		"ipType":     "IPv6",
		"icmptype":   "destination-unreachable",
		"rejecttype": "no-route",
		"srcPrefix":  "128",
		"dstPrefix":  "128",
	} {
		form.Set(k, x)
	}
	if a.Target.IsValid() {
		form.Set("dstaddr", a.Target.String())
	}
	if at >= 0 {
		form.Set("submitSave", "Edit")
		form.Set("FirewallRuleIndexFlag", strconv.Itoa(t.rules[at].index))
		form.Set("RuleIntfDir", t.rules[at].chain)
		form.Set("fwaction", "Permit")
		return form, nil
	}
	n, err := t.room()
	if err != nil {
		return nil, err
	}
	for k, x := range map[string]string{
		"submitSave": "Add",
		"appNameGen": "UserDefined_IPv6In",
		"fwaction":   "Drop",
		"dirName":    t.wan + "I6",
		"srcaddr":    "",
		"pvcid":      strconv.Itoa(n + 1),
		// The page always sends these two like this.
		"ruleNum": "0",
		"totNum":  "-1",
	} {
		form.Set(k, x)
	}
	return form, nil
}

// check applies the rules that the router's page enforces in JavaScript, to a
// rule that is added or that replaces the one at a position.
func (t ipv6RuleTable) check(a router.IPv6Port, at int) error {
	old := router.IPv6Port{}
	if at >= 0 {
		old = t.rules[at].IPv6Port
		if keyOf(ipv6Protocols, old.Protocol) == "" || old.Action == router.FirewallReject {
			return fmt.Errorf("rule %q has settings that the router does not show here, and would lose them: change it in the web panel", old.Name)
		}
		// Always allow turning a rule off, however odd it is.
		if off := old; !a.Enabled {
			off.Enabled = false
			if off.WithoutID() == a.WithoutID() {
				return nil
			}
		}
		off := old
		off.Enabled = a.Enabled
		if off.WithoutID() != a.WithoutID() {
			// It accepts other changes, and ignores them.
			return errors.New("this router can only turn IPv6 rules on or off: to change one, remove it and add it again")
		}
	}
	if a.Scope != old.Scope {
		return errors.New("the traffic that a rule is about cannot be changed")
	}
	if a.Name != old.Name && !ruleNameRe.MatchString(a.Name) {
		return errors.New("the name must have 1 to 31 letters, digits, spaces, dots, dashes or underscores, and start and end with a letter or digit")
	}
	if keyOf(ipv6Protocols, a.Protocol) == "" {
		return fmt.Errorf("unknown protocol %q", a.Protocol)
	}
	if a.Action != router.FirewallAllow && a.Action != router.FirewallDrop {
		return fmt.Errorf("unsupported action %q", a.Action)
	}
	if !a.Ports.Valid() {
		return errors.New("invalid port range")
	}
	if err := checkIPv6Target(a.Target); err != nil {
		return err
	}
	cwmp := t.page.port(t.page.jsVar("conReqPort"))
	if t.page.err != nil {
		return t.page.err
	}
	if a.Protocol != router.UDP && a.Ports.Contains(cwmp) {
		return fmt.Errorf("TCP port %d is reserved for the operator's remote management", cwmp)
	}
	for i, r := range t.rules {
		if i != at && r.Scope == a.Scope && r.Protocol == a.Protocol && r.Ports == a.Ports && r.Target == a.Target && r.Action == a.Action {
			return fmt.Errorf("rule %q is the same", r.Name)
		}
	}
	return nil
}

func checkIPv6Target(ip netip.Addr) error {
	switch {
	case !ip.IsValid(): // all devices
		return nil
	case !ip.Is6() || ip.Is4In6():
		return errors.New("the target must be an IPv6 address")
	case !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "":
		return fmt.Errorf("%s cannot be reached from the internet: use the public address of the device", ip)
	}
	return nil
}
