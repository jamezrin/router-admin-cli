package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickNetworks(r *router.Router) router.Lister[router.WiFiNetwork] { return r.WiFi.Networks }

// networkKind finds networks of a band, or of any if it is empty, as the same
// name is often used on two.
func networkKind(band router.Band) kind[router.WiFiNetwork] {
	return kind[router.WiFiNetwork]{
		noun: "network",
		pick: pickNetworks,
		keys: func(n router.WiFiNetwork) []string {
			if band != "" && n.Band != band {
				return nil
			}
			return []string{n.ID, n.SSID}
		},
		describe: func(n router.WiFiNetwork) string {
			s := fmt.Sprintf("%s (%s): security %s, %s", n.SSID, n.Band, n.Security, enabledText(n.Enabled))
			if n.Hidden {
				s += ", hidden"
			}
			if n.Isolated {
				s += ", isolated"
			}
			return s
		},
	}
}

func (a *app) wifiNetworksCmd() *cobra.Command {
	return listCmd(a, "networks", "List WiFi networks (keys need --show-secrets and --json)", pickNetworks, networkTable)
}

func networkTable(v []router.WiFiNetwork) [][]string {
	rows := [][]string{{"ID", "SSID", "BAND", "ENABLED", "SECURITY", "HIDDEN", "ISOLATED"}}
	for _, n := range v {
		rows = append(rows, []string{n.ID, n.SSID, string(n.Band), yesNo(n.Enabled), n.Security, yesNo(n.Hidden), yesNo(n.Isolated)})
	}
	return rows
}

// bandFlag takes a band as people write it.
type bandFlag struct{ band router.Band }

func (f *bandFlag) register(cmd *cobra.Command, usage string) {
	cmd.Flags().Var(f, "band", usage+": 2.4, 5 or 6")
}

func (f *bandFlag) String() string { return strings.TrimSuffix(string(f.band), "GHz") }
func (f *bandFlag) Type() string   { return "band" }

func (f *bandFlag) Set(s string) error {
	b, ok := parseBand(s)
	if !ok {
		return fmt.Errorf("%q is not a band: use 2.4, 5 or 6", s)
	}
	f.band = b
	return nil
}

func parseBand(s string) (router.Band, bool) {
	b := router.Band(strings.TrimSuffix(strings.ToLower(s), "ghz") + "GHz")
	return b, b == router.Band24 || b == router.Band5 || b == router.Band6
}

const oneNetwork = "choose the network on this band, if two have the same name"

func (a *app) wifiSetCmd() *cobra.Command {
	var (
		w                writeFlags
		band             bandFlag
		key              secretFlag
		name, security   string
		hidden, isolated bool
		enable           bool
	)
	cmd := &cobra.Command{
		Use: "set <ssid or id>", Short: "Change the name, key or security of a WiFi network", Args: cobra.ExactArgs(1),
		Long: `Change the name, key or security of a WiFi network.

Each command changes one network. If two bands share a name, say which one with
--band and run it once for each. See the networks and their ids with
router-admin wifi networks. Some routers ignore changes to a network that is
off: add --enable to turn it on too.`,
		Example: `  router-admin wifi set Home --band 2.4 --name "New name" --key
  router-admin wifi set Guests --security wpa2+wpa3 --isolated
  router-admin wifi set Guests --hidden=false`,
		RunE: func(cmd *cobra.Command, args []string) error {
			newKey, givenKey, err := key.read(cmd)
			if err != nil {
				return err
			}
			changed := cmd.Flags().Changed
			return replaceItem(a, cmd, w, networkKind(band.band), args[0], func(n *router.WiFiNetwork) error {
				if changed("name") {
					n.SSID = name
				}
				if changed("security") {
					n.Security = strings.ToLower(security)
					if n.Security == router.SecurityOpen || n.Security == router.SecurityOWE || n.Security == router.SecurityOpenOWE {
						n.Key = router.Secret{}
					}
				}
				if givenKey {
					n.Key = newKey
				}
				if changed("hidden") {
					n.Hidden = hidden
				}
				if enable {
					n.Enabled = true
				}
				if changed("isolated") {
					n.Isolated = isolated
				}
				return nil
			})
		},
	}
	band.register(cmd, oneNetwork)
	key.register(cmd, "key", "the new key")
	cmd.Flags().StringVar(&name, "name", "", "new name (SSID)")
	cmd.Flags().StringVar(&security, "security", "", "such as wpa2, wpa2+wpa3, wpa3 or open")
	cmd.Flags().BoolVar(&enable, "enable", false, "turn the network on too")
	cmd.Flags().BoolVar(&hidden, "hidden", false, "do not announce the name")
	cmd.Flags().BoolVar(&isolated, "isolated", false, "keep its devices away from the others")
	cmd.MarkFlagsOneRequired("name", "key", "key-file", "security", "hidden", "isolated")
	return w.register(cmd)
}

func (a *app) wifiToggleCmds() []*cobra.Command {
	build := func(verb, short string, on bool) *cobra.Command {
		var (
			w    writeFlags
			band bandFlag
		)
		cmd := &cobra.Command{
			Use: verb + " <ssid or id>", Short: short + " a WiFi network", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return replaceItem(a, cmd, w, networkKind(band.band), args[0], func(n *router.WiFiNetwork) error {
					n.Enabled = on
					return nil
				})
			},
		}
		band.register(cmd, oneNetwork)
		return w.register(cmd)
	}
	return []*cobra.Command{build("enable", "Turn on", true), build("disable", "Turn off", false)}
}

// wifiKey is the output of the command that shows a key.
type wifiKey struct {
	SSID string        `json:"ssid"`
	Band router.Band   `json:"band"`
	Key  router.Secret `json:"key"`
}

func (a *app) wifiKeyCmd() *cobra.Command {
	var (
		band bandFlag
		show bool
	)
	cmd := &cobra.Command{
		Use: "key <ssid or id>", Short: "Show the key of a WiFi network, as dots without --show", Args: cobra.ExactArgs(1),
		Long: "Show the key of a WiFi network. It is only written out with --show.\nTo change it, use router-admin wifi set <ssid> --key",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.session(cmd, func(ctx context.Context, r *router.Router) error {
				v, err := router.List(ctx, pickNetworks(r))
				if err != nil {
					return err
				}
				n, err := networkKind(band.band).find(v, args[0])
				if err != nil {
					return err
				}
				if _, known := n.Key.Reveal(); !known {
					return fmt.Errorf("the router does not tell the key of %s", n.SSID)
				}
				a.showSecrets = a.showSecrets || show
				return a.printKey(cmd.OutOrStdout(), wifiKey{n.SSID, n.Band, n.Key})
			})
		},
	}
	band.register(cmd, oneNetwork)
	cmd.Flags().BoolVar(&show, "show", false, "write out the key")
	return cmd
}

func (a *app) printKey(w io.Writer, k wifiKey) error {
	k = reveal(a, k)
	return a.print(w, k, [][]string{{"SSID", "BAND", "KEY"}, {k.SSID, string(k.Band), cmp.Or(k.Key.String(), "none")}})
}
