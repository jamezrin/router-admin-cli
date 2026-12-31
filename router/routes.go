package router

import "net/netip"

// Route is an active route of the router.
type Route struct {
	Destination netip.Addr `json:"destination"`
	Netmask     netip.Addr `json:"netmask"`
	// Gateway is not valid if the destination is directly connected.
	Gateway   netip.Addr `json:"gateway,omitzero"`
	Interface string     `json:"interface"`
}
