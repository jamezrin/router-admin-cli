package router

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// QoSSettings are the general settings of the quality of service, which decides
// what traffic goes first when the connection is full.
type QoSSettings struct {
	Enabled bool `json:"enabled"`
	// UpstreamKbps is the upload speed to share, or 0 to let the router find out.
	UpstreamKbps int `json:"upstream_kbps"`
}

// QoSScheduler is how the router chooses between queues.
type QoSScheduler struct {
	Mode SchedulerMode `json:"mode"`
}

type SchedulerMode string

const (
	// StrictPriority always serves the queue with the highest priority first.
	StrictPriority SchedulerMode = "strict"
	// WeightedRoundRobin serves all queues in proportion to their weights.
	WeightedRoundRobin SchedulerMode = "weighted"
)

// QoSQueue is a queue of outgoing traffic. Classes decide what goes into it.
type QoSQueue struct {
	// ID is assigned by the router and may change when other queues do.
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Interface string `json:"interface"`
	// Priority goes from 0, the lowest, to 7. It is 0 with the weighted scheduler.
	Priority int `json:"priority"`
	// Weight is the share of the queue with the weighted scheduler, from 1 to
	// 15, or 0 with the strict one.
	Weight int `json:"weight,omitempty"`
	// RateKbps is the most that the queue may send, or 0 for no limit.
	RateKbps int `json:"rate_kbps"`
}

func (q QoSQueue) WithoutID() QoSQueue {
	q.ID = ""
	return q
}

// QoSShaper limits the speed of an interface.
type QoSShaper struct {
	// ID is assigned by the router and may change when other shapers do.
	ID        string `json:"id"`
	Interface string `json:"interface"`
	RateKbps  int    `json:"rate_kbps"`
	Enabled   bool   `json:"enabled"`
}

func (s QoSShaper) WithoutID() QoSShaper {
	s.ID = ""
	return s
}

// QoSClass puts the packets that match all its criteria into a queue, and may
// also mark them. The order matters: the first class that matches a packet wins.
type QoSClass struct {
	// ID is assigned by the router and may change when other classes do.
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Enabled bool     `json:"enabled"`
	Match   QoSMatch `json:"match"`
	Queue   string   `json:"queue"`
	Mark    QoSMark  `json:"mark"`
}

func (c QoSClass) WithoutID() QoSClass {
	c.ID = ""
	return c
}

// QoSMatch are the criteria of a class. Those left empty match everything.
type QoSMatch struct {
	// Interface is the one that the packets come from.
	Interface string `json:"interface,omitempty"`
	// EtherType is one of the EtherType constants.
	EtherType EtherType `json:"ether_type,omitempty"`
	// MAC addresses may have a mask: "02:00:00:00:00:00/ff:ff:ff:00:00:00".
	SourceMAC      Criterion `json:"source_mac,omitempty"`
	DestinationMAC Criterion `json:"destination_mac,omitempty"`
	// Source and Destination are IP addresses or networks.
	Source      Criterion `json:"source,omitempty"`
	Destination Criterion `json:"destination,omitempty"`
	// Ports, lengths in bytes and DSCP values may be ranges, such as "80-90".
	SourcePort      Criterion `json:"source_port,omitempty"`
	DestinationPort Criterion `json:"destination_port,omitempty"`
	Length          Criterion `json:"length,omitempty"`
	DSCP            Criterion `json:"dscp,omitempty"`
	// Protocol is "tcp", "udp" or an IP protocol number.
	Protocol Criterion `json:"protocol,omitempty"`
	VLAN     Criterion `json:"vlan,omitempty"`
	// Priority is that of 802.1p, from 0 to 7.
	Priority Criterion `json:"priority,omitempty"`
	// TCPACK is "yes" for TCP acknowledgements, and "!yes" for the rest of TCP.
	TCPACK Criterion `json:"tcp_ack,omitempty"`
}

type EtherType string

const (
	EtherIPv4           EtherType = "ipv4"
	EtherIPv6           EtherType = "ipv6"
	EtherARP            EtherType = "arp"
	EtherPPPoEDiscovery EtherType = "pppoe-discovery"
	EtherPPPoESession   EtherType = "pppoe-session"
	EtherVLAN           EtherType = "802.1q"
)

// Criterion is a condition on a property of a packet: a value, or a "!" and a
// value for all packets that do not have it. The empty Criterion is no condition.
type Criterion string

// Split returns the value and whether it is excluded.
func (c Criterion) Split() (value string, except bool) {
	return strings.CutPrefix(string(c), "!")
}

// QoSMark is what a class changes in packets. Empty fields change nothing.
type QoSMark struct {
	// DSCP goes from 0 to 63.
	DSCP string `json:"dscp,omitempty"`
	// Tag says what to do with the VLAN tag. VLAN and Priority are its new
	// contents, only with TagAdd, which needs both, and TagRemark.
	Tag      TagAction `json:"tag,omitempty"`
	VLAN     string    `json:"vlan,omitempty"`
	Priority string    `json:"priority,omitempty"`
}

type TagAction string

const (
	TagAdd    TagAction = "add"
	TagRemark TagAction = "remark"
	TagRemove TagAction = "remove"
)

// Normalize returns c with its criteria and marks written in the only way that
// drivers use, or an error if they make no sense. Whoever makes a class from user
// input must call it, as Save compares classes.
func (c QoSClass) Normalize() (QoSClass, error) {
	m, k := &c.Match, &c.Mark
	switch m.EtherType {
	case "", EtherIPv4, EtherIPv6, EtherARP, EtherPPPoEDiscovery, EtherPPPoESession, EtherVLAN:
	default:
		return c, fmt.Errorf("unknown ether type %q", m.EtherType)
	}
	for _, f := range []struct {
		name  string
		value *Criterion
		parse func(string) (string, error)
	}{
		{"source MAC", &m.SourceMAC, maskedMAC},
		{"destination MAC", &m.DestinationMAC, maskedMAC},
		{"source", &m.Source, network},
		{"destination", &m.Destination, network},
		{"source port", &m.SourcePort, numbers(1, 65535)},
		{"destination port", &m.DestinationPort, numbers(1, 65535)},
		{"length", &m.Length, numbers(46, 1504)},
		{"DSCP", &m.DSCP, numbers(0, 63)},
		{"protocol", &m.Protocol, protocol},
		{"VLAN", &m.VLAN, number(1, 4095)},
		{"priority", &m.Priority, number(0, 7)},
		{"TCP ACK", &m.TCPACK, func(s string) (string, error) {
			if s != "yes" {
				return "", errors.New(`only "yes" and "!yes" are possible`)
			}
			return s, nil
		}},
	} {
		if *f.value == "" {
			continue
		}
		v, except := f.value.Split()
		v, err := f.parse(v)
		if err != nil {
			return c, fmt.Errorf("%s: %w", f.name, err)
		}
		if except {
			v = "!" + v
		}
		*f.value = Criterion(v)
	}
	for _, f := range []struct {
		name  string
		value *string
		max   int
		min   int
	}{
		{"new DSCP", &k.DSCP, 63, 0},
		{"new VLAN", &k.VLAN, 4095, 1},
		{"new priority", &k.Priority, 7, 0},
	} {
		if *f.value == "" {
			continue
		}
		v, err := number(f.min, f.max)(*f.value)
		if err != nil {
			return c, fmt.Errorf("%s: %w", f.name, err)
		}
		*f.value = v
	}
	return c, k.checkTag()
}

func (k QoSMark) checkTag() error {
	switch k.Tag {
	case TagAdd:
		if k.VLAN == "" || k.Priority == "" {
			return errors.New("a new VLAN tag needs a VLAN and a priority")
		}
	case TagRemark:
		if k.VLAN == "" && k.Priority == "" {
			return errors.New("changing the VLAN tag needs a VLAN or a priority")
		}
	case "", TagRemove:
		if k.VLAN != "" || k.Priority != "" {
			return errors.New("a new VLAN or priority needs the VLAN tag to be added or changed")
		}
	default:
		return fmt.Errorf("unknown VLAN tag action %q", k.Tag)
	}
	return nil
}

func number(low, high int) func(string) (string, error) {
	return func(s string) (string, error) {
		n, err := strconv.Atoi(s)
		if err != nil || n < low || n > high {
			return "", fmt.Errorf("%q is not a number from %d to %d", s, low, high)
		}
		return strconv.Itoa(n), nil
	}
}

// numbers reads a number or a range of them.
func numbers(low, high int) func(string) (string, error) {
	return func(s string) (string, error) {
		from, to, isRange := strings.Cut(s, "-")
		from, err := number(low, high)(from)
		if err != nil || !isRange {
			return from, err
		}
		if to, err = number(low, high)(to); err != nil {
			return "", err
		}
		a, _ := strconv.Atoi(from)
		b, _ := strconv.Atoi(to)
		switch {
		case a > b:
			return "", fmt.Errorf("%q is not a valid range", s)
		case a == b:
			return from, nil
		}
		return from + "-" + to, nil
	}
}

func protocol(s string) (string, error) {
	switch s = strings.ToLower(s); s {
	case "tcp", "6":
		return "tcp", nil
	case "udp", "17":
		return "udp", nil
	}
	n, err := number(0, 255)(s)
	if err != nil {
		return "", fmt.Errorf("%q is not tcp, udp or a protocol number", s)
	}
	return n, nil
}

// network reads an address or a network. That of a single address is written as
// the address.
func network(s string) (string, error) {
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return a.String(), nil
	}
	p, err := netip.ParsePrefix(s)
	switch {
	case err != nil:
		return "", fmt.Errorf("%q is not an IP address or network", s)
	case p.IsSingleIP():
		return p.Addr().String(), nil
	}
	return p.Masked().String(), nil
}

func maskedMAC(s string) (string, error) {
	addr, mask, masked := strings.Cut(s, "/")
	hw, err := net.ParseMAC(addr)
	if err != nil || len(hw) != 6 {
		return "", fmt.Errorf("%q is not a MAC address", addr)
	}
	if !masked {
		return hw.String(), nil
	}
	m, err := net.ParseMAC(mask)
	if err != nil || len(m) != 6 {
		return "", fmt.Errorf("%q is not a MAC address mask", mask)
	}
	if m.String() == "ff:ff:ff:ff:ff:ff" {
		return hw.String(), nil
	}
	return hw.String() + "/" + m.String(), nil
}
