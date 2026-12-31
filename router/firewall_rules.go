package router

import (
	"errors"
	"fmt"
	"net/netip"
)

// ICMP is a protocol without ports, for features that know it.
const ICMP Protocol = "ICMP"

// FirewallRule is a rule of the IPv4 firewall. Rules are listed by policy, in
// the order of the policies. The first rule of a policy that matches decides,
// and the policy does if none matches. IPv6Port has the ones for IPv6.
type FirewallRule struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Interface and Direction are those of the policy.
	Interface string `json:"interface"`
	Direction string `json:"direction"`
	// Protocol is empty for any, or may be one that only the router knows.
	Protocol Protocol `json:"protocol"`
	// ICMPType is as the router calls it, only for ICMP.
	ICMPType string `json:"icmp_type,omitempty"`
	// Source and Destination are the zero Prefix for any address.
	Source      netip.Prefix `json:"source,omitzero"`
	Destination netip.Prefix `json:"destination,omitzero"`
	// SourcePorts and DestinationPorts are the zero range for any port.
	SourcePorts      PortRange      `json:"source_ports,omitzero"`
	DestinationPorts PortRange      `json:"destination_ports,omitzero"`
	Action           FirewallAction `json:"action"`
	// RejectWith is the answer to rejected traffic, as the router calls it.
	RejectWith string `json:"reject_with,omitempty"`
	Enabled    bool   `json:"enabled"`
}

func (r FirewallRule) WithoutID() FirewallRule {
	r.ID = ""
	return r
}

// Of reports whether r is a rule of policy p.
func (r FirewallRule) Of(p FirewallPolicy) bool {
	return p.IPVersion == 4 && r.Interface == p.Interface && r.Direction == p.Direction
}

// FirewallRulePlace returns the index in the list of all rules, for Edit.At, of
// a position in the policy of r. Positions start at 1, and 0 is the last one.
func FirewallRulePlace(policies []FirewallPolicy, r FirewallRule, position int) (int, error) {
	first := 0
	for _, p := range policies {
		if p.IPVersion != 4 {
			continue
		}
		if !r.Of(p) {
			first += p.Rules
			continue
		}
		last := p.Rules + 1
		if position == 0 {
			position = last
		}
		if position < 1 || position > last {
			return 0, fmt.Errorf("position %d is not between 1 and %d", position, last)
		}
		return first + position - 1, nil
	}
	return 0, errors.New("the firewall has no IPv4 policy for that traffic; see the list of policies")
}
