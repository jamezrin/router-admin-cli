package mitrastar

import (
	"context"
	"regexp"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) lan(ctx context.Context) (router.LAN, error) {
	p, err := d.page(ctx, "sysinfo.cgi")
	if err != nil {
		return router.LAN{}, err
	}
	l := router.LAN{
		IP:      p.addr("lanIpAddr", p.jsVar("lanIpAddr")),
		Netmask: p.addr("lanSubnetMask", p.jsVar("lanSubnetMask")),
		DHCP:    p.jsVar("dhcpServer") == "Yes",
	}
	for _, name := range []string{"PrimaryDnsv4", "SecondDnsv4"} {
		if a := optionalAddr(p.jsVar(name)); a.IsValid() {
			l.DNS = append(l.DNS, a)
		}
	}
	if p.err != nil || !l.DHCP {
		return l, p.err
	}

	p, err = d.page(ctx, "lan_v4.cgi")
	if err != nil {
		return router.LAN{}, err
	}
	l.PoolStart = p.addr("StartIpv4", p.find(poolStartRe, "DHCP pool start"))
	size := p.atoi("poolcount", p.jsVar("poolcount"))
	l.PoolEnd = lastAddr(l.PoolStart, size)
	return l, p.err
}

var poolStartRe = regexp.MustCompile(`getElementById\("StartIpv4"\)\.value\s*=\s*['"]([^'"]*)`)
