package router

import "net/netip"

// WAN is the state of a connection to the operator's network.
type WAN struct {
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	Encapsulation string `json:"encapsulation"`
	VLAN          int    `json:"vlan,omitempty"`
	NAT           bool   `json:"nat"`
	// Up reports whether an enabled connection works, or nil if the router does
	// not tell.
	Up *bool `json:"up,omitempty"`
	// IP is the IPv4 address.
	IP   netip.Addr   `json:"ip,omitzero"`
	IPv6 []netip.Addr `json:"ipv6,omitempty"`
}
