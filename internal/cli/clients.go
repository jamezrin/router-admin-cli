package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) clientsCmd() *cobra.Command {
	return listCmd(a, "clients", "List devices on the network",
		func(r *router.Router) router.Lister[router.Client] { return r.Network.Clients }, clientTable)
}

func clientTable(v []router.Client) [][]string {
	rows := [][]string{{"NAME", "IP", "MAC"}}
	for _, c := range v {
		rows = append(rows, []string{dash(c.Name), addr(c.IP), c.MAC})
	}
	return rows
}
