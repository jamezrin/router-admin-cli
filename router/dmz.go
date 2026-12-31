package router

import "net/netip"

// DMZ sends the incoming traffic that no other rule handles to one device.
type DMZ struct {
	// Interface is the WAN connection it applies to. It cannot be changed.
	Interface string `json:"interface"`
	// Host is not valid while the DMZ is off.
	Host netip.Addr `json:"host,omitzero"`
}
