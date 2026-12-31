package router

import "net/netip"

// Tunnel carries one IP version over a connection that only has the other.
type Tunnel struct {
	Enabled bool       `json:"enabled"`
	Name    string     `json:"name"`
	Type    TunnelType `json:"type"`
	// Automatic means that the operator gives the rest of the fields, which are
	// then empty. They are also empty for 6to4, whose values are standard.
	Automatic bool `json:"automatic"`
	// Prefix, IPv4MaskLen and Relay only apply to 6rd. IPv4MaskLen is the
	// number of leading bits that all addresses of the operator share.
	Prefix      netip.Prefix `json:"prefix,omitzero"`
	IPv4MaskLen int          `json:"ipv4_mask_len,omitempty"`
	Relay       netip.Addr   `json:"relay,omitzero"`
	// Remote is the IPv6 address of the other end. It only applies to DS-Lite.
	Remote netip.Addr `json:"remote,omitzero"`
}

// TunnelType is a mechanism to carry one IP version over the other.
type TunnelType string

const (
	Tunnel6to4   TunnelType = "6to4"    // IPv6 over IPv4
	Tunnel6rd    TunnelType = "6rd"     // IPv6 over IPv4, with a prefix of the operator
	TunnelDSLite TunnelType = "ds-lite" // IPv4 over IPv6
)

// TunnelStatus is the state of a Tunnel.
type TunnelStatus struct {
	Up bool `json:"up"`
	// Interface is the one the tunnel runs over, or empty if it is down.
	Interface string `json:"interface"`
}
