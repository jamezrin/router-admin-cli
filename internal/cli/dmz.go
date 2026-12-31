package cli

import (
	"fmt"
	"net/netip"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var dmzKind = settingKind[router.DMZ]{
	pick: func(r *router.Router) router.Reader[router.DMZ] { return r.NAT.DMZ },
	describe: func(d router.DMZ) string {
		return fmt.Sprintf("DMZ host of %s: %s", d.Interface, dmzHost(d))
	},
}

func (a *app) dmzCmd() *cobra.Command {
	cmd := getCmd(a, "dmz", "Show and change the DMZ host, which has every port exposed", dmzKind.pick, dmzTable)
	cmd.AddCommand(a.dmzSetCmd(), setCmd(a, "off", "Expose no device", dmzKind, func(d *router.DMZ) { d.Host = netip.Addr{} }))
	return cmd
}

func (a *app) dmzSetCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "set <ip>", Short: "Expose every port of a device to the Internet", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := netip.ParseAddr(args[0])
			if err != nil {
				return fmt.Errorf("%q is not an IP address", args[0])
			}
			return editSetting(a, cmd, w, dmzKind.pick, dmzKind.describe, func(d *router.DMZ) error {
				d.Host = host
				return nil
			})
		},
	})
}

func dmzTable(d router.DMZ) [][]string {
	return [][]string{{"Connection", d.Interface}, {"DMZ host", dmzHost(d)}}
}

func dmzHost(d router.DMZ) string {
	if !d.Host.IsValid() {
		return "none"
	}
	return d.Host.String()
}
