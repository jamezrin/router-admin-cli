package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) rebootCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "reboot", Short: "Restart the router and wait until it is back", Args: cobra.NoArgs,
		Long: `Restart the router and wait until it is back.

Ctrl-C stops the wait, not the restart.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAction(a, cmd, w, action[router.None, router.None]{
				pick:     func(r *router.Router) router.Action[router.None, router.None] { return r.System.Reboot },
				describe: func(router.None) string { return "restart the router" },
			}, router.None{})
		},
	})
}
