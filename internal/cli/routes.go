package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) routesCmd() *cobra.Command {
	cmd := listCmd(a, "routes", "List the active routes",
		func(r *router.Router) router.Lister[router.Route] { return r.Network.Routes }, routeTable)
	cmd.AddCommand(a.staticRouteCmds()...)
	return cmd
}

func routeTable(v []router.Route) [][]string {
	rows := [][]string{{"DESTINATION", "NETMASK", "GATEWAY", "INTERFACE"}}
	for _, r := range v {
		rows = append(rows, []string{addr(r.Destination), addr(r.Netmask), addr(r.Gateway), r.Interface})
	}
	return rows
}
