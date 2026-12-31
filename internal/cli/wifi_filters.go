package cli

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickFilters(r *router.Router) router.Lister[router.WiFiFilter] { return r.WiFi.Filters }

func filterKind(band router.Band) kind[router.WiFiFilter] {
	return kind[router.WiFiFilter]{
		noun: "network",
		pick: pickFilters,
		keys: func(f router.WiFiFilter) []string {
			if band != "" && f.Band != band {
				return nil
			}
			return []string{f.Network, f.SSID}
		},
		describe: func(f router.WiFiFilter) string {
			return fmt.Sprintf("%s (%s): filter %s", f.SSID, f.Band, f.Mode)
		},
	}
}

var filterDeviceKind = kind[router.WiFiFilterDevice]{
	noun: "device",
	pick: func(r *router.Router) router.Lister[router.WiFiFilterDevice] { return r.WiFi.FilterDevices },
	describe: func(d router.WiFiFilterDevice) string {
		return fmt.Sprintf("%s in the filter of %s (%s)", d.MAC, d.SSID, d.Band)
	},
}

func (a *app) wifiFilterCmd() *cobra.Command {
	cmd := listCmd(a, "filter", "Choose which devices can join a network, by MAC address", pickFilters, func(v []router.WiFiFilter) [][]string {
		rows := [][]string{{"NETWORK", "SSID", "BAND", "MODE"}}
		for _, f := range v {
			rows = append(rows, []string{f.Network, f.SSID, string(f.Band), string(f.Mode)})
		}
		return rows
	})
	cmd.Long = `Choose which devices can join a network, by MAC address.

Each network has a list of devices and a mode: allow lets only them join, deny
keeps them out, and off ignores the list. If two bands share a name, each one has
its own list. This is no protection, as a device can lie about its address, and
phones use a different one for each network.`
	cmd.Example = `  router-admin wifi filter add Home 01:23:45:67:89:ab --band 5
  router-admin wifi filter mode Home deny --band 5`
	cmd.AddCommand(
		listCmd(a, "devices", "List the devices of all filters", filterDeviceKind.pick, func(v []router.WiFiFilterDevice) [][]string {
			rows := [][]string{{"NETWORK", "SSID", "BAND", "MAC"}}
			for _, d := range v {
				rows = append(rows, []string{d.Network, d.SSID, string(d.Band), d.MAC})
			}
			return rows
		}),
		a.wifiFilterModeCmd(),
		a.wifiFilterAddCmd(),
		a.wifiFilterRemoveCmd(),
	)
	return cmd
}

func (a *app) wifiFilterModeCmd() *cobra.Command {
	var (
		w    writeFlags
		band bandFlag
	)
	cmd := &cobra.Command{
		Use: "mode <ssid or id> <allow|deny|off>", Short: "Turn the filter of a network on or off", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode := router.FilterMode(strings.ToLower(args[1]))
			if !slices.Contains([]router.FilterMode{router.FilterAllow, router.FilterDeny, router.FilterOff}, mode) {
				return fmt.Errorf("%q is not a mode: use allow, deny or off", args[1])
			}
			return replaceItem(a, cmd, w, filterKind(band.band), args[0], func(f *router.WiFiFilter) error {
				f.Mode = mode
				return nil
			})
		},
	}
	band.register(cmd, oneNetwork)
	return w.register(cmd)
}

func parseWiFiMAC(s string) (string, error) {
	hw, err := net.ParseMAC(s)
	if err != nil {
		return "", fmt.Errorf("%q is not a MAC address", s)
	}
	return hw.String(), nil
}

func (a *app) wifiFilterAddCmd() *cobra.Command {
	var (
		w    writeFlags
		band bandFlag
	)
	cmd := &cobra.Command{
		Use: "add <ssid or id> <mac>", Short: "Add a device to the list of a network", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			mac, err := parseWiFiMAC(args[1])
			if err != nil {
				return err
			}
			var filters router.Lister[router.WiFiFilter]
			k := filterDeviceKind
			k.pick = func(r *router.Router) router.Lister[router.WiFiFilterDevice] {
				filters = pickFilters(r)
				return r.WiFi.FilterDevices
			}
			return editItems(a, cmd, w, k, func([]router.WiFiFilterDevice) (e router.Edit[router.WiFiFilterDevice], err error) {
				ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
				defer cancel()
				all, err := router.List(ctx, filters)
				if err != nil {
					return e, err
				}
				f, err := filterKind(band.band).find(all, args[0])
				e.After = &router.WiFiFilterDevice{Network: f.Network, SSID: f.SSID, Band: f.Band, MAC: mac}
				return e, err
			})
		},
	}
	band.register(cmd, oneNetwork)
	return w.register(cmd)
}

func (a *app) wifiFilterRemoveCmd() *cobra.Command {
	var (
		w    writeFlags
		band bandFlag
	)
	cmd := &cobra.Command{
		Use: "rm <ssid or id> <mac>", Short: "Remove a device from the list of a network", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			mac, err := parseWiFiMAC(args[1])
			if err != nil {
				return err
			}
			k := filterDeviceKind
			k.keys = func(d router.WiFiFilterDevice) []string {
				if d.MAC != mac || band.band != "" && d.Band != band.band {
					return nil
				}
				return []string{d.Network, d.SSID}
			}
			return editItems(a, cmd, w, k, func(items []router.WiFiFilterDevice) (router.Edit[router.WiFiFilterDevice], error) {
				d, err := k.find(items, args[0])
				if err != nil {
					err = fmt.Errorf("%s in the filter: %w", mac, err)
				}
				return router.Edit[router.WiFiFilterDevice]{Before: &d}, err
			})
		},
	}
	band.register(cmd, oneNetwork)
	return w.register(cmd)
}
