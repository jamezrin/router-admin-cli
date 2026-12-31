package router

import (
	"net/netip"
)

// StaticLease reserves an IP address for a device. Some routers also have leases
// without an address, or for a device known by its DUID or only by its name.
type StaticLease struct {
	// ID is assigned by the router and may change when other leases do.
	ID   string `json:"id"`
	Name string `json:"name,omitempty"` // empty if the router has none
	// MAC may be empty, or have several addresses separated by spaces.
	MAC string `json:"mac"`
	// DUID identifies a device in DHCPv6. There may be several, as with MAC.
	DUID    string     `json:"duid,omitempty"`
	IP      netip.Addr `json:"ip"` // empty if none is reserved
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
