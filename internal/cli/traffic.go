package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) trafficCmd() *cobra.Command {
	cmd := listCmd(a, "traffic", "Show bytes sent and received per interface",
		func(r *router.Router) router.Lister[router.Traffic] { return r.Network.Traffic }, trafficTable)
	cmd.AddCommand(a.sessionsCmd())
	return cmd
}

func trafficTable(v []router.Traffic) [][]string {
	rows := [][]string{{"INTERFACE", "SENT", "RECEIVED"}}
	for _, t := range v {
		rows = append(rows, []string{t.Interface, formatBytes(t.SentBytes), formatBytes(t.ReceivedBytes)})
	}
	return rows
}
