package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickFirewall(r *router.Router) router.Reader[router.Firewall] { return r.Security.Firewall }

func pickDoS(r *router.Router) router.Reader[router.DoSProtection] { return r.Security.DoS }

func (a *app) firewallCmd() *cobra.Command {
	cmd := getCmd(a, "firewall", "Show and change the firewall", pickFirewall, func(v router.Firewall) [][]string {
		return [][]string{{"Firewall", onOff(v.Enabled)}}
	})
	describe := func(v router.Firewall) string { return "firewall: " + onOff(v.Enabled) }
	set := func(v *router.Firewall, on bool) { v.Enabled = on }
	cmd.AddCommand(
		switchCmd(a, "off", "Turn off the firewall, which exposes your network", pickFirewall, describe, set),
		switchCmd(a, "on", "Turn on the firewall", pickFirewall, describe, set),
		listCmd(a, "policies", "List what happens to traffic that no rule matches", func(r *router.Router) router.Lister[router.FirewallPolicy] { return r.Security.Policies }, policyTable),
		a.dosCmd(),
		a.macFiltersCmd(),
		a.firewallRulesCmd(),
	)
	return cmd
}

func policyTable(v []router.FirewallPolicy) [][]string {
	rows := [][]string{{"ID", "NAME", "IP", "INTERFACE", "DIRECTION", "DEFAULT", "RULES"}}
	for _, p := range v {
		rows = append(rows, []string{p.ID, p.Name, fmt.Sprintf("v%d", p.IPVersion), p.Interface, p.Direction, string(p.Action), strconv.Itoa(p.Rules)})
	}
	return rows
}

func describeDoS(v router.DoSProtection) string {
	return fmt.Sprintf("DoS protection: %s, at most %d TCP, %d UDP and %d ICMP packets per second, ICMP redirect %s, log %s",
		onOff(v.Enabled), v.TCP, v.UDP, v.ICMP, onOff(v.ICMPRedirect), onOff(v.Log))
}

func (a *app) dosCmd() *cobra.Command {
	cmd := getCmd(a, "dos", "Show and change the protection against floods of packets", pickDoS, func(v router.DoSProtection) [][]string {
		return [][]string{
			{"DoS protection", onOff(v.Enabled)},
			{"TCP packets/s", strconv.Itoa(v.TCP)},
			{"UDP packets/s", strconv.Itoa(v.UDP)},
			{"ICMP packets/s", strconv.Itoa(v.ICMP)},
			{"ICMP redirect", onOff(v.ICMPRedirect)},
			{"Log", onOff(v.Log)},
		}
	})
	set := func(v *router.DoSProtection, on bool) { v.Enabled = on }
	cmd.AddCommand(
		a.dosLimitsCmd(),
		switchCmd(a, "off", "Turn off the protection", pickDoS, describeDoS, set),
		switchCmd(a, "on", "Turn on the protection", pickDoS, describeDoS, set),
	)
	return cmd
}

func (a *app) dosLimitsCmd() *cobra.Command {
	var (
		w              writeFlags
		tcp, udp, icmp int
		redirect, log  bool
	)
	cmd := &cobra.Command{
		Use: "limits", Short: "Change the given limits of the protection", Args: cobra.NoArgs,
		Example: "  router-admin firewall dos limits --tcp 500 --log=false",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pickDoS, describeDoS, func(v *router.DoSProtection) error {
				set := cmd.Flags().Changed
				if set("tcp") {
					v.TCP = tcp
				}
				if set("udp") {
					v.UDP = udp
				}
				if set("icmp") {
					v.ICMP = icmp
				}
				if set("icmp-redirect") {
					v.ICMPRedirect = redirect
				}
				if set("log") {
					v.Log = log
				}
				return nil
			})
		},
	}
	cmd.Flags().IntVar(&tcp, "tcp", 0, "TCP packets per second")
	cmd.Flags().IntVar(&udp, "udp", 0, "UDP packets per second")
	cmd.Flags().IntVar(&icmp, "icmp", 0, "ICMP packets per second")
	cmd.Flags().BoolVar(&redirect, "icmp-redirect", false, "the router's ICMP redirect option")
	cmd.Flags().BoolVar(&log, "log", false, "log floods")
	cmd.MarkFlagsOneRequired("tcp", "udp", "icmp", "icmp-redirect", "log")
	return w.register(cmd)
}

// switchCmd builds a command, on or off, that turns on or off a setting.
func switchCmd[T any](a *app, use, short string, pick func(*router.Router) router.Reader[T], describe func(T) string, set func(*T, bool)) *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pick, describe, func(v *T) error {
				set(v, use == "on")
				return nil
			})
		},
	})
}
