package router

import "net/netip"

// WANConnection is the configuration of a connection to the operator's network,
// which may carry the Internet, the phone or the TV. Its current address is in
// WAN.
type WANConnection struct {
	// ID is assigned by the router.
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Bridged connections go to a LAN port without routing. The fields about
	// addresses, NAT and PPP do not apply to them.
	Bridged       bool   `json:"bridged"`
	Encapsulation string `json:"encapsulation"`
	// VLAN is 0 if the traffic is not tagged. Priority is the 802.1p one.
	VLAN     int `json:"vlan,omitempty"`
	Priority int `json:"priority"`
	MTU      int `json:"mtu"`
	// MRU only applies to PPP.
	MRU       int       `json:"mru,omitempty"`
	IPVersion IPVersion `json:"ip_version"`
	NAT       NATMode   `json:"nat"`
	// DefaultRoute4 and DefaultRoute6 tell whether other traffic, such as that
	// to the Internet, uses the connection.
	DefaultRoute4 bool `json:"default_route_ipv4"`
	DefaultRoute6 bool `json:"default_route_ipv6"`
	// Address and Gateway are empty if the operator assigns them.
	Address netip.Prefix `json:"address,omitzero"`
	Gateway netip.Addr   `json:"gateway,omitzero"`
	// DNS1 and DNS2 are empty if the operator assigns them.
	DNS1 netip.Addr `json:"dns1,omitzero"`
	DNS2 netip.Addr `json:"dns2,omitzero"`

	// The rest only applies to PPP.

	Username    string `json:"username,omitempty"`
	Password    Secret `json:"password,omitzero"`
	ServiceName string `json:"service_name,omitempty"`
	OnDemand    bool   `json:"on_demand,omitempty"`
}

func (c WANConnection) WithoutID() WANConnection {
	c.ID = ""
	return c
}

// IPVersion is which protocols a connection uses.
type IPVersion string

const (
	IPv4Only  IPVersion = "ipv4"
	IPv6Only  IPVersion = "ipv6"
	DualStack IPVersion = "dual"
)

// NATMode is how a connection translates addresses.
type NATMode string

const (
	NATOff NATMode = "off"
	NATOn  NATMode = "on"
	// NATFull maps whole addresses, from a table kept elsewhere.
	NATFull NATMode = "full"
)
