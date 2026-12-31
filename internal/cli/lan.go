package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) lanCmd() *cobra.Command {
	return getCmd(a, "lan", "Show LAN and DHCP settings",
		func(r *router.Router) router.Reader[router.LAN] { return r.Network.LAN }, lanTable)
}

func lanTable(l router.LAN) [][]string {
	dns := make([]string, len(l.DNS))
	for i, a := range l.DNS {
		dns[i] = a.String()
	}
	rows := [][]string{
		{"Router IP", addr(l.IP)},
		{"Netmask", addr(l.Netmask)},
		{"DNS", dash(strings.Join(dns, ", "))},
		{"DHCP", onOff(l.DHCP)},
	}
	if l.PoolStart.IsValid() {
		rows = append(rows, []string{"DHCP range", addr(l.PoolStart) + " - " + addr(l.PoolEnd)})
	}
	return rows
}
