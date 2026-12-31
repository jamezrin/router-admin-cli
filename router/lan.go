package router

import (
	"net/netip"
)

type LAN struct {
	IP        netip.Addr   `json:"ip"`
	Netmask   netip.Addr   `json:"netmask"`
	DHCP      bool         `json:"dhcp"`
	PoolStart netip.Addr   `json:"pool_start,omitzero"`
	PoolEnd   netip.Addr   `json:"pool_end,omitzero"`
	DNS       []netip.Addr `json:"dns,omitempty"`
}
