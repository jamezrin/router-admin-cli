package mitrastar

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

const (
	firewallViewPage   = "TELFirewall_IntfDirIndex.cgi"
	firewallRulesPage  = "TELFirewall_RuleTable.cgi"
	firewallRuleTarget = "TELFirewall_RuleSum.cgi"
	firewallRuleFrame  = "TELFirewall_RuleSum_frame.cgi"
	firewallRuleDialog = "TELFirewall_RuleEdit.cgi"

	// firewallViewDelay is what the router needs to show another policy.
	firewallViewDelay = 2 * time.Second
	noFirewallView    = "none"

	// The dialog is told what it is for, and says it back.
	addFirewallRule  = "0"
	editFirewallRule = "2"
)

var (
	firewallProtocols = map[string]router.Protocol{"TCP": router.TCP, "UDP": router.UDP, "TCPorUDP": router.TCPUDP, "ICMP": router.ICMP}

	// The dialog compares its fields with this text to find repeated rules, so
	// its script has the whole format.
	firewallCriteriaRe = regexp.MustCompile(`^(?:Protocol:(\S+))?(?: ?(?i:Icmp ?Type):(\S+))?(?: ?Src IP:(\S+))?(?: ?Src Mask:(\S+))?(?: ?Src Port:(\d+)(?::(\d+))?)?` +
		`(?: ?Dst IP:(\S+))?(?: ?Dst Mask:(\S+))?(?: ?Dst Port:(\d+)(?::(\d+))?)?$`)
	firewallActionRe = regexp.MustCompile(`^Action:(\w+)(?: RejectType:(\S+))?$`)

	firewallNameRe = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9 _.-]{0,38}[A-Za-z0-9_])?$`)

	ruleActionRe   = regexp.MustCompile(`ruleActionFlag = (\d+)\s*;`)
	tr069IndexRe   = regexp.MustCompile(`indexOfTr069Rule = (-?\d+)\s*;`)
	tr069PortRe    = regexp.MustCompile(`tr069ConnectionRequestPort = (\d+)\s*;`)
	sentFieldsRe   = regexp.MustCompile(`(?s)var data\s*=\s*\{(.*?)\}`)
	sentFieldRe    = regexp.MustCompile(`(\w+)\s*:\s*(\w+)\.value`)
	webPanelPorts  = []uint16{80, 443}
	errHiddenParts = errors.New("this rule has settings that the router's own dialog does not show, and would lose them")
)

// firewallView is the policy whose rules the router shows, such as "ppp0I4" for
// the IPv4 traffic that enters ppp0. There is no way to read those of another
// one. The router keeps the choice for the session's pages, and it affects
// nothing else: that is why reading may change it.
type firewallView struct {
	device
	now     string
	choices []string
}

func (d device) firewallView(ctx context.Context) (firewallView, error) {
	v := firewallView{device: d}
	return v, v.refresh(ctx)
}

func (v *firewallView) refresh(ctx context.Context) error {
	p, err := v.page(ctx, firewallViewPage)
	if err != nil {
		return err
	}
	v.now, v.choices = noFirewallView, nil
	for _, o := range p.options("RuleIntfDir_ID", nil).list {
		v.choices = append(v.choices, o.value)
		if o.selected {
			v.now = o.value
		}
	}
	return p.err
}

// show makes the router show the rules of a policy.
func (v *firewallView) show(ctx context.Context, code string) error {
	if v.now == code {
		return nil
	}
	if !slices.Contains(v.choices, code) {
		return fmt.Errorf("the router does not show the firewall rules for %s", code)
	}
	if err := v.choose(ctx, code); err != nil {
		return err
	}
	if err := wait.Sleep(ctx, firewallViewDelay); err != nil {
		return err
	}
	if err := v.refresh(ctx); err != nil {
		return err
	}
	if v.now != code {
		return fmt.Errorf("the router shows the firewall rules for %s instead of %s; is someone else using it?", v.now, code)
	}
	return nil
}

func (v *firewallView) choose(ctx context.Context, code string) error {
	err := v.post(ctx, "/cgi-bin/"+firewallRuleTarget, url.Values{
		"FirewallActionWebFlag": {"1"},
		"dirChange":             {"1"},
		"RuleIntfDir":           {code},
	})
	if errors.Is(err, router.ErrInterrupted) {
		// That is for writes, and this is not one.
		return fmt.Errorf("choosing the firewall rules to show: %v", err)
	}
	return err
}

// restore leaves the choice as it was. Failing is of no consequence.
func (v *firewallView) restore(ctx context.Context, code string) {
	if v.now != code {
		_ = v.choose(ctx, code)
	}
}

// policyCode names a policy as the router's forms do.
func policyCode(p router.FirewallPolicy) string {
	direction := "I"
	if p.Direction == "out" {
		direction = "O"
	}
	return fmt.Sprintf("%s%s%d", p.Interface, direction, p.IPVersion)
}

// rules returns those of a policy.
func (v *firewallView) rules(ctx context.Context, policy router.FirewallPolicy) ([]router.FirewallRule, error) {
	if err := v.show(ctx, policyCode(policy)); err != nil {
		return nil, err
	}
	p, err := v.page(ctx, firewallRulesPage)
	if err != nil {
		return nil, err
	}
	indexes := p.indexes("TELFirewall_Filter_Criteria_Text", "editClick", "deleteClick")
	if p.err == nil && len(indexes) != policy.Rules {
		p.fail("found %d rules for %s instead of %d", len(indexes), policyCode(policy), policy.Rules)
	}
	var out []router.FirewallRule
	for i, index := range indexes {
		id := func(field string) string { return fmt.Sprintf("FrwlRule_%s_%d", field, i+1) }
		if index != i || p.text(id("No")) != strconv.Itoa(i+1) || p.text(id("IfName")) != policy.Interface {
			p.fail("rule %d of %s cannot be recognised", i+1, policyCode(policy))
		}
		c := firewallCriteriaRe.FindStringSubmatch(p.text(id("Filter_Criteria")))
		a := firewallActionRe.FindStringSubmatch(p.text(id("Action")))
		active := p.text(id("Active"))
		if c == nil || a == nil || (active != "Yes" && active != "No") {
			p.fail("rule %d of %s cannot be read", i+1, policyCode(policy))
		}
		if p.err != nil {
			return nil, p.err
		}
		r := p.firewallRule(url.Values{
			"cusSrvName":           {p.text(id("Name"))},
			"FWRCfg_Active_H":      {active},
			"FWRCfg_Proto_H":       {c[1]},
			"icmptype":             {c[2]},
			"FWRCfg_SrcIP":         {c[3]},
			"FWRCfg_SrcSubnetMask": {c[4]},
			"FWRCfg_SrcSPort":      {c[5]},
			"FWRCfg_SrcEPort":      {c[6]},
			"FWRCfg_DestIP":        {c[7]}, "FWRCfg_DestSubnetMask": {c[8]},
			"FWRCfg_DstSPort": {c[9]}, "FWRCfg_DstEPort": {c[10]},
			"FWRCfg_Action_H": {a[1]}, "FWRCfg_RejectType": {a[2]},
		})
		r.ID = fmt.Sprintf("%s.%d", policyCode(policy), i+1)
		r.Interface, r.Direction = policy.Interface, policy.Direction
		out = append(out, r)
	}
	return out, p.err
}

// firewallRule reads a rule from the fields of the dialog. It lacks the policy.
func (p *page) firewallRule(form url.Values) router.FirewallRule {
	protocol := form.Get("FWRCfg_Proto_H")
	r := router.FirewallRule{
		Name:             clean(form.Get("cusSrvName")),
		Protocol:         cmp.Or(firewallProtocols[protocol], router.Protocol(protocol)),
		Source:           p.firewallNetwork(form.Get("FWRCfg_SrcIP"), form.Get("FWRCfg_SrcSubnetMask")),
		Destination:      p.firewallNetwork(form.Get("FWRCfg_DestIP"), form.Get("FWRCfg_DestSubnetMask")),
		SourcePorts:      p.firewallPorts(form.Get("FWRCfg_SrcSPort"), form.Get("FWRCfg_SrcEPort")),
		DestinationPorts: p.firewallPorts(form.Get("FWRCfg_DstSPort"), form.Get("FWRCfg_DstEPort")),
		Action:           p.firewallAction(form.Get("FWRCfg_Action_H")),
		Enabled:          form.Get("FWRCfg_Active_H") == "Yes",
	}
	// The dialog sends these two even if they do not apply.
	if r.Protocol == router.ICMP {
		r.ICMPType = form.Get("icmptype")
	}
	if r.Action == router.FirewallReject {
		r.RejectWith = form.Get("FWRCfg_RejectType")
	}
	return r
}

func (p *page) firewallNetwork(addr, mask string) netip.Prefix {
	if addr == "" && mask == "" {
		return netip.Prefix{}
	}
	n := prefix(addr, cmp.Or(mask, "255.255.255.255"))
	if !n.IsValid() {
		p.fail("invalid network %s/%s in rule", addr, mask)
	}
	return n
}

func (p *page) firewallPorts(from, to string) router.PortRange {
	if from == "" && to == "" {
		return router.PortRange{}
	}
	return router.PortRange{From: p.port(from), To: p.port(cmp.Or(to, from))}
}

// firewallRuleEditor implements router.Editor.
type firewallRuleEditor struct{ writer }

var _ router.Impacter[router.Edit[router.FirewallRule]] = firewallRuleEditor{}

// Ordered implements router.Ordered: the first rule that matches decides.
func (firewallRuleEditor) Ordered() {}

// List leaves out IPv6 rules, which ipv6PortEditor has: the router ignores most
// of the changes to them, and their id would not be the same in both lists.
func (f firewallRuleEditor) List(ctx context.Context) ([]router.FirewallRule, error) {
	policies, err := f.firewallPolicies(ctx)
	if err != nil {
		return nil, err
	}
	policies = slices.DeleteFunc(policies, func(p router.FirewallPolicy) bool { return p.IPVersion != 4 || p.Rules == 0 })
	if len(policies) == 0 {
		return nil, nil
	}
	view, err := f.firewallView(ctx)
	if err != nil {
		return nil, err
	}
	initial := view.now
	defer func() { view.restore(ctx, initial) }()
	var out []router.FirewallRule
	for _, p := range policies {
		rules, err := view.rules(ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, rules...)
	}
	return out, nil
}

func (f firewallRuleEditor) Check(ctx context.Context, e router.Edit[router.FirewallRule]) error {
	view, err := f.firewallView(ctx)
	if err != nil {
		return err
	}
	initial := view.now
	defer func() { view.restore(ctx, initial) }()
	_, err = f.prepare(ctx, &view, e)
	return err
}

// Apply leaves the router showing the policy that changed: it is busy, and the
// policy is about to be read again.
func (f firewallRuleEditor) Apply(ctx context.Context, e router.Edit[router.FirewallRule]) error {
	view, err := f.firewallView(ctx)
	if err != nil {
		return err
	}
	form, err := f.prepare(ctx, &view, e)
	if err != nil {
		return err
	}
	return f.post(ctx, "/cgi-bin/"+firewallRuleTarget, form)
}

// firewallRulePlan is an edit of the rules of a policy.
type firewallRulePlan struct {
	policy router.FirewallPolicy
	rules  []router.FirewallRule // before the edit
	at     int                   // of the rule in them, from 0
}

// plan reads the policy of a rule and finds the place of an edit in it.
func (f firewallRuleEditor) plan(ctx context.Context, view *firewallView, e router.Edit[router.FirewallRule]) (p firewallRulePlan, err error) {
	if e.Before == nil && e.After == nil {
		return p, errEmptyEdit
	}
	rule := cmp.Or(e.Before, e.After)
	policies, err := f.firewallPolicies(ctx)
	if err != nil {
		return p, err
	}
	first, err := router.FirewallRulePlace(policies, *rule, 1)
	if err != nil {
		if e.Before != nil {
			return p, router.ErrStale
		}
		return p, err
	}
	total := 0
	for _, x := range policies {
		if x.IPVersion == 4 {
			total += x.Rules
		}
		if rule.Of(x) {
			p.policy = x
		}
	}
	if p.rules, err = view.rules(ctx, p.policy); err != nil {
		return p, err
	}
	if e.Before != nil {
		if p.at = slices.Index(p.rules, *e.Before); p.at < 0 {
			return p, router.ErrStale
		}
		if e.At != nil {
			return p, errors.New("this router cannot move a firewall rule: remove it and add it at another position")
		}
		if e.After != nil && !e.After.Of(p.policy) {
			return p, errors.New("the direction of a rule cannot be changed: remove it and add it again")
		}
		return p, nil
	}
	if e.At != nil {
		total = *e.At
	}
	if p.at = total - first; p.at < 0 || p.at > len(p.rules) {
		return p, fmt.Errorf("the rules for %s %s go from position %d to %d of the list", p.policy.Interface, p.policy.Direction, first+1, first+len(p.rules)+1)
	}
	return p, nil
}

// prepare checks e and returns the form that writes it, which is for the policy
// that the router shows. The router seems to tell adding from editing by the
// last dialog that was opened, as the forms are equal. So the form must be sent
// before opening another one.
func (f firewallRuleEditor) prepare(ctx context.Context, view *firewallView, e router.Edit[router.FirewallRule]) (url.Values, error) {
	plan, err := f.plan(ctx, view, e)
	if err != nil {
		return nil, err
	}
	index := strconv.Itoa(plan.at)
	if e.After == nil {
		return url.Values{
			"FirewallActionFlag":    {"1"},
			"FirewallRuleIndexFlag": {index},
			"FirewallRuleFlag":      {"1"},
		}, nil
	}
	action, link := editFirewallRule, firewallRuleDialog+"?Index="+index+"&Action="+editFirewallRule+"&editflag=1"
	if e.Before == nil {
		if err := f.checkRoom(ctx, len(plan.rules)); err != nil {
			return nil, err
		}
		action, link = addFirewallRule, fmt.Sprintf("%s?Index=%s&Action=%s&RuleNum=%d", firewallRuleDialog, index, addFirewallRule, len(plan.rules))
	}
	p, err := f.page(ctx, link)
	if err != nil {
		return nil, err
	}
	form := p.firewallForm()
	if form.Get("FirewallRuleIndexFlag") != index || p.find(ruleActionRe, "purpose of the dialog") != action {
		p.fail("the dialog is for another rule")
	}
	shown := p.firewallRule(form) // the default values, to add
	if p.err != nil {
		return nil, p.err
	}
	if e.Before != nil {
		shown.ID, shown.Interface, shown.Direction = e.Before.ID, e.Before.Interface, e.Before.Direction
		if shown != *e.Before || keyOf(firewallProtocols, shown.Protocol) == "" {
			return nil, errHiddenParts
		}
	}
	return p.setFirewallRule(form, plan, e, shown)
}

func (f firewallRuleEditor) checkRoom(ctx context.Context, rules int) error {
	p, err := f.page(ctx, firewallRuleFrame)
	if err != nil {
		return err
	}
	if max := p.atoi("maxrule", p.input("maxrule")); p.err == nil && rules >= max {
		return fmt.Errorf("the router already has %d rules for that direction, its maximum", max)
	}
	return p.err
}

// firewallForm returns the fields that the script of the dialog sends, with
// their current values.
func (p *page) firewallForm() url.Values {
	form := url.Values{"FirewallRuleEditFlag": {"1"}}
	for _, m := range sentFieldRe.FindAllStringSubmatch(p.find(sentFieldsRe, "fields of the dialog"), -1) {
		form.Set(m[1], p.shownValue(m[2]))
	}
	// The script works these out when it opens or sends the dialog.
	if p.input("FirewallIPVersion") != "IPv4" {
		p.fail("the dialog is not for IPv4")
	}
	form.Set("FirewallRuleIPTypeFlag", "0")
	form.Set("FWRCfg_ServiceSelectFlag", "0") // a custom service, the only one it offers
	form.Set("FWRCfg_Active_H", yesOrNo(p.checkbox("FWRCfg_Active")))
	form.Set("FWRCfg_Proto_H", p.shownValue("FWRCfg_Proto1"))
	action := p.shownValue("FWRCfg_Action")
	form.Set("FWRCfg_Action_H", map[string]string{"0": "Permit", "1": "Drop", "2": "Reject"}[action])
	for _, name := range []string{"FirewallRuleIndexFlag", "cusSrvName", "icmptype", "FWRCfg_RejectType", "FWRCfg_SrcIP", "FWRCfg_SrcSubnetMask",
		"FWRCfg_DestIP", "FWRCfg_DestSubnetMask", "FWRCfg_SrcSPort", "FWRCfg_SrcEPort", "FWRCfg_DstSPort", "FWRCfg_DstEPort"} {
		if !form.Has(name) {
			p.fail("the dialog does not send %s", name)
		}
	}
	return form
}

// shownValue returns the value of a field, or the last option selected in a
// list, which is the first one by default.
func (p *page) shownValue(name string) string {
	list := p.doc.Find(`select[name="` + name + `"] option`)
	if list.Length() == 0 {
		return p.input(name)
	}
	if s := list.Filter("[selected]"); s.Length() > 0 {
		return s.Last().AttrOr("value", "")
	}
	return list.First().AttrOr("value", "")
}

// setFirewallRule checks a rule and puts in the form what differs from the one
// that the dialog shows.
func (p *page) setFirewallRule(form url.Values, plan firewallRulePlan, e router.Edit[router.FirewallRule], shown router.FirewallRule) (url.Values, error) {
	a := *e.After
	if a.Name != shown.Name && !firewallNameRe.MatchString(a.Name) || a.Name == "" {
		return nil, errors.New("the name must have 1 to 40 letters, digits, spaces, dots, dashes or underscores, and start and end with a letter, digit or underscore")
	}
	for i, r := range plan.rules {
		if (e.Before == nil || i != plan.at) && firewallEffect(r) == firewallEffect(a) {
			return nil, fmt.Errorf("rule %q is the same", r.Name)
		}
	}
	form.Set("cusSrvName", a.Name)
	form.Set("FWRCfg_Active_H", yesOrNo(a.Enabled))

	if a.Protocol != shown.Protocol {
		key := keyOf(firewallProtocols, a.Protocol)
		if key == "" {
			return nil, fmt.Errorf("unsupported protocol %q", a.Protocol)
		}
		form.Set("FWRCfg_Proto_H", key)
	}
	if a.Protocol != router.ICMP && a.ICMPType != "" {
		return nil, errors.New("only rules for ICMP have an ICMP type")
	}
	if a.ICMPType != shown.ICMPType {
		if a.ICMPType != "" {
			if err := p.checkChoice("icmptype", "ICMP type", a.ICMPType); err != nil {
				return nil, err
			}
		}
		form.Set("icmptype", a.ICMPType)
	} else if a.Protocol == router.ICMP && a.ICMPType == "" {
		return nil, errors.New("choose the ICMP type, or any")
	}

	for _, x := range []struct {
		noun, addr, mask string
		old, new         netip.Prefix
	}{
		{"source", "FWRCfg_SrcIP", "FWRCfg_SrcSubnetMask", shown.Source, a.Source},
		{"destination", "FWRCfg_DestIP", "FWRCfg_DestSubnetMask", shown.Destination, a.Destination},
	} {
		if x.old == x.new {
			continue
		}
		addr, mask := "", ""
		if x.new != (netip.Prefix{}) {
			if err := checkFirewallNetwork(x.new); err != nil {
				return nil, fmt.Errorf("%s: %w", x.noun, err)
			}
			addr, mask = x.new.Addr().String(), router.Netmask(x.new.Bits()).String()
		}
		form.Set(x.addr, addr)
		form.Set(x.mask, mask)
	}

	for _, x := range []struct {
		noun, from, to string
		old, new       router.PortRange
	}{
		{"source", "FWRCfg_SrcSPort", "FWRCfg_SrcEPort", shown.SourcePorts, a.SourcePorts},
		{"destination", "FWRCfg_DstSPort", "FWRCfg_DstEPort", shown.DestinationPorts, a.DestinationPorts},
	} {
		if x.new != (router.PortRange{}) {
			if !x.new.Valid() {
				return nil, fmt.Errorf("invalid %s ports", x.noun)
			}
			if a.Protocol == router.ICMP {
				return nil, errors.New("ICMP has no ports")
			}
		}
		if x.old == x.new {
			continue
		}
		form.Set(x.from, portOrBlank(x.new.From))
		form.Set(x.to, "")
		if x.new.From != x.new.To {
			form.Set(x.to, portOrBlank(x.new.To))
		}
	}
	// The router keeps this port for its first rule about it.
	port, first := p.find(tr069PortRe, "management port"), p.atoi("management rule", p.find(tr069IndexRe, "management rule"))
	if first >= 0 && (port == form.Get("FWRCfg_DstSPort") || port == form.Get("FWRCfg_DstEPort")) && (e.Before == nil || first != plan.at) {
		return nil, fmt.Errorf("port %s is for the operator's remote management, and already has a rule", port)
	}

	if a.Action != shown.Action {
		key := keyOf(firewallActions, a.Action)
		if key == "" {
			return nil, fmt.Errorf("unsupported action %q", a.Action)
		}
		form.Set("FWRCfg_Action_H", key)
	}
	if a.Action == router.FirewallReject {
		if err := p.checkChoice("FWRCfg_RejectType", "answer to rejected traffic", a.RejectWith); err != nil {
			return nil, err
		}
		if a.RejectWith == "tcp-reset" && (a.Protocol == router.UDP || a.Protocol == router.ICMP) {
			return nil, errors.New("only TCP can be rejected with tcp-reset")
		}
		form.Set("FWRCfg_RejectType", a.RejectWith)
	} else if a.RejectWith != "" {
		return nil, errors.New("only rules that reject have an answer")
	} else if form.Get("FWRCfg_RejectType") == "tcp-reset" {
		// The dialog refuses it with some protocols, even if it does not apply.
		form.Set("FWRCfg_RejectType", p.doc.Find(`select[name="FWRCfg_RejectType"] option`).AttrOr("value", ""))
	}
	return form, p.err
}

// firewallEffect is what the router compares to find repeated rules.
func firewallEffect(r router.FirewallRule) router.FirewallRule {
	r.ID, r.Name = "", ""
	return r
}

// checkChoice refuses values that a list does not offer.
func (p *page) checkChoice(name, noun, value string) error {
	var choices []string
	p.doc.Find(`select[name="` + name + `"] option`).Each(func(_ int, s *goquery.Selection) {
		choices = append(choices, s.AttrOr("value", ""))
	})
	if value == "" || !slices.Contains(choices, value) {
		return fmt.Errorf("the %s must be one of %s", noun, strings.Join(choices, ", "))
	}
	return nil
}

// checkFirewallNetwork applies the rules of the dialog. It takes addresses with
// a mask, which may be those of a device.
func checkFirewallNetwork(n netip.Prefix) error {
	if !n.IsValid() || !n.Addr().Is4() {
		return errors.New("it must be an IPv4 address or network")
	}
	b := n.Addr().As4()
	if b[0] == 0 || b[0] == 127 || b[0] > 223 || b[3] == 255 || (b[3] == 0 && n.IsSingleIP()) {
		return fmt.Errorf("the router does not accept %s", n)
	}
	return nil
}

func (f firewallRuleEditor) Impact(ctx context.Context, e router.Edit[router.FirewallRule]) (i router.Impact, _ error) {
	if e.Before != nil && e.After != nil && firewallEffect(*e.Before) == firewallEffect(*e.After) {
		return i, nil // a new name
	}
	b, a := e.Before, e.After
	rule := cmp.Or(b, a)
	if (b == nil || !b.Enabled) && (a == nil || !a.Enabled) {
		return i, nil
	}
	if rule.Interface == lanInterface {
		// What leaves towards the network includes the answers of the panel.
		blocked, err := a != nil && a.Enabled && a.Action != router.FirewallAllow, error(nil)
		if rule.Direction == "in" {
			blocked, err = f.blocksPanel(ctx, e)
		}
		if blocked {
			i = router.Impact{Warning: "the firewall may block this tool and the web panel of the router", Lockout: true}
		}
		return i, err
	}
	if rule.Direction != "in" {
		return i, nil
	}
	var warnings []string
	if b != nil && b.Enabled && b.Action == router.FirewallAllow {
		warnings = append(warnings, fmt.Sprintf("the operator may need rule %q to manage the router, to help you or to update it", b.Name))
	}
	if a != nil && a.Enabled {
		if a.Action != router.FirewallAllow {
			warnings = append(warnings, "traffic that the rule blocks does not reach the rules after it, which may be those that the operator uses to manage the router")
		} else if !a.Source.IsValid() {
			warnings = append(warnings, "the rule lets in anyone on the internet")
		}
	}
	i.Warning = strings.Join(warnings, ". Also, ")
	return i, nil
}

// blocksPanel reports whether, after an edit, the firewall may keep some device
// of the local network out of the web panel.
func (f firewallRuleEditor) blocksPanel(ctx context.Context, e router.Edit[router.FirewallRule]) (bool, error) {
	lan, err := lanSettings{f.writer}.Get(ctx)
	if err != nil {
		return false, err
	}
	network := prefix(lan.IP.String(), lan.Netmask.String())
	view, err := f.firewallView(ctx)
	if err != nil {
		return false, err
	}
	initial := view.now
	defer func() { view.restore(ctx, initial) }()
	plan, err := f.plan(ctx, &view, e)
	if err != nil {
		return false, err
	}
	rules := plan.rules
	if e.Before != nil {
		rules = slices.Delete(rules, plan.at, plan.at+1)
	}
	if e.After != nil {
		rules = slices.Insert(rules, plan.at, *e.After)
	}
	return slices.ContainsFunc(webPanelPorts, func(port uint16) bool {
		return blocksPort(rules, plan.policy, network, port)
	}), nil
}

// blocksPort reports whether rules may block connections from some address of
// the local network to a TCP port of the router, whose address is that of the
// network.
func blocksPort(rules []router.FirewallRule, policy router.FirewallPolicy, network netip.Prefix, port uint16) bool {
	for _, r := range rules {
		if !r.Enabled || r.Protocol == router.UDP || r.Protocol == router.ICMP ||
			(r.DestinationPorts != (router.PortRange{}) && !r.DestinationPorts.Contains(port)) ||
			(r.Destination.IsValid() && !r.Destination.Contains(network.Addr())) ||
			(r.Source.IsValid() && !r.Source.Overlaps(network)) {
			continue
		}
		if r.Action != router.FirewallAllow {
			return true
		}
		everyone := !r.Source.IsValid() || r.Source.Bits() <= network.Bits()
		if everyone && r.SourcePorts == (router.PortRange{}) {
			return false
		}
	}
	return policy.Action != router.FirewallAllow
}
