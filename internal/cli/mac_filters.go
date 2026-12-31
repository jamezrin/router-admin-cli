package cli

import (
	"context"
	"fmt"
	"io"
	"net"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var macFilterKind = kind[router.MACFilter]{
	noun: "filter",
	pick: pickMACFilters,
	keys: func(f router.MACFilter) []string { return []string{f.ID, f.MAC} },
	describe: func(f router.MACFilter) string {
		return fmt.Sprintf("%s on %s, direction %s, %s", f.MAC, f.Interface, f.Direction, enabledText(f.Enabled))
	},
	after: explainFilterMode,
}

func pickMACFilters(r *router.Router) router.Lister[router.MACFilter] { return r.Security.MACFilters }

func pickMACFilterMode(r *router.Router) router.Reader[router.MACFilterMode] {
	return r.Security.MACFilterMode
}

var filterModeText = map[router.FilterMode]string{
	router.FilterOff:   "the filters have no effect",
	router.FilterDeny:  "the devices listed are blocked",
	router.FilterAllow: "only the devices listed have access, and all the others are blocked",
}

func describeFilterMode(m router.MACFilterMode) string {
	return fmt.Sprintf("filter mode: %s (%s)", m.Mode, filterModeText[m.Mode])
}

// explainFilterMode says what the list means, as filters do not tell.
func explainFilterMode(ctx context.Context, r *router.Router, msg io.Writer) {
	if m, err := router.Get(ctx, pickMACFilterMode(r)); err == nil {
		fmt.Fprintf(msg, "Note: %s\n", describeFilterMode(m))
	}
}

func (a *app) macFiltersCmd() *cobra.Command {
	cmd := a.featureCmd("filters", "List and change the devices that the router blocks or allows", func(ctx context.Context, r *router.Router, notes io.Writer) (any, [][]string, error) {
		v, err := router.List(ctx, pickMACFilters(r))
		if err != nil {
			return nil, nil, err
		}
		if v == nil {
			v = []router.MACFilter{}
		}
		explainFilterMode(ctx, r, notes)
		return v, macFilterTable(v), nil
	})
	cmd.AddCommand(a.macFilterAddCmd(), a.macFilterEditCmd(), a.macFilterModeCmd(), removeCmd(a, macFilterKind, "mac or id"))
	cmd.AddCommand(toggleCmds(a, macFilterKind, "mac or id", func(f *router.MACFilter, on bool) { f.Enabled = on })...)
	return cmd
}

func macFilterTable(v []router.MACFilter) [][]string {
	rows := [][]string{{"ID", "MAC", "INTERFACE", "DIRECTION", "ENABLED"}}
	for _, f := range v {
		rows = append(rows, []string{f.ID, f.MAC, f.Interface, string(f.Direction), yesNo(f.Enabled)})
	}
	return rows
}

type macFilterFlags struct{ mac, iface, direction string }

func (f *macFilterFlags) register(cmd *cobra.Command, iface, direction string) {
	cmd.Flags().StringVar(&f.mac, "mac", "", "MAC address of the device")
	cmd.Flags().StringVar(&f.iface, "interface", iface, "interface of the router that the device uses")
	cmd.Flags().StringVar(&f.direction, "direction", direction, "in, out or both, from the point of view of the router")
}

// apply sets on v the fields whose flags were given or are still empty.
func (f *macFilterFlags) apply(cmd *cobra.Command, v *router.MACFilter) (err error) {
	set := cmd.Flags().Changed
	if set("mac") {
		if v.MAC, err = parseMAC("--mac", f.mac); err != nil {
			return err
		}
	}
	if set("interface") || v.Interface == "" {
		v.Interface = f.iface
	}
	if set("direction") || v.Direction == "" {
		v.Direction = router.FilterDirection(f.direction)
	}
	return nil
}

func parseMAC(flag, s string) (string, error) {
	hw, err := net.ParseMAC(s)
	if err != nil {
		return "", fmt.Errorf("%s: %q is not a MAC address", flag, s)
	}
	return hw.String(), nil
}

func (a *app) macFilterAddCmd() *cobra.Command {
	var (
		w        writeFlags
		f        macFilterFlags
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a device to the list", Args: cobra.NoArgs,
		Example: "  router-admin firewall filters add --mac 01:23:45:67:89:ab",
		RunE: func(cmd *cobra.Command, _ []string) error {
			v := router.MACFilter{Enabled: !disabled}
			if err := f.apply(cmd, &v); err != nil {
				return err
			}
			return addItem(a, cmd, w, macFilterKind, v)
		},
	}
	f.register(cmd, "LAN", string(router.FilterIn))
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the filter turned off")
	_ = cmd.MarkFlagRequired("mac")
	return w.register(cmd)
}

func (a *app) macFilterEditCmd() *cobra.Command {
	var (
		w writeFlags
		f macFilterFlags
	)
	cmd := &cobra.Command{
		Use: "edit <mac or id>", Short: "Change the given fields of a filter", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, macFilterKind, args[0], func(v *router.MACFilter) error { return f.apply(cmd, v) })
		},
	}
	f.register(cmd, "", "")
	cmd.MarkFlagsOneRequired("mac", "interface", "direction")
	return w.register(cmd)
}

func (a *app) macFilterModeCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "mode <off|deny|allow>", Short: "Ignore the list, block its devices, or block all the others",
		Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs), ValidArgs: []string{"off", "deny", "allow"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return editSetting(a, cmd, w, pickMACFilterMode, describeFilterMode, func(v *router.MACFilterMode) error {
				v.Mode = router.FilterMode(args[0])
				return nil
			})
		},
	})
}
