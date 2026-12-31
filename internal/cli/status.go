package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) statusCmd() *cobra.Command {
	return getCmd(a, "status", "Show model, firmware, load, fibre and port status",
		func(r *router.Router) router.Reader[router.Status] { return r.System.Status }, statusTable)
}

func statusTable(s router.Status) [][]string {
	rows := [][]string{
		{"Model", s.Model},
		{"Firmware", s.Firmware},
		{"Serial", dash(s.Serial)},
		{"MAC", dash(s.MAC)},
		{"Uptime", uptime(s.UptimeSeconds)},
	}
	if s.CPUPercent != nil {
		rows = append(rows, []string{"CPU", fmt.Sprintf("%d%%", *s.CPUPercent)})
	}
	if s.MemoryPercent != nil {
		rows = append(rows, []string{"Memory", fmt.Sprintf("%d%%", *s.MemoryPercent)})
	}
	if s.FibreUptimeSeconds != nil {
		rows = append(rows, []string{"Fibre uptime", uptime(*s.FibreUptimeSeconds)})
	}
	for _, p := range s.Ports {
		state := "down"
		if p.Up {
			state = strings.TrimSpace("up " + p.Rate)
		}
		rows = append(rows, []string{p.Name, state})
	}
	return rows
}

func (a *app) fibreCmd() *cobra.Command {
	return getCmd(a, "fibre", "Show the signal levels of the fibre",
		func(r *router.Router) router.Reader[router.Fibre] { return r.Network.Fibre },
		func(f router.Fibre) [][]string {
			return [][]string{
				{"Received power", fmt.Sprintf("%.2f dBm", f.RxPowerDBm)},
				{"Sent power", fmt.Sprintf("%.2f dBm", f.TxPowerDBm)},
				{"Temperature", fmt.Sprintf("%.1f °C", f.TemperatureC)},
				{"Voltage", fmt.Sprintf("%.2f V", f.VoltageV)},
			}
		})
}
