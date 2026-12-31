package router

import "net/netip"

// IPv6Port is a rule about connections from the internet to a device over IPv6.
// There is no translation: devices have their own public address.
type IPv6Port struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Protocol Protocol `json:"protocol"`
	// Target is the device, or the zero Addr for all of them.
	Target netip.Addr `json:"target"`
	// Ports is the zero range for protocols without ports.
	Ports  PortRange      `json:"ports"`
	Action FirewallAction `json:"action"`
	// Scope is empty for traffic that comes from the internet. Otherwise it says
	// which traffic the rule is about, as the router calls it.
	Scope   string `json:"scope,omitempty"`
	Enabled bool   `json:"enabled"`
}

func (p IPv6Port) WithoutID() IPv6Port {
	p.ID = ""
	return p
}
