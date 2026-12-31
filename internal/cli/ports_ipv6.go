package cli

import (
	"fmt"
	"net/netip"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var ipv6PortKind = kind[router.IPv6Port]{
	noun: "rule",
	pick: pickIPv6Ports,
	keys: func(r router.IPv6Port) []string { return []string{r.ID, r.Name} },
	describe: func(r router.IPv6Port) string {
		return fmt.Sprintf("%s: %s %s port %s of %s, %s", r.Name, r.Action, r.Protocol, ipv6PortText(r), ipv6TargetText(r), enabledText(r.Enabled))
	},
}

func pickIPv6Ports(r *router.Router) router.Lister[router.IPv6Port] { return r.Security.IPv6Ports }

func (a *app) portsIPv6Cmd() *cobra.Command {
	cmd := listCmd(a, "ipv6", "List and change the ports of devices open over IPv6", pickIPv6Ports, ipv6PortTable)
	cmd.AddCommand(a.portIPv6AddCmd(), a.portIPv6EditCmd(), removeCmd(a, ipv6PortKind, "name or id"))
	cmd.AddCommand(toggleCmds(a, ipv6PortKind, "name or id", func(r *router.IPv6Port, on bool) { r.Enabled = on })...)
	return cmd
}

func ipv6PortText(r router.IPv6Port) string {
	if r.Ports == (router.PortRange{}) {
		return "any"
	}
	return r.Ports.String()
}

func ipv6TargetText(r router.IPv6Port) string {
	if !r.Target.IsValid() {
		return "every device"
	}
	return r.Target.String()
}

func ipv6PortTable(v []router.IPv6Port) [][]string {
	rows := [][]string{{"ID", "NAME", "ACTION", "PROTOCOL", "PORTS", "TARGET", "TRAFFIC", "ENABLED"}}
	for _, r := range v {
		scope := r.Scope
		if scope == "" {
			scope = "from the internet"
		}
		rows = append(rows, []string{r.ID, r.Name, string(r.Action), string(r.Protocol), ipv6PortText(r), ipv6TargetText(r), scope, yesNo(r.Enabled)})
	}
	return rows
}

type ipv6PortFlags struct{ name, protocol, target, port string }

func (f *ipv6PortFlags) register(cmd *cobra.Command, protocol string) {
	cmd.Flags().StringVar(&f.name, "name", "", "rule name")
	cmd.Flags().StringVar(&f.protocol, "protocol", protocol, "tcp, udp or both")
	cmd.Flags().StringVar(&f.target, "target", "", `public IPv6 address of the device, or "any" for all of them`)
	cmd.Flags().StringVar(&f.port, "port", "", "port or range to open, such as 443 or 7000-7010")
}

// apply sets on r the fields whose flags were given.
func (f *ipv6PortFlags) apply(cmd *cobra.Command, r *router.IPv6Port) (err error) {
	set := cmd.Flags().Changed
	if set("name") {
		r.Name = f.name
	}
	if set("protocol") || r.Protocol == "" {
		if r.Protocol, err = parseProtocol(f.protocol); err != nil {
			return err
		}
	}
	if set("port") {
		if r.Ports, err = parseRange(f.port); err != nil {
			return fmt.Errorf("--port: %w", err)
		}
	}
	if !set("target") {
		return nil
	}
	if f.target == "any" {
		r.Target = netip.Addr{}
	} else if r.Target, err = netip.ParseAddr(f.target); err != nil {
		return fmt.Errorf("--target: %q is not an IPv6 address or any", f.target)
	}
	return nil
}

func (a *app) portIPv6AddCmd() *cobra.Command {
	var (
		w        writeFlags
		f        ipv6PortFlags
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Open a port of a device to the internet", Args: cobra.NoArgs,
		Example: "  router-admin ports ipv6 add --name web --target 2001:db8::50 --port 443",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r := router.IPv6Port{Action: router.FirewallAllow, Enabled: !disabled}
			if err := f.apply(cmd, &r); err != nil {
				return err
			}
			return addItem(a, cmd, w, ipv6PortKind, r)
		},
	}
	f.register(cmd, "tcp")
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the rule turned off")
	for _, name := range []string{"name", "target", "port"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return w.register(cmd)
}

func (a *app) portIPv6EditCmd() *cobra.Command {
	var (
		w writeFlags
		f ipv6PortFlags
	)
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change the given fields of a rule", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, ipv6PortKind, args[0], func(r *router.IPv6Port) error { return f.apply(cmd, r) })
		},
	}
	f.register(cmd, "")
	cmd.MarkFlagsOneRequired("name", "protocol", "target", "port")
	return w.register(cmd)
}
