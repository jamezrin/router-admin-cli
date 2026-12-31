package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) clientsCmd() *cobra.Command {
	cmd := a.featureCmd("clients", "List and rename devices on the network", func(ctx context.Context, r *router.Router, notes io.Writer) (any, [][]string, error) {
		v, err := router.List(ctx, r.Network.Clients)
		if err != nil {
			return nil, nil, err
		}
		if v == nil {
			v = []router.Client{}
		}
		stations, err := router.List(ctx, r.WiFi.Stations)
		switch {
		case err == nil:
			router.Locate(v, stations)
		case !errors.Is(err, router.ErrUnsupported):
			fmt.Fprintf(notes, "Note: could not find out how devices are connected: %v\n", err)
		}
		return v, clientTable(v), nil
	})
	cmd.AddCommand(a.clientRenameCmd())
	return cmd
}

func clientTable(v []router.Client) [][]string {
	rows, links := [][]string{{"NAME", "IP", "MAC"}}, make([]string, len(v))
	for i, c := range v {
		rows = append(rows, []string{dash(c.Name), addr(c.IP), c.MAC})
		links[i] = strings.TrimSpace(string(c.Connection) + " " + string(c.Band))
	}
	return withColumn(rows, "CONNECTION", links)
}

func (a *app) clientRenameCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "rename <mac> <name>", Short: "Change the name that the router shows for a device", Args: cobra.ExactArgs(2),
		Example: "  router-admin clients rename 01:23:45:67:89:ab printer",
		RunE: func(cmd *cobra.Command, args []string) error {
			mac, err := net.ParseMAC(args[0])
			if err != nil {
				return fmt.Errorf("%q is not a MAC address", args[0])
			}
			return runAction(a, cmd, w, action[router.ClientName, router.None]{
				pick: func(r *router.Router) router.Action[router.ClientName, router.None] { return r.Network.RenameClient },
				describe: func(in router.ClientName) string {
					return in.MAC + " is called " + in.Name
				},
			}, router.ClientName{MAC: mac.String(), Name: args[1]})
		},
	})
}
