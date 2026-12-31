package openwrt

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

var (
	errEmptyEdit = errors.New("empty edit")
	allPorts     = router.PortRange{From: 1, To: 65535}
	// The name ends up in the rules of the firewall, where a quote would break
	// all of them.
	ruleNameRe = regexp.MustCompile(`^[A-Za-z0-9 ._()/:+-]{1,64}$`)
	// restrictions are the options that make a rule match less traffic.
	restrictions = []string{
		"family", "src_ip", "src_mac", "src_port", "src_dip", "ipset", "helper", "mark", "limit",
		"start_date", "stop_date", "start_time", "stop_time", "utc_time", "weekdays", "monthdays", "extra",
	}
)

// rule is a port forward and its section. Its source zone is part of the
// restriction unless it is the usual one.
type rule struct {
	router.PortForward
	section section
}

// rules reads the port forwards, which are the redirects of the firewall that
// change the destination.
func (d device) rules(ctx context.Context, n network) ([]rule, error) {
	sections, err := d.sections(ctx, "firewall", "redirect")
	if err != nil {
		return nil, err
	}
	var out []rule
	for _, s := range sections {
		if target := s.get("target"); target != "" && !strings.EqualFold(target, "DNAT") || s.get("src") == "" {
			continue
		}
		f, err := parseRule(s, n)
		if err != nil {
			return nil, fmt.Errorf("port rule %s: %w", s.name, err)
		}
		out = append(out, rule{f, s})
	}
	return out, nil
}

func parseRule(s section, n network) (f router.PortForward, err error) {
	f = router.PortForward{ID: s.name, Name: s.get("name"), Protocol: parseProtocol(s.options["proto"]), Enabled: s.on("enabled", true)}
	if v := s.get("dest_ip"); v != "" {
		if f.Target, err = parseHost(v); err != nil {
			return f, err
		}
	}
	var fallback router.PortRange // protocols such as GRE have no ports
	if f.Protocol.Overlaps(router.TCP) || f.Protocol.Overlaps(router.UDP) {
		fallback = allPorts
	}
	if f.External, err = parsePorts(s.get("src_dport"), fallback); err != nil {
		return f, err
	}
	if f.Internal, err = parsePorts(s.get("dest_port"), f.External); err != nil {
		return f, err
	}
	f.Restriction = restrictionOf(s, n)
	return f, nil
}

// restrictionOf lists the options that limit a rule and cannot be told in any
// other field.
func restrictionOf(s section, n network) string {
	var out []string
	if z, ok := n.wanZone(); !ok || s.get("src") != z.name {
		out = append(out, "only from zone "+s.get("src"))
	}
	for _, o := range restrictions {
		if v := s.get(o); v != "" {
			out = append(out, o+" "+v)
		}
	}
	return strings.Join(out, ", ")
}

// parseProtocol gives names other than TCP and UDP in upper case.
func parseProtocol(t text) router.Protocol {
	names := t.words()
	for i, n := range names {
		switch n = strings.ToUpper(n); n {
		case "6":
			n = "TCP"
		case "17":
			n = "UDP"
		case "TCPUDP":
			n = string(router.TCPUDP)
		default:
			names[i] = n
			continue
		}
		names[i] = n
	}
	slices.Sort(names)
	if len(names) == 0 {
		return router.TCPUDP
	}
	return router.Protocol(strings.Join(slices.Compact(names), "+"))
}

func formatProtocol(p router.Protocol) []string {
	return strings.Split(strings.ToLower(string(p)), "+")
}

// parseHost reads the address of one device.
func parseHost(s string) (netip.Addr, error) {
	if p, err := netip.ParsePrefix(s); err == nil && p.IsSingleIP() {
		return p.Addr(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return a, fmt.Errorf("%q is not an address", s)
	}
	return a, nil
}

func parsePorts(s string, fallback router.PortRange) (router.PortRange, error) {
	if s == "" {
		return fallback, nil
	}
	from, to, ranged := strings.Cut(strings.Replace(s, ":", "-", 1), "-")
	if !ranged {
		to = from
	}
	a, err1 := strconv.ParseUint(from, 10, 16)
	b, err2 := strconv.ParseUint(to, 10, 16)
	r := router.PortRange{From: uint16(a), To: uint16(b)}
	if err1 != nil || err2 != nil || !r.Valid() {
		return r, fmt.Errorf("%q is not a port or range", s)
	}
	return r, nil
}

// forwardEditor implements router.Editor.
type forwardEditor struct {
	editor[router.PortForward]
}

var _ router.Impacter[router.Edit[router.PortForward]] = forwardEditor{}

func (f forwardEditor) List(ctx context.Context) ([]router.PortForward, error) {
	n, err := f.network(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := f.rules(ctx, n)
	var out []router.PortForward
	for _, r := range rules {
		out = append(out, r.PortForward)
	}
	return out, err
}

func (f forwardEditor) Check(ctx context.Context, e router.Edit[router.PortForward]) error {
	_, err := f.prepare(ctx, e)
	return err
}

func (f forwardEditor) Apply(ctx context.Context, e router.Edit[router.PortForward]) error {
	c, err := f.prepare(ctx, e)
	if err != nil {
		return err
	}
	return f.commit(ctx, c)
}

// prepare checks e against the current rules and returns the change that makes
// it. Only the options that differ are written.
func (f forwardEditor) prepare(ctx context.Context, e router.Edit[router.PortForward]) (change, error) {
	if e.Before == nil && e.After == nil {
		return change{}, errEmptyEdit
	}
	n, err := f.network(ctx)
	if err != nil {
		return change{}, err
	}
	rules, err := f.rules(ctx, n)
	if err != nil {
		return change{}, err
	}
	var old rule
	if e.Before != nil {
		i := slices.IndexFunc(rules, func(r rule) bool { return r.PortForward == *e.Before })
		if i < 0 {
			return change{}, router.ErrStale
		}
		old = rules[i]
		rules = slices.Delete(rules, i, i+1)
	}
	if e.After == nil {
		return deleteSection("firewall", old.section.name), nil
	}
	values, err := ruleOptions(old, *e.After, n)
	if err != nil {
		return change{}, err
	}
	if err := checkConflict(rules, old.PortForward, *e.After); err != nil {
		return change{}, err
	}
	if e.Before == nil {
		return addSection("firewall", "redirect", values), nil
	}
	return setOptions("firewall", old.section.name, values), nil
}

// ruleOptions checks the fields of a that differ from old, which is empty for a
// new rule, and returns the options that change them.
func ruleOptions(old rule, a router.PortForward, n network) (map[string]any, error) {
	v := map[string]any{}
	if old.ID == "" {
		z, ok := n.wanZone()
		if !ok {
			return nil, errors.New("the firewall has no zone for the internet")
		}
		v["target"], v["src"] = "DNAT", z.name
		old.Enabled = true // the default
	}
	if a.Restriction != old.Restriction {
		return nil, errors.New("the restriction of a rule cannot be changed")
	}
	if a.Name != old.Name || old.ID == "" {
		if !ruleNameRe.MatchString(a.Name) {
			return nil, errors.New("the name must have 1 to 64 letters, digits, spaces or any of . _ ( ) / : + -")
		}
		v["name"] = a.Name
	}
	if a.Protocol != old.Protocol {
		switch a.Protocol {
		case router.TCP, router.UDP, router.TCPUDP:
			v["proto"] = formatProtocol(a.Protocol)
		default:
			return nil, fmt.Errorf("unknown protocol %q", a.Protocol)
		}
	}
	if a.Target != old.Target {
		zone, err := checkTarget(a.Target, n)
		if err != nil {
			return nil, err
		}
		v["dest_ip"], v["dest"] = a.Target.String(), zone
	}
	if a.External != old.External || a.Internal != old.Internal {
		switch {
		case !a.External.Valid() || !a.Internal.Valid():
			return nil, errors.New("invalid port range")
		case a.External != a.Internal && a.Internal.Len() > 1:
			// The firewall would pick any port of the internal range.
			return nil, errors.New("OpenWrt cannot move a range of ports to a different one; use the same range, or one rule per port")
		}
	}
	if a.External != old.External {
		v["src_dport"] = a.External.String()
	}
	// Without the option, the internal ports are the same as the external ones.
	if old.section.get("dest_port") == "" && a.Internal != a.External || old.section.get("dest_port") != "" && a.Internal != old.Internal {
		v["dest_port"] = a.Internal.String()
	}
	if a.Enabled != old.Enabled {
		v["enabled"] = formatBool(a.Enabled)
	}
	return v, nil
}

func formatBool(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// checkTarget returns the firewall zone of a device.
func checkTarget(ip netip.Addr, n network) (string, error) {
	if !ip.Is4() {
		return "", errors.New("the target must be an IPv4 address")
	}
	i, p, ok := n.local(ip)
	if !ok {
		return "", fmt.Errorf("%s is not in a local network of the router", ip)
	}
	if err := checkHost(ip, p); err != nil {
		return "", err
	}
	z, ok := n.zoneOf(i)
	if !ok {
		return "", fmt.Errorf("the network %q is in no firewall zone", i.Name)
	}
	return z.name, nil
}

// checkConflict refuses a rule that takes over the ports of another, as only the
// first one would work. Rules with restrictions may share them.
func checkConflict(others []rule, old, a router.PortForward) error {
	changed := a.External != old.External || a.Protocol != old.Protocol || a.Enabled != old.Enabled
	if !a.Enabled || !changed || a.Restriction != "" {
		return nil
	}
	for _, r := range others {
		if r.Enabled && r.Restriction == "" && r.Protocol.Overlaps(a.Protocol) && r.External.Overlaps(a.External) {
			return fmt.Errorf("external port %s is already used by rule %q", r.External, r.Name)
		}
	}
	return nil
}
