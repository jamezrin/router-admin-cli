package mitrastar

import (
	"context"
	"fmt"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) wan(ctx context.Context) ([]router.WAN, error) {
	p, err := d.page(ctx, "broadband.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.WAN
	for i := 1; p.has(fmt.Sprintf("MLG_GPONWanName_%d", i)); i++ {
		id := func(field string) string { return fmt.Sprintf("MLG_GPONWan%s_%d", field, i) }
		// "6/1" is VLAN 6 with 802.1p priority 1.
		vlan, _, _ := strings.Cut(p.text(id("VID")), "/")
		out = append(out, router.WAN{
			Name:          p.text(id("Name")),
			Enabled:       p.checked(id("Active_CheckBox")),
			Encapsulation: p.text(id("ENCAP")),
			VLAN:          p.atoi(id("VID"), vlan),
			NAT:           p.text(id("NAT")) == "Enable",
			IP:            optionalAddr(p.text(id("IP"))),
		})
	}
	if len(out) == 0 {
		p.fail("no WAN connections found")
	}
	return out, p.err
}
