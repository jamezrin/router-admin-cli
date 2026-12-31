package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var radioKind = kind[router.Radio]{
	noun: "radio",
	pick: pickRadios,
	keys: func(r router.Radio) []string {
		return []string{r.Name, string(r.Band), strings.TrimSuffix(string(r.Band), "GHz")}
	},
	describe: func(r router.Radio) string {
		s := fmt.Sprintf("%s radio %s: channel %s", r.Band, enabledText(r.Enabled), channelText(r))
		if r.WidthMHz != 0 {
			s += fmt.Sprintf(", %d MHz wide", r.WidthMHz)
		}
		if r.Mode != "" {
			s += ", mode " + r.Mode
		}
		if r.TxPowerPercent != 0 {
			s += fmt.Sprintf(", %d%% power", r.TxPowerPercent)
		}
		return s
	},
}

func pickRadios(r *router.Router) router.Lister[router.Radio] { return r.WiFi.Radios }

func channelText(r router.Radio) string {
	switch {
	case r.AutoChannel && r.Channel != 0:
		return fmt.Sprintf("%d (auto)", r.Channel)
	case r.AutoChannel:
		return "auto"
	}
	return orDash(r.Channel, "")
}

// orDash formats a number that is 0 if unknown.
func orDash(n int, unit string) string {
	if n == 0 {
		return "-"
	}
	return strconv.Itoa(n) + unit
}

func (a *app) wifiRadiosCmd() *cobra.Command {
	return listCmd(a, "radios", "Show the WiFi radios", pickRadios, radioTable)
}

func radioTable(v []router.Radio) [][]string {
	rows := [][]string{{"NAME", "BAND", "ENABLED", "CHANNEL", "WIDTH", "MODE", "POWER", "MAC"}}
	for _, r := range v {
		rows = append(rows, []string{r.Name, string(r.Band), yesNo(r.Enabled), channelText(r), orDash(r.WidthMHz, " MHz"), dash(r.Mode), orDash(r.TxPowerPercent, "%"), dash(r.MAC)})
	}
	return rows
}

func (a *app) wifiRadioCmd() *cobra.Command {
	var (
		w               writeFlags
		channel, mode   string
		width, power    int
		enable, disable bool
	)
	cmd := &cobra.Command{
		Use: "radio <band or name>", Short: "Change the channel and other settings of a WiFi radio", Args: cobra.ExactArgs(1),
		Example: `  router-admin wifi radio 5 --channel 44
  router-admin wifi radio 2.4 --channel auto
  router-admin wifi radio 2.4 --disable`,
		RunE: func(cmd *cobra.Command, args []string) error {
			changed := cmd.Flags().Changed
			number, err := strconv.Atoi(channel)
			if auto := strings.EqualFold(channel, "auto"); changed("channel") && !auto && (err != nil || number <= 0) {
				return fmt.Errorf("--channel: %q is not a channel or auto", channel)
			}
			return replaceItem(a, cmd, w, radioKind, args[0], func(r *router.Radio) error {
				if changed("channel") {
					r.AutoChannel = number == 0
					if !r.AutoChannel {
						r.Channel = number
					}
				}
				if changed("width") {
					r.WidthMHz = width
				}
				if changed("mode") {
					r.Mode = strings.ToLower(mode)
				}
				if changed("power") {
					r.TxPowerPercent = power
				}
				if changed("enable") || changed("disable") {
					r.Enabled = enable && !disable
				}
				return nil
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&channel, "channel", "", "channel number, or auto")
	f.IntVar(&width, "width", 0, "channel width in MHz, such as 20, 40 or 80")
	f.StringVar(&mode, "mode", "", "802.11 standards, such as ax or b+g+n")
	f.IntVar(&power, "power", 0, "transmit power, in percent")
	f.BoolVar(&enable, "enable", false, "turn the radio on")
	f.BoolVar(&disable, "disable", false, "turn the radio off, with all its networks")
	cmd.MarkFlagsMutuallyExclusive("enable", "disable")
	cmd.MarkFlagsOneRequired("channel", "width", "mode", "power", "enable", "disable")
	return w.register(cmd)
}
