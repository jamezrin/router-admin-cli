package cli

import (
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) wanCmd() *cobra.Command {
	cmd := listCmd(a, "wan", "List and change WAN connections",
		func(r *router.Router) router.Lister[router.WAN] { return r.Network.WAN }, wanTable)
	cmd.AddCommand(a.wanShowCmd(), a.wanEditCmd(), a.wanReconnectCmd(), a.tunnelCmd())
	cmd.AddCommand(toggleCmds(a, wanKind, "name or id", func(c *router.WANConnection, on bool) { c.Enabled = on })...)
	return cmd
}

func wanTable(v []router.WAN) [][]string {
	rows := [][]string{{"NAME", "ENABLED", "UP", "TYPE", "VLAN", "NAT", "IP", "IPV6"}}
	for _, w := range v {
		up := "-"
		if w.Up != nil {
			up = yesNo(*w.Up)
		}
		v6 := make([]string, len(w.IPv6))
		for i, a := range w.IPv6 {
			v6[i] = a.String()
		}
		rows = append(rows, []string{w.Name, yesNo(w.Enabled), up, w.Encapsulation, strconv.Itoa(w.VLAN), yesNo(w.NAT), addr(w.IP), dash(strings.Join(v6, " "))})
	}
	return rows
}
