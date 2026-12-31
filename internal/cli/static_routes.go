package cli

import (
	"fmt"
	"net/netip"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var staticRouteKind = kind[router.StaticRoute]{
	noun: "static route",
	pick: pickStaticRoutes,
	keys: func(r router.StaticRoute) []string { return []string{r.ID, r.Destination.String()} },
	describe: func(r router.StaticRoute) string {
		s := r.Destination.String()
		if r.Gateway.IsValid() {
			s += " via " + r.Gateway.String()
		}
		return fmt.Sprintf("%s on %s, metric %d", s, r.Interface, r.Metric)
	},
}

func pickStaticRoutes(r *router.Router) router.Lister[router.StaticRoute] {
	return r.Network.StaticRoutes
}

// staticRouteCmds are the subcommands of routes that deal with static ones.
func (a *app) staticRouteCmds() []*cobra.Command {
	return []*cobra.Command{
		listCmd(a, "static", "List static routes, IPv4 and IPv6", pickStaticRoutes, staticRouteTable),
		a.staticRouteAddCmd(),
		a.staticRouteEditCmd(),
		removeCmd(a, staticRouteKind, "destination or id"),
	}
}

func staticRouteTable(v []router.StaticRoute) [][]string {
	rows := [][]string{{"ID", "DESTINATION", "GATEWAY", "INTERFACE", "METRIC"}}
	for _, r := range v {
		rows = append(rows, []string{r.ID, r.Destination.String(), addr(r.Gateway), r.Interface, strconv.Itoa(r.Metric)})
	}
	return rows
}

type staticRouteFlags struct {
	via, dev string
	metric   int
}

func (f *staticRouteFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.via, "via", "", "gateway, or none if the destination is directly connected")
	cmd.Flags().StringVar(&f.dev, "dev", "", "interface; a wrong one lists those of the router")
	cmd.Flags().IntVar(&f.metric, "metric", 0, "the route with the lowest wins, if the router supports it")
}

// apply sets on r the fields whose flags were given.
func (f *staticRouteFlags) apply(cmd *cobra.Command, r *router.StaticRoute) error {
	if cmd.Flags().Changed("via") {
		r.Gateway = netip.Addr{}
		if f.via != "none" {
			a, err := netip.ParseAddr(f.via)
			if err != nil {
				return fmt.Errorf("--via: %q is not an IP address", f.via)
			}
			r.Gateway = a
		}
	}
	if cmd.Flags().Changed("dev") {
		r.Interface = f.dev
	}
	if cmd.Flags().Changed("metric") {
		r.Metric = f.metric
	}
	return nil
}

// parseNetwork also takes a single address.
func parseNetwork(s string) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	n, err := netip.ParsePrefix(s)
	if err != nil {
		return n, fmt.Errorf("%q is not a network like 10.0.0.0/24", s)
	}
	return n, nil
}

func (a *app) staticRouteAddCmd() *cobra.Command {
	var (
		w writeFlags
		f staticRouteFlags
	)
	cmd := &cobra.Command{
		Use: "add <network>", Short: "Add a static route", Args: cobra.ExactArgs(1),
		Example: "  router-admin routes add 10.8.0.0/24 --via 192.168.1.50 --dev LAN",
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := parseNetwork(args[0])
			if err != nil {
				return err
			}
			r := router.StaticRoute{Destination: n}
			if err := f.apply(cmd, &r); err != nil {
				return err
			}
			return addItem(a, cmd, w, staticRouteKind, r)
		},
	}
	f.register(cmd)
	return w.register(cmd)
}

func (a *app) staticRouteEditCmd() *cobra.Command {
	var (
		w  writeFlags
		f  staticRouteFlags
		to string
	)
	cmd := &cobra.Command{
		Use: "edit <destination or id>", Short: "Change a static route", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, staticRouteKind, args[0], func(r *router.StaticRoute) (err error) {
				if cmd.Flags().Changed("to") {
					if r.Destination, err = parseNetwork(to); err != nil {
						return fmt.Errorf("--to: %w", err)
					}
				}
				return f.apply(cmd, r)
			})
		},
	}
	f.register(cmd)
	cmd.Flags().StringVar(&to, "to", "", "destination network")
	cmd.MarkFlagsOneRequired("to", "via", "dev", "metric")
	return w.register(cmd)
}
