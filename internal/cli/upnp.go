package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var upnpKind = settingKind[router.UPnP]{
	pick: func(r *router.Router) router.Reader[router.UPnP] { return r.NAT.UPnP },
	describe: func(u router.UPnP) string {
		return fmt.Sprintf("UPnP %s (notifications %s, automatic port forwarding %s)", onOff(u.Enabled), onOff(u.Notify), onOff(u.PortForwarding))
	},
}

func (a *app) upnpCmd() *cobra.Command {
	cmd := getCmd(a, "upnp", "Show and change UPnP, which lets devices open ports", upnpKind.pick, upnpTable)
	cmd.AddCommand(a.upnpOnCmd(), setCmd(a, "off", "Turn off UPnP", upnpKind, func(u *router.UPnP) { u.Enabled = false }))
	return cmd
}

func (a *app) upnpOnCmd() *cobra.Command {
	var (
		w               writeFlags
		notify, forward bool
	)
	cmd := &cobra.Command{
		Use: "on", Short: "Turn on UPnP, or change its options", Args: cobra.NoArgs,
		Example: "  router-admin upnp on --port-forwarding=false",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, upnpKind.pick, upnpKind.describe, func(u *router.UPnP) error {
				u.Enabled = true
				if cmd.Flags().Changed("notify") {
					u.Notify = notify
				}
				if cmd.Flags().Changed("port-forwarding") {
					u.PortForwarding = forward
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&notify, "notify", true, "announce the service to the network (kept as it is if not given)")
	cmd.Flags().BoolVar(&forward, "port-forwarding", true, "let devices create port rules (kept as it is if not given)")
	return w.register(cmd)
}

func upnpTable(u router.UPnP) [][]string {
	return [][]string{
		{"UPnP", onOff(u.Enabled)},
		{"Notifications", onOff(u.Notify)},
		{"Port forwarding", onOff(u.PortForwarding)},
	}
}
