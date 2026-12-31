package router

import "net/netip"

// LANIPv6 is the IPv6 side of the local network. Addresses that hold only the
// half that identifies a device are written as ::1.
type LANIPv6 struct {
	Enabled bool `json:"enabled"`
	// LinkLocal is the address of the router that starts with fe80. It is empty
	// if it comes from the MAC address.
	LinkLocal netip.Addr `json:"link_local,omitzero"`
	// InterfaceID is the second half of the router's global address. It is
	// empty if it comes from the MAC address.
	InterfaceID netip.Addr `json:"interface_id,omitzero"`
	// UniqueLocal is the private address of the router, which starts with fd, if
	// it has one.
	UniqueLocal netip.Addr `json:"unique_local,omitzero"`
	// StaticPrefix is the network of the devices. It is empty if the internet
	// provider assigns it, and then so are the lifetimes.
	StaticPrefix      netip.Prefix `json:"static_prefix,omitzero"`
	PreferredLifetime Duration     `json:"preferred_lifetime,omitzero"`
	ValidLifetime     Duration     `json:"valid_lifetime,omitzero"`

	DHCP           DHCPv6               `json:"dhcp"`
	Advertisements RouterAdvertisements `json:"router_advertisements"`
}

// DHCPv6 is what the router tells to the devices that ask.
type DHCPv6 struct {
	Enabled bool `json:"enabled"`
	// Stateful means that the server gives addresses, those of the pool.
	// Otherwise devices choose their own.
	Stateful  bool       `json:"stateful"`
	PoolStart netip.Addr `json:"pool_start,omitzero"`
	PoolEnd   netip.Addr `json:"pool_end,omitzero"`
	DNSMode   DNSMode    `json:"dns_mode"`
	// DNS are the servers of the manual mode.
	DNS []netip.Addr `json:"dns,omitempty"`
	// Refresh is how often devices ask again for what is not an address.
	Refresh Duration `json:"refresh"`
}

// RouterAdvertisements are how the router announces itself to the devices.
type RouterAdvertisements struct {
	Enabled bool `json:"enabled"`
	// Lifetime is how long devices use the router after an announcement.
	Lifetime    Duration `json:"lifetime"`
	MinInterval Duration `json:"min_interval"`
	MaxInterval Duration `json:"max_interval"`
	// MTU is 0 if it is that of the internet connection.
	MTU        int              `json:"mtu,omitempty"`
	HopLimit   int              `json:"hop_limit"`
	Preference RouterPreference `json:"preference"`
	// ReachableTime and RetransTimer are 0 if devices choose them.
	ReachableTime Duration `json:"reachable_time"`
	RetransTimer  Duration `json:"retrans_timer"`
}

// RouterPreference is for networks with several routers.
type RouterPreference string

const (
	PreferenceLow    RouterPreference = "low"
	PreferenceMedium RouterPreference = "medium"
	PreferenceHigh   RouterPreference = "high"
)
