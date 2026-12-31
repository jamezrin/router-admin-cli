package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) wanCmd() *cobra.Command {
	return listCmd(a, "wan", "List WAN connections",
		func(r *router.Router) router.Lister[router.WAN] { return r.Network.WAN }, wanTable)
}

func wanTable(v []router.WAN) [][]string {
	rows := [][]string{{"NAME", "ENABLED", "TYPE", "VLAN", "NAT", "IP"}}
	for _, w := range v {
		rows = append(rows, []string{w.Name, yesNo(w.Enabled), w.Encapsulation, strconv.Itoa(w.VLAN), yesNo(w.NAT), addr(w.IP)})
	}
	return rows
}
