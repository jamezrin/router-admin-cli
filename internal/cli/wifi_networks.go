package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) wifiNetworksCmd() *cobra.Command {
	return listCmd(a, "networks", "List WiFi networks (keys are never shown)",
		func(r *router.Router) router.Lister[router.WiFiNetwork] { return r.WiFi.Networks }, networkTable)
}

func networkTable(v []router.WiFiNetwork) [][]string {
	rows := [][]string{{"ID", "SSID", "BAND", "ENABLED", "SECURITY"}}
	for _, n := range v {
		rows = append(rows, []string{n.ID, n.SSID, string(n.Band), yesNo(n.Enabled), n.Security})
	}
	return rows
}
