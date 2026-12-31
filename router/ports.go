package router

import (
	"fmt"
	"net/netip"
	"strconv"
)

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
	// Restriction describes what else limits the rule, such as "only from
	// 198.51.100.0/24", so that it does not look like an open one. It is only
	// for reading.
	Restriction string `json:"restriction,omitempty"`
	// UPnP means that a device created the rule. It cannot be edited.
	UPnP bool `json:"upnp"`
}

func (p PortForward) WithoutID() PortForward {
	p.ID = ""
	return p
}
