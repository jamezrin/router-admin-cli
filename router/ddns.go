package router

import "net/netip"

// DynamicDNS keeps a host name pointing to the router's public address.
type DynamicDNS struct {
	Enabled bool `json:"enabled"`
	// IPv6 also publishes the IPv6 address.
	IPv6     bool   `json:"ipv6"`
	Provider string `json:"provider"`
	// Interface is the name of the WAN connection whose address is published.
	Interface string `json:"interface"`
	Hostname  string `json:"hostname"`
	Username  string `json:"username"`
	Password  Secret `json:"password"`
}

// DynamicDNSLimits are the accepted values of DynamicDNS.
type DynamicDNSLimits struct {
	Providers  []string `json:"providers"`
	Interfaces []string `json:"interfaces"`
}

// DynamicDNSStatus is the result of the last update, as the router words it.
// Everything is empty if there was none.
type DynamicDNSStatus struct {
	Result    string     `json:"result"`
	UpdatedAt string     `json:"updated_at"`
	IPv4      netip.Addr `json:"ipv4,omitzero"`
	IPv6      netip.Addr `json:"ipv6,omitzero"`
}
