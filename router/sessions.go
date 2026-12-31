package router

import "net/netip"

// ClientSessions counts the NAT sessions that a device has open.
type ClientSessions struct {
	Name     string     `json:"name,omitempty"`
	MAC      string     `json:"mac"`
	IP       netip.Addr `json:"ip,omitzero"`
	Sessions int        `json:"sessions"`
}
