package openwrt

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
)

// iface is a logical network, such as "lan" or "wan".
type iface struct {
	Name      string      `json:"interface"`
	Up        bool        `json:"up"`
	Autostart bool        `json:"autostart"`
	Proto     string      `json:"proto"`
	Device    string      `json:"device"`
	IPv4      []ifaceAddr `json:"ipv4-address"`
	IPv6      []ifaceAddr `json:"ipv6-address"`
}

type ifaceAddr struct {
	Address netip.Addr `json:"address"`
	Mask    int        `json:"mask"`
}

func (a ifaceAddr) prefix() netip.Prefix { return netip.PrefixFrom(a.Address, a.Mask) }

// zone is a firewall zone. It may span several networks.
type zone struct {
	name       string
	networks   []string
	masquerade bool
}

// isWAN reports whether z leads out of the local network.
func (z zone) isWAN() bool { return z.masquerade || z.name == "wan" }

// network is how the router is connected.
type network struct {
	ifaces []iface
	zones  []zone
}

func (d device) network(ctx context.Context) (n network, err error) {
	var dump struct {
		Interfaces []iface `json:"interface"`
	}
	if err := d.call(ctx, "network.interface", "dump", nil, &dump); err != nil {
		return n, err
	}
	if len(dump.Interfaces) == 0 {
		return n, fmt.Errorf("network interfaces: %w", errUnexpected)
	}
	n.ifaces = dump.Interfaces
	sections, err := d.sections(ctx, "firewall", "zone")
	for _, s := range sections {
		n.zones = append(n.zones, zone{s.get("name"), s.options["network"].words(), s.on("masq", false)})
	}
	return n, err
}

// zoneOf returns the zone of an interface, or false if it is in none.
func (n network) zoneOf(i iface) (zone, bool) {
	k := slices.IndexFunc(n.zones, func(z zone) bool { return slices.Contains(z.networks, i.Name) })
	if k < 0 {
		return zone{}, false
	}
	return n.zones[k], true
}

// wanZone returns the zone that new port rules open.
func (n network) wanZone() (zone, bool) {
	k := slices.IndexFunc(n.zones, func(z zone) bool { return z.name == "wan" })
	if k < 0 {
		k = slices.IndexFunc(n.zones, zone.isWAN)
	}
	if k < 0 {
		return zone{}, false
	}
	return n.zones[k], true
}

// isLAN reports whether i is a local network with an IPv4 address. Unlike one
// called "lan", others must have a fixed address, which leaves out VPNs.
func (n network) isLAN(i iface) bool {
	z, _ := n.zoneOf(i)
	return len(i.IPv4) > 0 && (i.Name == lanName ||
		i.Proto == "static" && !z.isWAN() && !i.IPv4[0].Address.IsLoopback())
}

// local returns the local interface whose network contains ip, and that network.
func (n network) local(ip netip.Addr) (iface, netip.Prefix, bool) {
	for _, i := range n.ifaces {
		if z, _ := n.zoneOf(i); z.isWAN() {
			continue
		}
		for _, a := range i.IPv4 {
			if p := a.prefix(); !a.Address.IsLoopback() && p.Contains(ip) {
				return i, p, true
			}
		}
	}
	return iface{}, netip.Prefix{}, false
}

// checkHost reports why ip cannot be a device of the local network p, in which
// the router has the address p.Addr().
func checkHost(ip netip.Addr, p netip.Prefix) error {
	switch ip {
	case p.Addr():
		return fmt.Errorf("%s is the router itself", ip)
	case p.Masked().Addr(), broadcast(p):
		return fmt.Errorf("%s is not the address of a device", ip)
	}
	return nil
}

func broadcast(p netip.Prefix) netip.Addr {
	return fromUint(toUint(p.Masked().Addr()) | (1<<(32-p.Bits()) - 1))
}

func netmask(p netip.Prefix) netip.Addr { return fromUint(^uint32(1<<(32-p.Bits()) - 1)) }

func toUint(a netip.Addr) uint32 {
	b := a.As4()
	return binary.BigEndian.Uint32(b[:])
}

func fromUint(n uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], n)
	return netip.AddrFrom4(b)
}
