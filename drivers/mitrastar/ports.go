package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	forwardsPage = "applications.cgi"
	freeSlot     = "N/A"
)

var (
	slotNamesRe = regexp.MustCompile(`(?s)ServiceNameArr\s*=\s*new Array\((.*?)\);`)
	quotedRe    = regexp.MustCompile(`'([^']*)'`)
	// The page joins rules with "|" and "&" inside a JavaScript string and does
	// not escape them, so other characters could corrupt the whole table.
	ruleNameRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9 _.-]{0,29}[A-Za-z0-9])?$`)
)

var errEmptyEdit = errors.New("empty edit")

// rule is a port forward and its position in the router's table.
type rule struct {
	router.PortForward
	slot   int
	locked bool
}

// ruleTable is the state needed to read and check port rules.
type ruleTable struct {
	rules []rule
	// slots is the size of the table. Entries from this index on are created by
	// devices through UPnP.
	slots int
	page  *page
}

// ruleTable uses the operator's page because the native table omits the
// protocol. The native page has no other field: its list of WAN connections only
// offers the default one, and neither reading nor adding rules submits a choice.
//
// Rules are "slot|name|protocol|ip|wan from|wan to|lan from|lan
// to|active", joined with "&".
func (d device) ruleTable(ctx context.Context) (ruleTable, error) {
	p, err := d.page(ctx, forwardsPage)
	if err != nil {
		return ruleTable{}, err
	}
	t := ruleTable{page: p, slots: d.profile.maxForwards}
	for _, row := range strings.Split(p.jsVar("parsePortMapping"), "&") {
		if row == "" {
			continue
		}
		f := strings.Split(row, "|")
		if len(f) != 9 {
			p.fail("port rule has %d fields instead of 9", len(f))
			break
		}
		slot := p.atoi("port rule index", f[0])
		t.rules = append(t.rules, rule{
			PortForward: router.PortForward{
				ID:       f[0],
				Name:     f[1],
				Protocol: parseProtocol(f[2]),
				Target:   p.addr("port rule target", f[3]),
				External: router.PortRange{From: p.port(f[4]), To: p.port(f[5])},
				Internal: router.PortRange{From: p.port(f[6]), To: p.port(f[7])},
				Enabled:  f[8] == "Yes" || f[8] == "Lock",
				UPnP:     slot >= t.slots,
			},
			slot:   slot,
			locked: f[8] == "Lock",
		})
	}
	return t, p.err
}

func (d device) forwards(ctx context.Context) ([]router.PortForward, error) {
	t, err := d.ruleTable(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.PortForward
	for _, r := range t.rules {
		out = append(out, r.PortForward)
	}
	return out, nil
}

// parseProtocol treats anything unknown as both, as the router's page does.
func parseProtocol(s string) router.Protocol {
	switch s {
	case "TCP":
		return router.TCP
	case "UDP":
		return router.UDP
	}
	return router.TCPUDP
}

func formatProtocol(p router.Protocol) string {
	if p == router.TCPUDP {
		return "TCP/UDP"
	}
	return string(p)
}

// forwardEditor implements router.Editor.
type forwardEditor struct{ writer }

func (f forwardEditor) Limits(context.Context) (any, error) {
	return router.ListLimits{MaxItems: f.profile.maxForwards}, nil
}

func (f forwardEditor) List(ctx context.Context) ([]router.PortForward, error) {
	return f.forwards(ctx)
}

func (f forwardEditor) Check(ctx context.Context, e router.Edit[router.PortForward]) error {
	_, err := f.prepare(ctx, e)
	return err
}

func (f forwardEditor) Apply(ctx context.Context, e router.Edit[router.PortForward]) error {
	form, err := f.prepare(ctx, e)
	if err != nil {
		return err
	}
	return f.post(ctx, "/cgi-bin/"+forwardsPage, form)
}

// prepare reads the current rules, checks e against them and returns the form
// that writes it.
func (f forwardEditor) prepare(ctx context.Context, e router.Edit[router.PortForward]) (url.Values, error) {
	t, err := f.ruleTable(ctx)
	if err != nil {
		return nil, err
	}
	if e.Before == nil && e.After == nil {
		return nil, errEmptyEdit
	}

	slot := -1
	if e.Before != nil {
		for _, r := range t.rules {
			if r.PortForward != *e.Before {
				continue
			}
			if r.locked || r.UPnP {
				return nil, fmt.Errorf("rule %q is managed by the router or by UPnP", r.Name)
			}
			slot = r.slot
		}
		if slot < 0 {
			return nil, router.ErrStale
		}
	}
	form := url.Values{"sessionKey": {""}, "reloadFlag": {"1"}, "submitValue": {"1"}}
	if e.After == nil {
		form.Set("actionFlag", "3")
		form.Set("delnum", strconv.Itoa(slot))
		return form, nil
	}

	if err := t.check(e, slot); err != nil {
		return nil, err
	}
	if slot < 0 {
		if slot, err = t.freeSlot(); err != nil {
			return nil, err
		}
	}
	// Writing to a used slot replaces its rule.
	a := e.After
	active := "No"
	if a.Enabled {
		active = "Yes"
	}
	for k, v := range map[string]string{
		"actionFlag":        "1",
		"ruleindex":         strconv.Itoa(slot),
		"PortRule_Active":   active,
		"appName":           a.Name,
		"PortRule_Protocol": formatProtocol(a.Protocol),
		"Addr":              a.Target.String(),
		"start_port":        strconv.Itoa(int(a.External.From)),
		"end_port":          strconv.Itoa(int(a.External.To)),
		"oStart":            strconv.Itoa(int(a.Internal.From)),
		"oEnd":              strconv.Itoa(int(a.Internal.To)),
	} {
		form.Set(k, v)
	}
	return form, nil
}

// freeSlot finds an empty slot the way the router's page does.
func (t ruleTable) freeSlot() (int, error) {
	names := quotedRe.FindAllStringSubmatch(t.page.find(slotNamesRe, "rule slots"), -1)
	if len(names) != t.slots {
		t.page.fail("found %d rule slots instead of %d", len(names), t.slots)
	}
	if t.page.err != nil {
		return 0, t.page.err
	}
	used := map[int]bool{}
	for _, r := range t.rules {
		used[r.slot] = true
	}
	for i, n := range names {
		if n[1] == freeSlot && !used[i] {
			return i, nil
		}
	}
	return 0, fmt.Errorf("the router already has %d port rules, its maximum", t.slots)
}

// check applies the rules that the router's page enforces in JavaScript. The
// router may not enforce them itself.
func (t ruleTable) check(e router.Edit[router.PortForward], slot int) error {
	a := *e.After
	if e.Before != nil {
		// Always allow turning a rule off, however odd it is.
		if off := *e.Before; !a.Enabled {
			off.Enabled = false
			if off.WithoutID() == a.WithoutID() {
				return nil
			}
		}
	}
	if (e.Before == nil || e.Before.Name != a.Name) && !ruleNameRe.MatchString(a.Name) {
		return errors.New("the name must have 1 to 31 letters, digits, spaces, dots, dashes or underscores, and start and end with a letter or digit")
	}
	if a.Restriction != "" {
		return errors.New("this router cannot restrict a rule")
	}
	switch a.Protocol {
	case router.TCP, router.UDP, router.TCPUDP:
	default:
		return fmt.Errorf("unknown protocol %q", a.Protocol)
	}
	if !a.External.Valid() || !a.Internal.Valid() {
		return errors.New("invalid port range")
	}
	if a.External.Len() != a.Internal.Len() {
		return errors.New("the external and internal ranges must have the same size")
	}
	gateway := t.page.addr("gatewayIP", t.page.jsVar("gatewayIP"))
	cwmp := t.page.port(t.page.jsVar("conReqPort"))
	if t.page.err != nil {
		return t.page.err
	}
	if err := checkTarget(a.Target, gateway); err != nil {
		return err
	}
	if a.Protocol != router.UDP && (a.External.Contains(cwmp) || a.Internal.Contains(cwmp)) {
		return fmt.Errorf("TCP port %d is reserved for the operator's remote management", cwmp)
	}
	for _, r := range t.rules {
		if r.slot == slot || !r.Protocol.Overlaps(a.Protocol) {
			continue
		}
		if r.External.Overlaps(a.External) {
			return fmt.Errorf("external port %s is already used by rule %q", r.External, r.Name)
		}
		if r.Target == a.Target && r.Internal.Overlaps(a.Internal) {
			return fmt.Errorf("port %s of %s is already used by rule %q", r.Internal, r.Target, r.Name)
		}
	}
	return nil
}

func checkTarget(ip, gateway netip.Addr) error {
	if !ip.Is4() {
		return errors.New("the target must be an IPv4 address")
	}
	b := ip.As4()
	switch {
	case ip == gateway:
		return errors.New("the target cannot be the router itself")
	case b[0] == 0, b[0] == 127, b[0] > 223, b[3] == 0, b[3] == 255:
		return fmt.Errorf("%s is not a valid target", ip)
	}
	return nil
}
