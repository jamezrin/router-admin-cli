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
	if o := s.Optical; o != nil {
		rows = append(rows,
			[]string{"Fibre uptime", uptime(o.UptimeSeconds)},
			[]string{"Fibre power", fmt.Sprintf("rx %.2f dBm, tx %.2f dBm", o.RxPowerDBm, o.TxPowerDBm)},
			[]string{"Fibre module", fmt.Sprintf("%.1f °C, %.2f V", o.TemperatureC, o.VoltageV)})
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
