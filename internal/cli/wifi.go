package cli

import (
	"github.com/spf13/cobra"
)

func (a *app) wifiCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "wifi", Short: "WiFi radios, networks and stations"}
	cmd.AddCommand(
		a.wifiFilterCmd(),
		a.wifiKeyCmd(),
		a.wifiNetworksCmd(),
		a.wifiRadioCmd(),
		a.wifiRadiosCmd(),
		a.wifiScheduleCmd(),
		a.wifiSetCmd(),
		a.wifiStationsCmd(),
		a.wifiWPSCmd(),
	)
	cmd.AddCommand(a.wifiToggleCmds()...)
	return cmd
}
