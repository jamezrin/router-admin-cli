package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) wifiRadiosCmd() *cobra.Command {
	return listCmd(a, "radios", "Show the WiFi radios",
		func(r *router.Router) router.Lister[router.Radio] { return r.WiFi.Radios }, radioTable)
}

func radioTable(v []router.Radio) [][]string {
	rows := [][]string{{"NAME", "BAND", "ENABLED", "CHANNEL", "MODE", "MAC"}}
	for _, r := range v {
		channel := "-"
		if r.Channel != 0 {
			channel = strconv.Itoa(r.Channel)
		}
		rows = append(rows, []string{r.Name, string(r.Band), yesNo(r.Enabled), channel, dash(r.Mode), dash(r.MAC)})
	}
	return rows
}
