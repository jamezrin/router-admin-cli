package cli

import (
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var portKind = kind[router.PortForward]{
	noun: "rule",
	pick: func(r *router.Router) router.Lister[router.PortForward] { return r.NAT.Forwards },
	keys: func(r router.PortForward) []string { return []string{r.ID, r.Name} },
	describe: func(r router.PortForward) string {
		text := fmt.Sprintf("%s: %s %s -> %s port %s, %s", r.Name, r.Protocol, r.External, r.Target, r.Internal, enabledText(r.Enabled))
		if r.Restriction != "" {
			text += ", " + r.Restriction
		}
		return text
	},
}

func (a *app) portsCmd() *cobra.Command {
	cmd := listCmd(a, "ports", "List and change port forwarding rules", portKind.pick, forwardTable)
	cmd.AddCommand(a.portAddCmd(), a.portEditCmd(), a.portsIPv6Cmd(), a.triggersCmd(), removeCmd(a, portKind, "name or id"))
	cmd.AddCommand(toggleCmds(a, portKind, "name or id", func(r *router.PortForward, on bool) { r.Enabled = on })...)
	return cmd
}

func forwardTable(v []router.PortForward) [][]string {
	rows := [][]string{{"ID", "NAME", "PROTOCOL", "EXTERNAL", "TARGET", "INTERNAL", "ENABLED"}}
	restrictions, upnp := make([]string, len(v)), make([]string, len(v))
	for i, f := range v {
		restrictions[i] = f.Restriction
		if f.UPnP {
			upnp[i] = "yes"
		}
		rows = append(rows, []string{f.ID, f.Name, string(f.Protocol), f.External.String(), addr(f.Target), f.Internal.String(), yesNo(f.Enabled)})
	}
	return withColumn(withColumn(rows, "UPNP", upnp), "RESTRICTION", restrictions)
}

// ruleFlags describe a rule on the command line.
type ruleFlags struct {
	name, protocol, target, external, internal string
}

func (f *ruleFlags) register(cmd *cobra.Command, protocol string) {
	cmd.Flags().StringVar(&f.name, "name", "", "rule name")
	cmd.Flags().StringVar(&f.protocol, "protocol", protocol, "tcp, udp or both")
	cmd.Flags().StringVar(&f.target, "target", "", "IP address of the device that receives the traffic")
	cmd.Flags().StringVar(&f.external, "external", "", "port or range open to the internet, such as 443 or 7000-7010")
	cmd.Flags().StringVar(&f.internal, "internal", "", "port or range on the device (default: same as external)")
}

// apply sets on r the fields whose flags were given.
func (f *ruleFlags) apply(cmd *cobra.Command, r *router.PortForward) (err error) {
	set := cmd.Flags().Changed
	if set("name") {
		r.Name = f.name
	}
	if set("protocol") || r.Protocol == "" {
		if r.Protocol, err = parseProtocol(f.protocol); err != nil {
			return fmt.Errorf("--protocol: %w", err)
		}
	}
	if set("target") {
		if r.Target, err = netip.ParseAddr(f.target); err != nil {
			return fmt.Errorf("--target: %q is not an IP address", f.target)
		}
	}
	if set("external") {
		mirrored := r.Internal == r.External
		if r.External, err = parseRange(f.external); err != nil {
			return fmt.Errorf("--external: %w", err)
		}
		if mirrored {
			r.Internal = r.External
		}
	}
	if set("internal") {
		if r.Internal, err = parseRange(f.internal); err != nil {
			return fmt.Errorf("--internal: %w", err)
		}
		// A single port stands for the start of a range as long as the external one.
		if last := int(r.Internal.From) + r.External.Len() - 1; r.Internal.Len() == 1 && last <= math.MaxUint16 {
			r.Internal.To = uint16(last)
		}
	}
	return nil
}

func (a *app) portAddCmd() *cobra.Command {
	var (
		w        writeFlags
		f        ruleFlags
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a rule", Args: cobra.NoArgs,
		Example: "  router-admin ports add --name web --target 192.168.1.50 --external 443 --internal 8443",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r := router.PortForward{Enabled: !disabled}
			if err := f.apply(cmd, &r); err != nil {
				return err
			}
			return addItem(a, cmd, w, portKind, r)
		},
	}
	f.register(cmd, "tcp")
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the rule turned off")
	for _, name := range []string{"name", "target", "external"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return w.register(cmd)
}

func (a *app) portEditCmd() *cobra.Command {
	var (
		w writeFlags
		f ruleFlags
	)
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change the given fields of a rule", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, portKind, args[0], func(r *router.PortForward) error { return f.apply(cmd, r) })
		},
	}
	f.register(cmd, "")
	cmd.MarkFlagsOneRequired("name", "protocol", "target", "external", "internal")
	return w.register(cmd)
}

func parseProtocol(s string) (router.Protocol, error) {
	switch strings.ToLower(s) {
	case "tcp":
		return router.TCP, nil
	case "udp":
		return router.UDP, nil
	case "both", "tcp+udp":
		return router.TCPUDP, nil
	}
	return "", fmt.Errorf("%q is not tcp, udp or both", s)
}

func parseRange(s string) (router.PortRange, error) {
	from, to, ranged := strings.Cut(s, "-")
	if !ranged {
		to = from
	}
	a, err1 := strconv.ParseUint(from, 10, 16)
	b, err2 := strconv.ParseUint(to, 10, 16)
	r := router.PortRange{From: uint16(a), To: uint16(b)}
	if err1 != nil || err2 != nil || !r.Valid() {
		return router.PortRange{}, fmt.Errorf("%q is not a port or range", s)
	}
	return r, nil
}
