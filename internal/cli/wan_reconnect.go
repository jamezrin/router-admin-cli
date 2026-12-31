package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) wanReconnectCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "reconnect [name]", Short: "Restart the Internet connection, for example to get another address", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := router.WANReconnect{Name: strings.Join(args, "")}
			return runAction(a, cmd, w, action[router.WANReconnect, router.WANReconnected]{
				pick: func(r *router.Router) router.Action[router.WANReconnect, router.WANReconnected] {
					return r.Network.WANReconnect
				},
				describe: func(in router.WANReconnect) string {
					if in.Name == "" {
						return "restart the Internet connection"
					}
					return "restart " + in.Name
				},
				show: func(v router.WANReconnected) string {
					if v.Before == v.After {
						return fmt.Sprintf("%s is back with the same address, %s", v.Name, v.After)
					}
					return fmt.Sprintf("%s is back: its address was %s and now is %s", v.Name, addr(v.Before), v.After)
				},
			}, in)
		},
	})
}
