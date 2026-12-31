package router

import (
	"encoding/binary"
	"fmt"
	"net/netip"
)

// LAN is the IPv4 side of the local network. Without a DHCP server the pool,
// the lease time and the DNS servers are empty.
type LAN struct {
	// Name is only given by routers that can have several networks.
	Name    string     `json:"name,omitempty"`
	IP      netip.Addr `json:"ip"`
	Netmask netip.Addr `json:"netmask"`
	// DHCP reports whether the router gives addresses to devices.
	DHCP bool `json:"dhcp"`
	// Relay is the DHCP server to which the router passes requests instead.
	Relay     netip.Addr `json:"dhcp_relay,omitzero"`
	PoolStart netip.Addr `json:"pool_start,omitzero"`
	PoolEnd   netip.Addr `json:"pool_end,omitzero"`
	LeaseTime Duration   `json:"lease_time,omitzero"`
	// DNSMode is empty if the router does not tell.
	DNSMode DNSMode `json:"dns_mode,omitempty"`
	// DNS are the servers that devices are told to use. They are only given if
	// they were chosen by hand.
	DNS []netip.Addr `json:"dns,omitempty"`
	// Others are the other local networks, such as one for guests. They can only
	// be read.
	Others []LAN `json:"others,omitempty"`
}

// DNSMode is where the DNS servers that devices get come from.
type DNSMode string

const (
	DNSManual DNSMode = "manual"
	DNSISP    DNSMode = "isp"    // those of the internet connection
	DNSRouter DNSMode = "router" // the router itself, which asks others
	DNSNone   DNSMode = "none"
	// DNSMixed is a combination of others that can be read and kept, but not
	// chosen.
	DNSMixed DNSMode = "mixed"
)

// Prefix returns the address of the router and the size of the network.
func (l LAN) Prefix() netip.Prefix {
	bits := 0
	for _, b := range l.Netmask.AsSlice() {
		for ; b&0x80 != 0; b <<= 1 {
			bits++
		}
	}
	return netip.PrefixFrom(l.IP, bits)
}

// Move gives the router another address and netmask, and moves the pool to that
// network, where its addresses keep their position.
func (l *LAN) Move(to netip.Prefix) error {
	if !to.IsValid() || !to.Addr().Is4() {
		return fmt.Errorf("%v is not an IPv4 address with a network size, such as 192.168.1.1/24", to)
	}
	from := l.Prefix()
	for _, a := range []*netip.Addr{&l.PoolStart, &l.PoolEnd} {
		if !a.IsValid() {
			continue
		}
		moved, ok := MoveAddr(*a, from, to)
		if !ok {
			return fmt.Errorf("the DHCP range does not fit in %s: give another one too", to.Masked())
		}
		*a = moved
	}
	l.IP = to.Addr()
	l.Netmask = Netmask(to.Bits())
	return nil
}

// Netmask returns the IPv4 netmask of a network size, such as 255.255.255.0 for
// 24.
func Netmask(bits int) netip.Addr {
	all := netip.AddrFrom4([4]byte{255, 255, 255, 255})
	return netip.PrefixFrom(all, bits).Masked().Addr()
}

// MoveAddr returns the IPv4 address that has in the network to the position
// that a has in from, or false if there is none.
func MoveAddr(a netip.Addr, from, to netip.Prefix) (netip.Addr, bool) {
	if !a.Is4() || !from.Contains(a) || !to.IsValid() || !to.Addr().Is4() {
		return a, false
	}
	host := ip4Number(a) - ip4Number(from.Masked().Addr())
	if uint64(host) >= uint64(1)<<(32-to.Bits()) {
		return a, false
	}
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], ip4Number(to.Masked().Addr())+host)
	return netip.AddrFrom4(b), true
}

func ip4Number(a netip.Addr) uint32 {
	b := a.As4()
	return binary.BigEndian.Uint32(b[:])
}
