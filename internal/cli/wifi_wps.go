package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var wpsKind = kind[router.WPS]{
	noun:     "radio",
	pick:     pickWPS,
	keys:     func(w router.WPS) []string { return []string{string(w.Band), w.Radio} },
	describe: func(w router.WPS) string { return fmt.Sprintf("WPS on %s: %s", w.Band, onOff(w.Enabled)) },
}

func pickWPS(r *router.Router) router.Lister[router.WPS] { return r.WiFi.WPS }

func (a *app) wifiWPSCmd() *cobra.Command {
	cmd := listCmd(a, "wps", "Show and change WPS, which lets devices join with a button", pickWPS, func(v []router.WPS) [][]string {
		rows := [][]string{{"RADIO", "BAND", "ENABLED"}}
		for _, w := range v {
			rows = append(rows, []string{w.Radio, string(w.Band), yesNo(w.Enabled)})
		}
		return rows
	})
	cmd.Long = `Show and change WPS, which lets devices join with a button.

The PIN method of WPS is insecure, as the PIN can be guessed in hours. If you do
not use WPS, turn it off.`
	cmd.AddCommand(a.wifiWPSSwitchCmd("on", true), a.wifiWPSSwitchCmd("off", false), a.wifiWPSPairCmd())
	return cmd
}

func (a *app) wifiWPSSwitchCmd(verb string, on bool) *cobra.Command {
	var (
		w    writeFlags
		band bandFlag
	)
	cmd := &cobra.Command{
		Use: verb, Short: "Turn WPS " + verb + " on a band", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return replaceItem(a, cmd, w, wpsKind, string(band.band), func(v *router.WPS) error {
				v.Enabled = on
				return nil
			})
		},
	}
	band.register(cmd, "the band")
	_ = cmd.MarkFlagRequired("band")
	return w.register(cmd)
}

func (a *app) wifiWPSPairCmd() *cobra.Command {
	w, band := writeFlags{}, bandFlag{router.Band5}
	cmd := &cobra.Command{
		Use: "pair", Short: "Let a device join now, like the WPS button", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAction(a, cmd, w, action[router.WPSPairing, router.None]{
				pick: func(r *router.Router) router.Action[router.WPSPairing, router.None] { return r.WiFi.WPSPair },
				describe: func(p router.WPSPairing) string {
					return "start a WPS pairing on " + string(p.Band)
				},
			}, router.WPSPairing{Band: band.band})
		},
	}
	band.register(cmd, "the band")
	return w.register(cmd)
}
