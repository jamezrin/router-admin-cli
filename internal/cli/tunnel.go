package cli

import (
	"fmt"
	"net/netip"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickTunnel(r *router.Router) router.Reader[router.Tunnel] { return r.Network.Tunnel }

func (a *app) tunnelCmd() *cobra.Command {
	cmd := getCmd(a, "tunnel", "Show and change the tunnel between IPv4 and IPv6", pickTunnel, tunnelTable)
	cmd.AddCommand(
		a.tunnelSetCmd(),
		getCmd(a, "status", "Show whether the tunnel is up",
			func(r *router.Router) router.Reader[router.TunnelStatus] { return r.Network.TunnelStatus },
			func(s router.TunnelStatus) [][]string {
				return [][]string{{"Up", yesNo(s.Up)}, {"Interface", dash(s.Interface)}}
			}),
	)
	cmd.AddCommand(switchCmds(a, "the tunnel", pickTunnel, describeTunnel, func(t *router.Tunnel, on bool) { t.Enabled = on })...)
	return cmd
}

func tunnelTable(t router.Tunnel) [][]string {
	rows := [][]string{{"Tunnel", onOff(t.Enabled)}, {"Name", dash(t.Name)}, {"Type", string(t.Type)}}
	if t.Type != router.Tunnel6to4 {
		rows = append(rows, []string{"Automatic", yesNo(t.Automatic)})
	}
	if t.Prefix.IsValid() {
		rows = append(rows, []string{"Prefix", t.Prefix.String()}, []string{"IPv4 mask length", strconv.Itoa(t.IPv4MaskLen)}, []string{"Relay", addr(t.Relay)})
	}
	if t.Remote.IsValid() {
		rows = append(rows, []string{"Remote", addr(t.Remote)})
	}
	return rows
}

func describeTunnel(t router.Tunnel) string {
	s := string(t.Type) + " tunnel"
	if t.Name != "" {
		s += " " + t.Name
	}
	switch {
	case t.Automatic:
		s += ", automatic"
	case t.Prefix.IsValid():
		s += fmt.Sprintf(", prefix %s, IPv4 mask length %d, relay %s", t.Prefix, t.IPv4MaskLen, addr(t.Relay))
	case t.Remote.IsValid():
		s += ", to " + t.Remote.String()
	}
	return s + ", " + enabledText(t.Enabled)
}

func (a *app) tunnelSetCmd() *cobra.Command {
	var (
		w                                 writeFlags
		name, kind, prefix, relay, remote string
		maskLen                           int
	)
	cmd := &cobra.Command{
		Use: "set", Short: "Change the tunnel, without turning it on or off", Args: cobra.NoArgs,
		Long: "Change the tunnel, without turning it on or off.\n\n" +
			"Giving --type starts from scratch: a 6rd or ds-lite tunnel without more values is\n" +
			"automatic, which gets them from the operator.",
		Example: "  router-admin wan tunnel set --type 6rd --prefix 2001:db8::/32 --ipv4-mask-len 0 --relay 192.0.2.1\n" +
			"  router-admin wan tunnel set --type ds-lite --remote 2001:db8::1",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pickTunnel, describeTunnel, func(t *router.Tunnel) (err error) {
				set := cmd.Flags().Changed
				if set("type") {
					*t = router.Tunnel{Enabled: t.Enabled, Name: t.Name, Type: router.TunnelType(kind)}
					t.Automatic = t.Type != router.Tunnel6to4
				}
				if set("name") {
					t.Name = name
				}
				if set("prefix") {
					if t.Prefix, err = netip.ParsePrefix(prefix); err != nil {
						return fmt.Errorf("--prefix: %q is not a network such as 2001:db8::/32", prefix)
					}
					t.Automatic = false
				}
				if set("ipv4-mask-len") {
					t.IPv4MaskLen, t.Automatic = maskLen, false
				}
				if set("relay") {
					if t.Relay, err = netip.ParseAddr(relay); err != nil {
						return fmt.Errorf("--relay: %q is not an IP address", relay)
					}
					t.Automatic = false
				}
				if set("remote") {
					if t.Remote, err = netip.ParseAddr(remote); err != nil {
						return fmt.Errorf("--remote: %q is not an IP address", remote)
					}
					t.Automatic = false
				}
				return nil
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "name of the tunnel")
	f.StringVar(&kind, "type", "", "6to4 or 6rd for IPv6 over IPv4, ds-lite for IPv4 over IPv6")
	f.StringVar(&prefix, "prefix", "", "IPv6 network of the operator, for 6rd")
	f.IntVar(&maskLen, "ipv4-mask-len", 0, "leading bits that all IPv4 addresses of the operator share, for 6rd")
	f.StringVar(&relay, "relay", "", "IPv4 address of the operator's relay, for 6rd")
	f.StringVar(&remote, "remote", "", "IPv6 address of the other end, for ds-lite")
	cmd.MarkFlagsOneRequired("name", "type", "prefix", "ipv4-mask-len", "relay", "remote")
	return w.register(cmd)
}
