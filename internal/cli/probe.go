package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) pingCmd() *cobra.Command {
	return a.probeCmd("ping", "Ping a host from the router",
		func(r *router.Router) router.Action[router.Probe, string] { return r.System.Ping })
}

func (a *app) tracerouteCmd() *cobra.Command {
	cmd := a.probeCmd("traceroute", "Show the route from the router to a host",
		func(r *router.Router) router.Action[router.Probe, string] { return r.System.Traceroute })
	cmd.Example = "  router-admin traceroute example.com --timeout 5m"
	return cmd
}

func (a *app) probeCmd(use, short string, pick func(*router.Router) router.Action[router.Probe, string]) *cobra.Command {
	var (
		w    writeFlags
		ipv6 bool
	)
	cmd := &cobra.Command{
		Use: use + " <host>", Short: short, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := router.CheckHost(args[0]); err != nil {
				return err
			}
			return runAction(a, cmd, w, action[router.Probe, string]{
				pick: pick,
				show: func(line string) string { return line },
			}, router.Probe{Host: args[0], IPv6: ipv6})
		},
	}
	cmd.Flags().BoolVarP(&ipv6, "ipv6", "6", false, "use IPv6 with a host name")
	w.registerUntested(cmd)
	return cmd
}
