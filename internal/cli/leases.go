package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var leaseKind = kind[router.StaticLease]{
	noun: "lease",
	pick: pickLeases,
	keys: func(l router.StaticLease) []string {
		keys := append([]string{l.ID, l.Name, l.DUID}, strings.Fields(l.MAC)...)
		if l.IP.IsValid() {
			keys = append(keys, l.IP.String())
		}
		return keys
	},
	describe: func(l router.StaticLease) string {
		gets := "has no reserved address"
		if l.IP.IsValid() {
			gets = "always gets " + l.IP.String()
		}
		return fmt.Sprintf("%s %s, %s", cmp.Or(l.MAC, l.DUID, l.Name), gets, enabledText(l.Enabled))
	},
	after: warnStaticDHCPOff,
}

func pickLeases(r *router.Router) router.Lister[router.StaticLease] { return r.Network.Leases }

// warnStaticDHCPOff explains why leases would have no effect.
func warnStaticDHCPOff(ctx context.Context, r *router.Router, msg io.Writer) {
	if r.Network.StaticDHCP == nil {
		return
	}
	if s, err := r.Network.StaticDHCP.Get(ctx); err == nil && !s.Enabled {
		fmt.Fprintln(msg, "Note: the router ignores all static leases until you run: router-admin leases switch on")
	}
}

func (a *app) leasesCmd() *cobra.Command {
	cmd := a.featureCmd("leases", "List and change static DHCP leases", func(ctx context.Context, r *router.Router, notes io.Writer) (any, [][]string, error) {
		v, err := router.List(ctx, pickLeases(r))
		if err != nil {
			return nil, nil, err
		}
		if v == nil {
			v = []router.StaticLease{}
		}
		warnStaticDHCPOff(ctx, r, notes)
		return v, leaseTable(v), nil
	})
	cmd.AddCommand(a.leaseAddCmd(), a.leaseEditCmd(), removeCmd(a, leaseKind, "mac, ip or id"), a.leaseSwitchCmd())
	cmd.AddCommand(toggleCmds(a, leaseKind, "mac, ip or id", func(l *router.StaticLease, on bool) { l.Enabled = on })...)
	return cmd
}

func leaseTable(v []router.StaticLease) [][]string {
	rows := [][]string{{"ID", "MAC", "IP", "ENABLED"}}
	names, duids := make([]string, len(v)), make([]string, len(v))
	for i, l := range v {
		names[i], duids[i] = l.Name, l.DUID
		rows = append(rows, []string{l.ID, dash(l.MAC), addr(l.IP), yesNo(l.Enabled)})
	}
	return withColumn(withColumn(rows, "NAME", names), "DUID", duids)
}

type leaseFlags struct{ mac, ip string }

func (f *leaseFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.mac, "mac", "", "MAC address of the device")
	cmd.Flags().StringVar(&f.ip, "ip", "", "IP address to reserve, within the DHCP range")
}

// apply sets on l the fields whose flags were given.
func (f *leaseFlags) apply(cmd *cobra.Command, l *router.StaticLease) (err error) {
	if cmd.Flags().Changed("mac") {
		hw, err := net.ParseMAC(f.mac)
		if err != nil {
			return fmt.Errorf("--mac: %q is not a MAC address", f.mac)
		}
		l.MAC = hw.String()
	}
	if cmd.Flags().Changed("ip") {
		if l.IP, err = netip.ParseAddr(f.ip); err != nil {
			return fmt.Errorf("--ip: %q is not an IP address", f.ip)
		}
	}
	return nil
}

func (a *app) leaseAddCmd() *cobra.Command {
	var (
		w        writeFlags
		f        leaseFlags
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Reserve an IP address for a device", Args: cobra.NoArgs,
		Example: "  router-admin leases add --mac 01:23:45:67:89:ab --ip 192.168.1.50",
		RunE: func(cmd *cobra.Command, _ []string) error {
			l := router.StaticLease{Enabled: !disabled}
			if err := f.apply(cmd, &l); err != nil {
				return err
			}
			return addItem(a, cmd, w, leaseKind, l)
		},
	}
	f.register(cmd)
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the lease turned off")
	_ = cmd.MarkFlagRequired("mac")
	_ = cmd.MarkFlagRequired("ip")
	return w.register(cmd)
}

func (a *app) leaseEditCmd() *cobra.Command {
	var (
		w writeFlags
		f leaseFlags
	)
	cmd := &cobra.Command{
		Use: "edit <mac, ip or id>", Short: "Change the device or address of a lease", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, leaseKind, args[0], func(l *router.StaticLease) error { return f.apply(cmd, l) })
		},
	}
	f.register(cmd)
	cmd.MarkFlagsOneRequired("mac", "ip")
	return w.register(cmd)
}

func (a *app) leaseSwitchCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "switch <on|off>", Short: "Make the router honour or ignore all static leases",
		Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs), ValidArgs: []string{"on", "off"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return editSetting(a, cmd, w, func(r *router.Router) router.Reader[router.StaticDHCP] { return r.Network.StaticDHCP },
				func(v router.StaticDHCP) string { return "static leases: " + onOff(v.Enabled) },
				func(v *router.StaticDHCP) error {
					v.Enabled = args[0] == "on"
					return nil
				})
		},
	})
}
