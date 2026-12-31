package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) wifiStationsCmd() *cobra.Command {
	return listCmd(a, "stations", "List devices connected over WiFi",
		func(r *router.Router) router.Lister[router.Station] { return r.WiFi.Stations }, stationTable)
}

func stationTable(v []router.Station) [][]string {
	rows := [][]string{{"MAC", "IP", "SSID", "BAND", "RATE", "SIGNAL"}}
	for _, s := range v {
		rows = append(rows, []string{s.MAC, addr(s.IP), s.SSID, string(s.Band),
			fmt.Sprintf("%d Mbps", s.RateMbps), fmt.Sprintf("%d dBm", s.RSSIDBm)})
	}
	return rows
}
