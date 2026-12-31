package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickNAT(r *router.Router) router.Reader[router.NATSettings] { return r.NAT.Settings }

func (a *app) natCmd() *cobra.Command {
	cmd := getCmd(a, "nat", "Show and change NAT settings", pickNAT, natTable)
	cmd.AddCommand(a.natSetCmd(), a.sipALGCmd())
	return cmd
}

func natTable(s router.NATSettings) [][]string { return [][]string{{"Loopback", onOff(s.Loopback)}} }

func (a *app) natSetCmd() *cobra.Command {
	var (
		w        writeFlags
		loopback string
	)
	cmd := &cobra.Command{
		Use: "set", Short: "Change NAT settings", Args: cobra.NoArgs,
		Example: "  router-admin nat set --loopback on",
		RunE: func(cmd *cobra.Command, _ []string) error {
			on := loopback == "on"
			if !on && loopback != "off" {
				return fmt.Errorf("--loopback: %q is not on or off", loopback)
			}
			return editSetting(a, cmd, w, pickNAT,
				func(v router.NATSettings) string { return "NAT loopback: " + onOff(v.Loopback) },
				func(v *router.NATSettings) error {
					v.Loopback = on
					return nil
				})
		},
	}
	cmd.Flags().StringVar(&loopback, "loopback", "", "on or off: let devices at home use the public address of a forwarded port")
	_ = cmd.MarkFlagRequired("loopback")
	return w.register(cmd)
}
