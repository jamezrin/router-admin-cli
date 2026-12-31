package mitrastar

import (
	"context"
	"fmt"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) clients(ctx context.Context) ([]router.Client, error) {
	p, err := d.page(ctx, "connection_table_list.cgi")
	if err != nil {
		return nil, err
	}
	if !p.has("MLG_MACAddress_ConnectionStatus") {
		p.fail("client table not found")
	}
	var out []router.Client
	for i := 1; p.has(fmt.Sprintf("MLG_MAC_Address_%d", i)); i++ {
		out = append(out, router.Client{
			Name: p.optional(fmt.Sprintf("MLG_HostName_%d", i)),
			MAC:  mac(p.text(fmt.Sprintf("MLG_MAC_Address_%d", i))),
			IP:   optionalAddr(p.text(fmt.Sprintf("MLG_IP_Address_%d", i))),
		})
	}
	return out, p.err
}
