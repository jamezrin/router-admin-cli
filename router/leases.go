package router

import (
	"net/netip"
)

// StaticLease reserves an IP address for a device.
type StaticLease struct {
	// ID is assigned by the router and may change when other leases do.
	ID      string     `json:"id"`
	Name    string     `json:"name,omitempty"` // empty if the router has none
	MAC     string     `json:"mac"`
	IP      netip.Addr `json:"ip"`
	Enabled bool       `json:"enabled"`
}

func (l StaticLease) WithoutID() StaticLease {
	l.ID = ""
	return l
}

// StaticDHCP is the switch that makes the router honour static leases. While it
// is off, leases are kept but have no effect.
type StaticDHCP struct {
	Enabled bool `json:"enabled"`
}
