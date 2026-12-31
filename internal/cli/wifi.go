package cli

import (
	"github.com/spf13/cobra"
)

func (a *app) wifiCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "wifi", Short: "WiFi radios, networks and stations"}
	cmd.AddCommand(
		a.wifiNetworksCmd(),
		a.wifiRadiosCmd(),
		a.wifiStationsCmd(),
	)
	return cmd
}
