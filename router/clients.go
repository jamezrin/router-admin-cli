package router

import (
	"net/netip"
)

// Client is a device known to the router.
type Client struct {
	Name string     `json:"name,omitempty"`
	MAC  string     `json:"mac"`
	IP   netip.Addr `json:"ip,omitzero"`
}
