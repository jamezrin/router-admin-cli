package router

import (
	"fmt"
	"net/netip"
	"strconv"
)

// Fields a router does not report are left empty, or nil where the zero value
// would be a plausible reading.

type Status struct {
	Model         string   `json:"model"`
	Firmware      string   `json:"firmware"`
	Serial        string   `json:"serial,omitempty"`
	MAC           string   `json:"mac,omitempty"`
	UptimeSeconds int64    `json:"uptime_seconds"`
	CPUPercent    *int     `json:"cpu_percent,omitempty"`
	MemoryPercent *int     `json:"memory_percent,omitempty"`
	Optical       *Optical `json:"optical,omitempty"`
	Ports         []Port   `json:"ports,omitempty"`
}

// Optical describes a fibre link.
type Optical struct {
	RxPowerDBm    float64 `json:"rx_power_dbm"`
	TxPowerDBm    float64 `json:"tx_power_dbm"`
	TemperatureC  float64 `json:"temperature_c"`
	VoltageV      float64 `json:"voltage_v"`
	UptimeSeconds int64   `json:"uptime_seconds"`
}

// Port is a physical Ethernet port.
type Port struct {
	Name string `json:"name"`
	Up   bool   `json:"up"`
	Rate string `json:"rate,omitempty"`
}

type WAN struct {
	Name          string     `json:"name"`
	Enabled       bool       `json:"enabled"`
	Encapsulation string     `json:"encapsulation"`
	VLAN          int        `json:"vlan,omitempty"`
	NAT           bool       `json:"nat"`
	IP            netip.Addr `json:"ip,omitzero"`
}

type LAN struct {
	IP        netip.Addr   `json:"ip"`
	Netmask   netip.Addr   `json:"netmask"`
	DHCP      bool         `json:"dhcp"`
	PoolStart netip.Addr   `json:"pool_start,omitzero"`
	PoolEnd   netip.Addr   `json:"pool_end,omitzero"`
	DNS       []netip.Addr `json:"dns,omitempty"`
}

// Client is a device known to the router.
type Client struct {
	Name string     `json:"name,omitempty"`
	MAC  string     `json:"mac"`
	IP   netip.Addr `json:"ip,omitzero"`
}

// StaticLease reserves an IP address for a device.
type StaticLease struct {
	// ID is assigned by the router and may change when other leases do.
	ID      string     `json:"id"`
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

// Traffic counts bytes through an interface, from the router's point of view.
type Traffic struct {
	Interface     string `json:"interface"`
	SentBytes     uint64 `json:"sent_bytes"`
	ReceivedBytes uint64 `json:"received_bytes"`
}

// Band is a WiFi frequency band.
type Band string

const (
	Band24 Band = "2.4GHz"
	Band5  Band = "5GHz"
)

type Radio struct {
	Band    Band   `json:"band"`
	Enabled bool   `json:"enabled"`
	Channel int    `json:"channel,omitempty"`
	Mode    string `json:"mode,omitempty"`
	MAC     string `json:"mac,omitempty"`
}

// WiFiNetwork is one SSID on one band. Keys are deliberately left out.
type WiFiNetwork struct {
	SSID     string `json:"ssid"`
	Band     Band   `json:"band"`
	Enabled  bool   `json:"enabled"`
	Security string `json:"security"`
}

// Station is a device connected over WiFi.
type Station struct {
	MAC      string     `json:"mac"`
	IP       netip.Addr `json:"ip,omitzero"`
	SSID     string     `json:"ssid"`
	Band     Band       `json:"band"`
	RateMbps int        `json:"rate_mbps"`
	RSSIDBm  int        `json:"rssi_dbm"`
}

// Protocol is a transport protocol, or both.
type Protocol string

const (
	TCP    Protocol = "TCP"
	UDP    Protocol = "UDP"
	TCPUDP Protocol = "TCP+UDP"
)

// Overlaps reports whether some traffic matches both p and q.
func (p Protocol) Overlaps(q Protocol) bool { return p == q || p == TCPUDP || q == TCPUDP }

// PortRange is an inclusive range of ports.
type PortRange struct {
	From uint16 `json:"from"`
	To   uint16 `json:"to"`
}

func (r PortRange) Valid() bool { return r.From > 0 && r.From <= r.To }

// Len returns the number of ports in a valid range.
func (r PortRange) Len() int { return int(r.To) - int(r.From) + 1 }

func (r PortRange) Contains(port uint16) bool { return r.From <= port && port <= r.To }

func (r PortRange) Overlaps(q PortRange) bool { return r.From <= q.To && q.From <= r.To }

func (r PortRange) String() string {
	if r.From == r.To {
		return strconv.Itoa(int(r.From))
	}
	return fmt.Sprintf("%d-%d", r.From, r.To)
}

type PortForward struct {
	// ID is assigned by the router and may change when other rules do.
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Protocol Protocol   `json:"protocol"`
	Target   netip.Addr `json:"target"`
	External PortRange  `json:"external"`
	Internal PortRange  `json:"internal"`
	Enabled  bool       `json:"enabled"`
}

func (p PortForward) WithoutID() PortForward {
	p.ID = ""
	return p
}
