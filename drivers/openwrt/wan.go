package openwrt

import (
	"context"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// wan lists the interfaces of the zones that lead out. There are usually two
// for one connection, "wan" for IPv4 and "wan6" for IPv6.
func (d device) wan(ctx context.Context) ([]router.WAN, error) {
	n, err := d.network(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.WAN
	for _, i := range n.ifaces {
		z, _ := n.zoneOf(i)
		if !z.isWAN() {
			continue
		}
		up := i.Up
		w := router.WAN{Name: i.Name, Enabled: i.Autostart, Up: &up, Encapsulation: i.Proto, VLAN: vlanOf(i.Device),
			NAT: z.masquerade && i.Proto != "dhcpv6"} // masq is only for IPv4
		if len(i.IPv4) > 0 {
			w.IP = i.IPv4[0].Address
		}
		for _, a := range i.IPv6 {
			w.IPv6 = append(w.IPv6, a.Address)
		}
		out = append(out, w)
	}
	return out, nil
}

// vlanOf returns the VLAN in the name of a device such as "eth1.20", or 0.
func vlanOf(device string) int {
	_, id, _ := strings.Cut(device, ".")
	n, _ := strconv.Atoi(id)
	return n
}
