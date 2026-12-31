package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var firewallRuleKind = kind[router.FirewallRule]{
	noun:     "rule",
	pick:     pickFirewallRules,
	keys:     func(r router.FirewallRule) []string { return []string{r.ID, r.Name} },
	describe: describeFirewallRule,
}

func pickFirewallRules(r *router.Router) router.Lister[router.FirewallRule] { return r.Security.Rules }

func describeFirewallRule(r router.FirewallRule) string {
	return fmt.Sprintf("%s: %s %s, %s, %s", r.Name, firewallActionText(r), firewallMatchText(r), ruleDirection(r), enabledText(r.Enabled))
}

func firewallActionText(r router.FirewallRule) string {
	if r.RejectWith != "" {
		return string(r.Action) + " with " + r.RejectWith
	}
	return string(r.Action)
}

// firewallMatchText describes the traffic of a rule.
func firewallMatchText(r router.FirewallRule) string {
	s := "any protocol"
	if r.Protocol != "" {
		s = string(r.Protocol)
	}
	if r.ICMPType != "" {
		s += " " + r.ICMPType
	}
	for _, x := range []struct {
		word    string
		network netip.Prefix
		ports   router.PortRange
	}{{"from", r.Source, r.SourcePorts}, {"to", r.Destination, r.DestinationPorts}} {
		if x.network.IsValid() {
			s += " " + x.word + " " + networkText(x.network)
		}
		if x.ports != (router.PortRange{}) {
			if !x.network.IsValid() {
				s += " " + x.word
			}
			s += " port " + x.ports.String()
		}
	}
	return s
}

func networkText(n netip.Prefix) string {
	if n.IsSingleIP() {
		return n.Addr().String()
	}
	return n.String()
}

// ruleDirection is how the command line calls the policy of a rule.
func ruleDirection(r router.FirewallRule) string { return r.Interface + "-" + r.Direction }

func (a *app) firewallRulesCmd() *cobra.Command {
	var direction string
	cmd := a.featureCmd("rules", "List and change the rules of the IPv4 firewall, in order", func(ctx context.Context, r *router.Router, _ io.Writer) (any, [][]string, error) {
		rules, err := router.List(ctx, pickFirewallRules(r))
		if err != nil {
			return nil, nil, err
		}
		v, table := []router.FirewallRule{}, [][]string{{"DIRECTION", "POSITION", "ID", "NAME", "ACTION", "TRAFFIC", "ENABLED"}}
		position := map[string]int{}
		for _, x := range rules {
			d := ruleDirection(x)
			position[d]++
			if direction != "" && d != direction {
				continue
			}
			v = append(v, x)
			table = append(table, []string{d, strconv.Itoa(position[d]), x.ID, x.Name, firewallActionText(x), firewallMatchText(x), yesNo(x.Enabled)})
		}
		if direction != "" && len(v) == 0 {
			// Tell a direction without rules from one that does not exist.
			policies, err := router.List(ctx, r.Security.Policies)
			if err != nil {
				return nil, nil, err
			}
			if err := checkDirection(policies, direction); err != nil {
				return nil, nil, err
			}
		}
		return v, table, nil
	})
	cmd.Long = "List and change the rules of the IPv4 firewall. The first rule of a direction that matches decides,\n" +
		"and \"firewall policies\" shows what happens if none does. A direction is an interface, and in or out.\n\n" +
		"The rules for IPv6 are in \"ports ipv6\"."
	cmd.Flags().StringVar(&direction, "direction", "", "show only the rules of a direction, such as ppp0-in")
	cmd.AddCommand(a.firewallRuleAddCmd(), a.firewallRuleEditCmd(), removeCmd(a, firewallRuleKind, "name or id"))
	cmd.AddCommand(toggleCmds(a, firewallRuleKind, "name or id", func(r *router.FirewallRule, on bool) { r.Enabled = on })...)
	return cmd
}

func checkDirection(policies []router.FirewallPolicy, direction string) error {
	var known []string
	for _, p := range policies {
		if p.IPVersion != 4 {
			continue
		}
		d := p.Interface + "-" + p.Direction
		if d == direction {
			return nil
		}
		known = append(known, d)
	}
	return fmt.Errorf("--direction: the firewall has no %q for IPv4, only %s", direction, strings.Join(known, ", "))
}

type firewallRuleFlags struct {
	name, protocol, icmpType, source, dest, sourcePort, destPort, action, rejectWith string
}

func (f *firewallRuleFlags) register(cmd *cobra.Command, protocol string) {
	cmd.Flags().StringVar(&f.name, "name", "", "rule name")
	cmd.Flags().StringVar(&f.protocol, "protocol", protocol, "tcp, udp, both or icmp")
	cmd.Flags().StringVar(&f.icmpType, "icmp-type", "", `type of ICMP message, as the router calls it, or "any"`)
	cmd.Flags().StringVar(&f.source, "source", "", `source IPv4 address or network, or "any"`)
	cmd.Flags().StringVar(&f.sourcePort, "source-port", "", `source port or range, or "any"`)
	cmd.Flags().StringVar(&f.dest, "dest", "", `destination IPv4 address or network, or "any"`)
	cmd.Flags().StringVar(&f.destPort, "dest-port", "", `destination port or range, such as 443 or 7000-7010, or "any"`)
	cmd.Flags().StringVar(&f.action, "action", "", "allow, drop or reject")
	cmd.Flags().StringVar(&f.rejectWith, "reject-with", "", "what to answer to rejected traffic, as the router calls it")
}

// apply sets on r the fields whose flags were given.
func (f *firewallRuleFlags) apply(cmd *cobra.Command, r *router.FirewallRule) (err error) {
	set := cmd.Flags().Changed
	if set("name") {
		r.Name = f.name
	}
	if set("protocol") || f.protocol != "" { // it has a default to add
		if r.Protocol, err = parseFirewallProtocol(f.protocol); err != nil {
			return fmt.Errorf("--protocol: %w", err)
		}
		// Leave out what no longer applies.
		if r.Protocol != router.ICMP {
			r.ICMPType = ""
		} else {
			r.SourcePorts, r.DestinationPorts = router.PortRange{}, router.PortRange{}
			if r.ICMPType == "" {
				r.ICMPType = "any"
			}
		}
	}
	if set("icmp-type") {
		r.ICMPType = f.icmpType
	}
	if set("action") {
		switch v := router.FirewallAction(strings.ToLower(f.action)); v {
		case router.FirewallAllow, router.FirewallDrop:
			r.Action, r.RejectWith = v, ""
		case router.FirewallReject:
			r.Action = v
		default:
			return fmt.Errorf("--action: %q is not allow, drop or reject", f.action)
		}
	}
	if set("reject-with") {
		r.RejectWith = f.rejectWith
	}
	for _, x := range []struct {
		flag, value string
		field       *netip.Prefix
	}{{"source", f.source, &r.Source}, {"dest", f.dest, &r.Destination}} {
		if set(x.flag) {
			if *x.field, err = parseFirewallNetwork(x.value); err != nil {
				return fmt.Errorf("--%s: %w", x.flag, err)
			}
		}
	}
	for _, x := range []struct {
		flag, value string
		field       *router.PortRange
	}{{"source-port", f.sourcePort, &r.SourcePorts}, {"dest-port", f.destPort, &r.DestinationPorts}} {
		if !set(x.flag) {
			continue
		}
		if x.value == "any" {
			*x.field = router.PortRange{}
		} else if *x.field, err = parseRange(x.value); err != nil {
			return fmt.Errorf("--%s: %w", x.flag, err)
		}
	}
	return nil
}

func parseFirewallProtocol(s string) (router.Protocol, error) {
	if strings.EqualFold(s, "icmp") {
		return router.ICMP, nil
	}
	p, err := parseProtocol(s)
	if err != nil {
		return "", fmt.Errorf("%q is not tcp, udp, both or icmp", s)
	}
	return p, nil
}

// parseFirewallNetwork reads an IPv4 address or network. The zero Prefix is any.
func parseFirewallNetwork(s string) (netip.Prefix, error) {
	if s == "any" {
		return netip.Prefix{}, nil
	}
	n, err := netip.ParsePrefix(s)
	if a, aerr := netip.ParseAddr(s); aerr == nil {
		n, err = netip.PrefixFrom(a, a.BitLen()), nil
	}
	if err != nil || !n.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("%q is not an IPv4 address, a network or any", s)
	}
	if n.Bits() == 0 {
		return netip.Prefix{}, nil
	}
	return n, nil
}

func (a *app) firewallRuleAddCmd() *cobra.Command {
	var (
		w         writeFlags
		f         firewallRuleFlags
		direction string
		position  int
		disabled  bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a rule", Args: cobra.NoArgs,
		Example: "  router-admin firewall rules add --direction ppp0-in --name office --action allow --source 198.51.100.0/24 --dest-port 443",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("position") && position < 1 {
				return errors.New("--position: they start at 1")
			}
			r := router.FirewallRule{Enabled: !disabled}
			if i := strings.LastIndex(direction, "-"); i >= 0 {
				r.Interface, r.Direction = direction[:i], direction[i+1:]
			}
			if err := f.apply(cmd, &r); err != nil {
				return err
			}
			return planItems(a, cmd, w, firewallRuleKind, func(ctx context.Context, rt *router.Router, _ []router.FirewallRule) (e router.Edit[router.FirewallRule], err error) {
				policies, err := router.List(ctx, rt.Security.Policies)
				if err != nil {
					return e, err
				}
				if err := checkDirection(policies, direction); err != nil {
					return e, err
				}
				at, err := router.FirewallRulePlace(policies, r, position)
				return router.Edit[router.FirewallRule]{After: &r, At: &at}, err
			})
		},
	}
	f.register(cmd, "tcp")
	cmd.Flags().StringVar(&direction, "direction", "", "interface and in or out, such as ppp0-in")
	cmd.Flags().IntVar(&position, "position", 0, "place among the rules of the direction, from 1 (default last)")
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the rule turned off")
	for _, name := range []string{"direction", "name", "action"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return w.register(cmd)
}

func (a *app) firewallRuleEditCmd() *cobra.Command {
	var (
		w writeFlags
		f firewallRuleFlags
	)
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change the given fields of a rule", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, firewallRuleKind, args[0], func(r *router.FirewallRule) error { return f.apply(cmd, r) })
		},
	}
	f.register(cmd, "")
	cmd.MarkFlagsOneRequired("name", "protocol", "icmp-type", "source", "source-port", "dest", "dest-port", "action", "reject-with")
	return w.register(cmd)
}
