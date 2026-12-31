package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickDDNS(r *router.Router) router.Reader[router.DynamicDNS] { return r.Network.DDNS }

func (a *app) ddnsCmd() *cobra.Command {
	cmd := getCmd(a, "ddns", "Show and change dynamic DNS", pickDDNS, ddnsTable)
	cmd.AddCommand(
		a.ddnsSetCmd(),
		getCmd(a, "status", "Show the result of the last update",
			func(r *router.Router) router.Reader[router.DynamicDNSStatus] { return r.Network.DDNSStatus }, ddnsStatusTable),
	)
	cmd.AddCommand(switchCmds(a, "dynamic DNS", pickDDNS, describeDDNS, func(d *router.DynamicDNS, on bool) { d.Enabled = on })...)
	return cmd
}

func ddnsTable(d router.DynamicDNS) [][]string {
	return [][]string{
		{"Dynamic DNS", onOff(d.Enabled)},
		{"IPv6", onOff(d.IPv6)},
		{"Provider", dash(d.Provider)},
		{"Interface", dash(d.Interface)},
		{"Host name", dash(d.Hostname)},
		{"User", dash(d.Username)},
		{"Password", dash(d.Password.String())},
	}
}

func ddnsStatusTable(s router.DynamicDNSStatus) [][]string {
	return [][]string{
		{"Result", dash(s.Result)},
		{"Updated", dash(s.UpdatedAt)},
		{"IPv4", addr(s.IPv4)},
		{"IPv6", addr(s.IPv6)},
	}
}

func describeDDNS(d router.DynamicDNS) string {
	return fmt.Sprintf("%s at %s, from %s, user %s, IPv6 %s, %s",
		dash(d.Hostname), dash(d.Provider), dash(d.Interface), dash(d.Username), onOff(d.IPv6), enabledText(d.Enabled))
}

func (a *app) ddnsSetCmd() *cobra.Command {
	var (
		w        writeFlags
		v        router.DynamicDNS
		password secretFlag
	)
	cmd := &cobra.Command{
		Use: "set", Short: "Change the given fields, without turning it on or off", Args: cobra.NoArgs,
		Example: "  router-admin ddns set --provider www.no-ip.com --hostname home.example.com --user me --ddns-password",
		RunE: func(cmd *cobra.Command, _ []string) error {
			secret, given, err := password.read(cmd)
			if err != nil {
				return err
			}
			return editSetting(a, cmd, w, pickDDNS, describeDDNS, func(d *router.DynamicDNS) error {
				set := cmd.Flags().Changed
				if set("provider") {
					d.Provider = v.Provider
				}
				if set("interface") {
					d.Interface = v.Interface
				}
				if set("hostname") {
					d.Hostname = v.Hostname
				}
				if set("user") {
					d.Username = v.Username
				}
				if set("ipv6") {
					d.IPv6 = v.IPv6
				}
				if given {
					d.Password = secret
				}
				return nil
			})
		},
	}
	f := cmd.Flags()
	f.StringVar(&v.Provider, "provider", "", "service that hosts the name")
	f.StringVar(&v.Interface, "interface", "", "WAN connection whose address is published")
	f.StringVar(&v.Hostname, "hostname", "", "host name to update")
	f.StringVar(&v.Username, "user", "", "user of the service")
	f.BoolVar(&v.IPv6, "ipv6", false, "also publish the IPv6 address")
	password.register(cmd, "ddns-password", "the password of the service")
	cmd.MarkFlagsOneRequired("provider", "interface", "hostname", "user", "ipv6", "ddns-password", "ddns-password-file")
	return w.register(cmd)
}
