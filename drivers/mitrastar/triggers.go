package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	triggersPage     = "portTriggering.cgi"
	triggerListPage  = "port_Triggering_list.cgi"
	triggerAddDialog = "portTriggering_add.cgi"
	triggerSlots     = 12
	maxTriggerName   = 20
	// The page asks for less than 1000 trigger ports in all rules together and
	// less than 1000 open ports in each, counting those for TCP and UDP twice.
	maxTriggerPorts = 999
)

var (
	triggerNamesRe = regexp.MustCompile(`(?s)ptArr\s*=\s*new Array\((.*?)\);`)
	doubleQuotedRe = regexp.MustCompile(`"([^"]*)"`)
)

// triggers reads the native table, the only one there is. Its cells are: number,
// active, name, trigger from, trigger to, trigger protocol, open from, open to,
// open protocol and buttons.
func (d device) triggers(ctx context.Context) ([]router.PortTrigger, error) {
	p, err := d.page(ctx, triggerListPage)
	if err != nil {
		return nil, err
	}
	if !p.has("PT_Service_Name_Text") {
		p.fail("port trigger table not found")
	}
	var out []router.PortTrigger
	for _, r := range p.tableRows(p.doc.Selection, 10) {
		out = append(out, router.PortTrigger{
			ID:              r.id,
			Name:            r.text(2),
			Trigger:         router.PortRange{From: p.port(r.text(3)), To: p.port(r.text(4))},
			TriggerProtocol: p.triggerProtocol(r.text(5)),
			Open:            router.PortRange{From: p.port(r.text(6)), To: p.port(r.text(7))},
			OpenProtocol:    p.triggerProtocol(r.text(8)),
			Enabled:         p.activeIcon(r.cells.Eq(1)),
		})
	}
	return out, p.err
}

func (p *page) triggerProtocol(s string) router.Protocol {
	switch s {
	case "TCP":
		return router.TCP
	case "UDP":
		return router.UDP
	case "ALL", "TCP/UDP":
		return router.TCPUDP
	}
	p.fail("unknown protocol %q", s)
	return ""
}

func formatTriggerProtocol(p router.Protocol) string {
	if p == router.TCPUDP {
		return "ALL"
	}
	return string(p)
}

// triggerEditor implements router.Editor.
type triggerEditor struct{ writer }

func (t triggerEditor) Limits(context.Context) (any, error) {
	return router.ListLimits{MaxItems: triggerSlots}, nil
}

func (t triggerEditor) List(ctx context.Context) ([]router.PortTrigger, error) {
	return t.triggers(ctx)
}

func (t triggerEditor) Check(ctx context.Context, e router.Edit[router.PortTrigger]) error {
	_, err := t.prepare(ctx, e)
	return err
}

func (t triggerEditor) Apply(ctx context.Context, e router.Edit[router.PortTrigger]) error {
	form, err := t.prepare(ctx, e)
	if err != nil {
		return err
	}
	return t.post(ctx, "/cgi-bin/"+triggersPage, form)
}

// prepare reads the current rules, checks e against them and returns the form
// that writes it.
func (t triggerEditor) prepare(ctx context.Context, e router.Edit[router.PortTrigger]) (url.Values, error) {
	rules, err := t.triggers(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkCurrent(rules, e); err != nil {
		return nil, err
	}
	if e.After == nil {
		return t.removal(ctx, e.Before.ID)
	}

	p, err := t.page(ctx, triggerAddDialog)
	if err != nil {
		return nil, err
	}
	if err := checkTrigger(p, rules, e); err != nil {
		return nil, err
	}
	// Writing to a used slot replaces its rule.
	var slot string
	if e.Before != nil {
		slot = e.Before.ID
	} else if slot, err = freeTriggerSlot(p, rules); err != nil {
		return nil, err
	}
	a := e.After
	active := "No"
	if a.Enabled {
		active = "Yes"
	}
	return url.Values{
		"reloadFlag":       {"1"},
		"editFlag":         {"1"},
		"editnum":          {slot},
		"PT_Active":        {active},
		"ServiceName":      {a.Name},
		"TriggerStartPort": {strconv.Itoa(int(a.Trigger.From))},
		"TriggerEndPort":   {strconv.Itoa(int(a.Trigger.To))},
		"TriggerProtocol":  {formatTriggerProtocol(a.TriggerProtocol)},
		"OpenStartPort":    {strconv.Itoa(int(a.Open.From))},
		"OpenEndPort":      {strconv.Itoa(int(a.Open.To))},
		"OpenProtocol":     {formatTriggerProtocol(a.OpenProtocol)},
	}, nil
}

// removal returns the form that removes the rule in a slot. It names the WAN
// connection shown, although the page only supports the default one.
func (t triggerEditor) removal(ctx context.Context, slot string) (url.Values, error) {
	p, err := t.page(ctx, triggersPage)
	if err != nil {
		return nil, err
	}
	wan, ok := p.byID("pt_pvc").Find("option[selected]").Attr("value")
	if !ok {
		p.fail("WAN connection not found")
	}
	return url.Values{"reloadFlag": {"1"}, "delFlag": {"1"}, "delnum": {slot}, "pt_pvc": {wan}}, p.err
}

// checkCurrent returns an error if e is empty or its Before is not in items.
func checkCurrent[T comparable](items []T, e router.Edit[T]) error {
	if e.Before == nil && e.After == nil {
		return errEmptyEdit
	}
	if e.Before == nil {
		return nil
	}
	for _, x := range items {
		if x == *e.Before {
			return nil
		}
	}
	return router.ErrStale
}

// freeTriggerSlot finds an empty slot the way the router's page does.
func freeTriggerSlot(p *page, rules []router.PortTrigger) (string, error) {
	names := doubleQuotedRe.FindAllStringSubmatch(p.find(triggerNamesRe, "rule slots"), -1)
	if len(names) != triggerSlots {
		p.fail("found %d rule slots instead of %d", len(names), triggerSlots)
	}
	if p.err != nil {
		return "", p.err
	}
	used := map[string]bool{}
	for _, r := range rules {
		used[r.ID] = true
	}
	for i, n := range names {
		if id := strconv.Itoa(i); (n[1] == "" || n[1] == freeSlot) && !used[id] {
			return id, nil
		}
	}
	return "", fmt.Errorf("the router already has %d port triggers, its maximum", triggerSlots)
}

// checkTrigger applies the rules that the router's page enforces in JavaScript
// or states in its notes. The router may not enforce them itself.
func checkTrigger(p *page, rules []router.PortTrigger, e router.Edit[router.PortTrigger]) error {
	a := *e.After
	if e.Before != nil && !a.Enabled {
		// Always allow turning a rule off, however odd it is.
		off := *e.Before
		off.Enabled = false
		if off.WithoutID() == a.WithoutID() {
			return nil
		}
	}
	if (e.Before == nil || e.Before.Name != a.Name) && (!ruleNameRe.MatchString(a.Name) || len(a.Name) > maxTriggerName) {
		return fmt.Errorf("the name must have 1 to %d letters, digits, spaces, dots, dashes or underscores, and start and end with a letter or digit", maxTriggerName)
	}
	for _, x := range []router.Protocol{a.TriggerProtocol, a.OpenProtocol} {
		if x != router.TCP && x != router.UDP && x != router.TCPUDP {
			return fmt.Errorf("unknown protocol %q", x)
		}
	}
	if !a.Trigger.Valid() || !a.Open.Valid() {
		return errors.New("invalid port range")
	}
	cwmp := p.port(p.jsVar("conReqPort"))
	if p.err != nil {
		return p.err
	}
	if a.TriggerProtocol != router.UDP && a.Trigger.Contains(cwmp) || a.OpenProtocol != router.UDP && a.Open.Contains(cwmp) {
		return fmt.Errorf("TCP port %d is reserved for the operator's remote management", cwmp)
	}
	if countPorts(a.Open, a.OpenProtocol) > maxTriggerPorts {
		return fmt.Errorf("a rule can open at most %d ports, counting those for both protocols twice", maxTriggerPorts)
	}
	total := countPorts(a.Trigger, a.TriggerProtocol)
	for _, r := range rules {
		if e.Before != nil && r.ID == e.Before.ID {
			continue
		}
		// The page does not look at the protocols here.
		if r.Trigger.Overlaps(a.Trigger) {
			return fmt.Errorf("trigger port %s is already used by rule %q", r.Trigger, r.Name)
		}
		total += countPorts(r.Trigger, r.TriggerProtocol)
	}
	if total > maxTriggerPorts {
		return fmt.Errorf("all rules together can have at most %d trigger ports, counting those for both protocols twice", maxTriggerPorts)
	}
	return nil
}

func countPorts(r router.PortRange, p router.Protocol) int {
	if p == router.TCPUDP {
		return 2 * r.Len()
	}
	return r.Len()
}
