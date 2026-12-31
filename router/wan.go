package router

import (
	"net/netip"
)

type WAN struct {
	Name          string     `json:"name"`
	Enabled       bool       `json:"enabled"`
	Encapsulation string     `json:"encapsulation"`
	VLAN          int        `json:"vlan,omitempty"`
	NAT           bool       `json:"nat"`
	IP            netip.Addr `json:"ip,omitzero"`
}
