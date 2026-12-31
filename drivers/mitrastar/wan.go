package mitrastar

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const wanPage = "broadband.cgi"

var wanUpDownRe = regexp.MustCompile(`wan_up_down\(\d+,\d+,\d+,\d+,([01])\)`)

func (d device) wan(ctx context.Context) ([]router.WAN, error) {
	p, err := d.page(ctx, wanPage)
	if err != nil {
		return nil, err
	}
	var out []router.WAN
	for i := 1; p.has(fmt.Sprintf("MLG_GPONWanName_%d", i)); i++ {
		id := func(field string) string { return fmt.Sprintf("MLG_GPONWan%s_%d", field, i) }
		// "6/1" is VLAN 6 with 802.1p priority 1.
		vlan, _, _ := strings.Cut(p.text(id("VID")), "/")
		c := router.WAN{
			Name:          p.text(id("Name")),
			Enabled:       p.checked(id("Active_CheckBox")),
			Encapsulation: p.text(id("ENCAP")),
			VLAN:          p.atoi(id("VID"), vlan),
			NAT:           p.text(id("NAT")) == "Enable",
			IP:            optionalAddr(p.text(id("IP"))),
		}
		// The button does the opposite of the current state: 1 disconnects. Those
		// with a fixed address have none.
		onclick, _ := p.byID(fmt.Sprintf("GPON_Button%d", i)).Attr("onclick")
		if m := wanUpDownRe.FindStringSubmatch(onclick); m != nil {
			up := m[1] == "1"
			c.Up = &up
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		p.fail("no WAN connections found")
	}
	return out, p.err
}
