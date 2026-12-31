package cli

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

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

func lanTable(l router.LAN) [][]string {
	dns := make([]string, len(l.DNS))
	for i, a := range l.DNS {
		dns[i] = a.String()
	}
	rows := [][]string{
		{"Router IP", addr(l.IP)},
		{"Netmask", addr(l.Netmask)},
		{"DNS", dash(strings.Join(dns, ", "))},
		{"DHCP", onOff(l.DHCP)},
	}
	if l.PoolStart.IsValid() {
		rows = append(rows, []string{"DHCP range", addr(l.PoolStart) + " - " + addr(l.PoolEnd)})
	}
	return rows
}

func wanTable(v []router.WAN) [][]string {
	rows := [][]string{{"NAME", "ENABLED", "TYPE", "VLAN", "NAT", "IP"}}
	for _, w := range v {
		rows = append(rows, []string{w.Name, yesNo(w.Enabled), w.Encapsulation, strconv.Itoa(w.VLAN), yesNo(w.NAT), addr(w.IP)})
	}
	return rows
}

func clientTable(v []router.Client) [][]string {
	rows := [][]string{{"NAME", "IP", "MAC"}}
	for _, c := range v {
		rows = append(rows, []string{dash(c.Name), addr(c.IP), c.MAC})
	}
	return rows
}

func leaseTable(v []router.StaticLease) [][]string {
	rows := [][]string{{"MAC", "IP", "ENABLED"}}
	for _, l := range v {
		rows = append(rows, []string{l.MAC, addr(l.IP), yesNo(l.Enabled)})
	}
	return rows
}

func trafficTable(v []router.Traffic) [][]string {
	rows := [][]string{{"INTERFACE", "SENT", "RECEIVED"}}
	for _, t := range v {
		rows = append(rows, []string{t.Interface, formatBytes(t.SentBytes), formatBytes(t.ReceivedBytes)})
	}
	return rows
}

func radioTable(v []router.Radio) [][]string {
	rows := [][]string{{"BAND", "ENABLED", "CHANNEL", "MODE", "MAC"}}
	for _, r := range v {
		channel := "-"
		if r.Channel != 0 {
			channel = strconv.Itoa(r.Channel)
		}
		rows = append(rows, []string{string(r.Band), yesNo(r.Enabled), channel, dash(r.Mode), dash(r.MAC)})
	}
	return rows
}

func networkTable(v []router.WiFiNetwork) [][]string {
	rows := [][]string{{"SSID", "BAND", "ENABLED", "SECURITY"}}
	for _, n := range v {
		rows = append(rows, []string{n.SSID, string(n.Band), yesNo(n.Enabled), n.Security})
	}
	return rows
}

func stationTable(v []router.Station) [][]string {
	rows := [][]string{{"MAC", "IP", "SSID", "BAND", "RATE", "SIGNAL"}}
	for _, s := range v {
		rows = append(rows, []string{s.MAC, addr(s.IP), s.SSID, string(s.Band),
			fmt.Sprintf("%d Mbps", s.RateMbps), fmt.Sprintf("%d dBm", s.RSSIDBm)})
	}
	return rows
}

func forwardTable(v []router.PortForward) [][]string {
	rows := [][]string{{"NAME", "PROTOCOL", "EXTERNAL", "TARGET", "INTERNAL", "ENABLED"}}
	for _, f := range v {
		rows = append(rows, []string{f.Name, f.Protocol, portRange(f.External), addr(f.Target), portRange(f.Internal), yesNo(f.Enabled)})
	}
	return rows
}

func portRange(r router.PortRange) string {
	if r.From == r.To {
		return strconv.Itoa(int(r.From))
	}
	return fmt.Sprintf("%d-%d", r.From, r.To)
}

func addr(a netip.Addr) string {
	if !a.IsValid() {
		return "-"
	}
	return a.String()
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func uptime(seconds int64) string {
	d := time.Duration(seconds) * time.Second
	return fmt.Sprintf("%dd %dh %dm", int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60)
}

func formatBytes(n uint64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	f, unit := float64(n), ""
	for _, unit = range []string{"kB", "MB", "GB", "TB"} {
		if f /= 1000; f < 1000 {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", f, unit)
}
