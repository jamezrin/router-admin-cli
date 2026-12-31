package openwrt

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	lanName = "lan"
	// The defaults of the DHCP server.
	defaultPoolStart = 100
	defaultPoolSize  = 150
)

// lan describes the network called "lan", or else the first local one, and
// gives the others in it. Those that are down have no address, and are left out.
func (d device) lan(ctx context.Context) (router.LAN, error) {
	n, err := d.network(ctx)
	if err != nil {
		return router.LAN{}, err
	}
	servers, err := d.sections(ctx, "dhcp", "dhcp")
	if err != nil {
		return router.LAN{}, err
	}
	var lans []router.LAN
	for _, i := range n.ifaces {
		if !n.isLAN(i) {
			continue
		}
		l, err := describeLAN(i, servers)
		if err != nil {
			return router.LAN{}, fmt.Errorf("network %s: %w", i.Name, err)
		}
		if i.Name == lanName {
			lans = slices.Insert(lans, 0, l)
		} else {
			lans = append(lans, l)
		}
	}
	if len(lans) == 0 {
		return router.LAN{}, errors.New("the router has no local network with an IPv4 address")
	}
	main := lans[0]
	if len(lans) > 1 {
		main.Others = lans[1:]
	}
	return main, nil
}

// describeLAN takes the settings of all the DHCP servers.
func describeLAN(i iface, servers []section) (l router.LAN, err error) {
	p := i.IPv4[0].prefix()
	l = router.LAN{Name: i.Name, IP: p.Addr(), Netmask: netmask(p)}
	for _, s := range servers {
		if s.get("interface") == i.Name && servesDHCP(s) {
			l.DHCP = true
			l.PoolStart, l.PoolEnd, err = pool(s, p)
			l.DNS = announcedDNS(s)
		}
	}
	return l, err
}

func servesDHCP(s section) bool {
	return !s.on("ignore", false) && s.get("dhcpv4") != "disabled"
}

// pool computes the addresses to give out. The configuration has the position of
// the first one in the network and how many there are.
func pool(s section, p netip.Prefix) (first, last netip.Addr, err error) {
	start, size := uint64(defaultPoolStart), uint64(defaultPoolSize)
	for option, n := range map[string]*uint64{"start": &start, "limit": &size} {
		if v := s.get(option); v != "" {
			if *n, err = strconv.ParseUint(v, 10, 32); err != nil {
				return first, last, fmt.Errorf("DHCP %s is %q, not a number", option, v)
			}
		}
	}
	base, end := uint64(toUint(p.Masked().Addr())), uint64(toUint(broadcast(p)))-1
	from := min(base+start, end)
	to := min(max(from+size, from+1)-1, end)
	return fromUint(uint32(from)), fromUint(uint32(to)), nil
}

// announcedDNS returns the DNS servers that devices are told to use. If there
// are none, they use the router.
func announcedDNS(s section) (out []netip.Addr) {
	for _, o := range s.options["dhcp_option"].words() {
		code, servers, _ := strings.Cut(o, ",")
		if code != "6" && code != "option:dns-server" {
			continue
		}
		for v := range strings.SplitSeq(servers, ",") {
			if a, err := netip.ParseAddr(v); err == nil {
				out = append(out, a)
			}
		}
	}
	return out
}
