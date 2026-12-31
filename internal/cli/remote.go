package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var remoteKind = kind[router.RemoteService]{
	noun:     "service",
	pick:     pickRemote,
	keys:     func(s router.RemoteService) []string { return []string{s.Name} },
	describe: describeRemote,
}

func pickRemote(r *router.Router) router.Lister[router.RemoteService] { return r.System.Remote }

func pickRemoteSwitch(r *router.Router) router.Reader[router.RemoteSwitch] {
	return r.System.RemoteSwitch
}

func describeRemote(s router.RemoteService) string {
	out := s.Name
	if s.Port != 0 {
		out += " on port " + strconv.Itoa(int(s.Port))
	}
	return fmt.Sprintf("%s: from %s, trusts %s", out, remoteFrom(s), trustedText(s.Trusted))
}

func remoteFrom(s router.RemoteService) string {
	switch {
	case s.LAN && s.WAN:
		return "both"
	case s.LAN:
		return "lan"
	case s.WAN:
		return "wan"
	}
	return "none"
}

func trustedText(l router.AddrRanges) string {
	if l == (router.AddrRanges{}) {
		return "any"
	}
	return l.String()
}

func (a *app) remoteCmd() *cobra.Command {
	cmd := a.featureCmd("remote", "Show and change from where the router's own services answer", func(ctx context.Context, r *router.Router, notes io.Writer) (any, [][]string, error) {
		v, err := router.List(ctx, pickRemote(r))
		if err != nil {
			return nil, nil, err
		}
		if s, err := router.Get(ctx, pickRemoteSwitch(r)); err == nil {
			fmt.Fprintln(notes, "Note: the general switch of remote management is", onOff(s.Enabled))
		}
		return v, remoteTable(v), nil
	})
	cmd.AddCommand(a.remoteSetCmd(), a.remoteSwitchCmd())
	return cmd
}

func remoteTable(v []router.RemoteService) [][]string {
	rows := [][]string{{"SERVICE", "FROM", "PORT", "TRUSTED"}}
	for _, s := range v {
		port := "-"
		if s.Port != 0 {
			port = strconv.Itoa(int(s.Port))
		}
		rows = append(rows, []string{s.Name, remoteFrom(s), port, trustedText(s.Trusted)})
	}
	return rows
}

func (a *app) remoteSetCmd() *cobra.Command {
	var (
		w             writeFlags
		from, trusted string
		port          uint16
	)
	cmd := &cobra.Command{
		Use: "set <service>", Short: "Change who can reach a service", Args: cobra.ExactArgs(1),
		Example: "  router-admin remote set ssh --from lan --port 22\n" +
			"  router-admin remote set ssh --trusted 192.168.1.10,192.168.1.20-192.168.1.30",
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, remoteKind, args[0], func(s *router.RemoteService) (err error) {
				if cmd.Flags().Changed("from") {
					access, ok := map[string][2]bool{"lan": {true, false}, "wan": {false, true}, "both": {true, true}, "none": {}}[from]
					if !ok {
						return fmt.Errorf("--from: %q is not lan, wan, both or none", from)
					}
					s.LAN, s.WAN = access[0], access[1]
				}
				if cmd.Flags().Changed("port") {
					s.Port = port
				}
				if cmd.Flags().Changed("trusted") {
					if trusted == "any" {
						trusted = ""
					}
					if s.Trusted, err = router.ParseAddrRanges(trusted); err != nil {
						return fmt.Errorf("--trusted: %w", err)
					}
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "where it answers: lan, wan (the Internet), both or none")
	cmd.Flags().Uint16Var(&port, "port", 0, "port where it answers")
	cmd.Flags().StringVar(&trusted, "trusted", "", "only answer to these addresses and ranges, separated by commas, or any")
	cmd.MarkFlagsOneRequired("from", "port", "trusted")
	return w.register(cmd)
}

func (a *app) remoteSwitchCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "switch <on|off>", Short: "Turn the general switch of remote management on or off",
		Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs), ValidArgs: []string{"on", "off"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return editSetting(a, cmd, w, pickRemoteSwitch,
				func(v router.RemoteSwitch) string { return "remote management: " + onOff(v.Enabled) },
				func(v *router.RemoteSwitch) error {
					v.Enabled = args[0] == "on"
					return nil
				})
		},
	})
}
