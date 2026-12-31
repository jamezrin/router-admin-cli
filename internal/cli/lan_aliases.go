package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var aliasKind = kind[router.LANAlias]{
	noun: "LAN alias",
	pick: func(r *router.Router) router.Lister[router.LANAlias] { return r.Network.LANAliases },
	keys: func(v router.LANAlias) []string {
		return []string{v.ID, v.Address.String(), v.Address.Addr().String()}
	},
	describe: func(v router.LANAlias) string {
		return fmt.Sprintf("the router is also %s, %s", v.Address, enabledText(v.Enabled))
	},
}

func (a *app) lanAliasesCmd() *cobra.Command {
	const arg = "ip or id"
	cmd := listCmd(a, "aliases", "List and change the other addresses of the router on the LAN", aliasKind.pick, aliasTable)
	cmd.AddCommand(a.aliasAddCmd(), a.aliasEditCmd(arg), removeCmd(a, aliasKind, arg))
	cmd.AddCommand(toggleCmds(a, aliasKind, arg, func(v *router.LANAlias, on bool) { v.Enabled = on })...)
	return cmd
}

func aliasTable(v []router.LANAlias) [][]string {
	rows := [][]string{{"ID", "ADDRESS", "ENABLED"}}
	for _, x := range v {
		rows = append(rows, []string{x.ID, x.Address.String(), yesNo(x.Enabled)})
	}
	return rows
}

func aliasFlag(cmd *cobra.Command, ip *string) {
	cmd.Flags().StringVar(ip, "ip", "", "address of the router and size of the network, such as 192.168.2.1/24")
	_ = cmd.MarkFlagRequired("ip")
}

func setAlias(v *router.LANAlias, ip string) (err error) {
	if v.Address, err = parseLANNetwork(ip, 24); err != nil {
		return fmt.Errorf("--ip: %w", err)
	}
	return nil
}

func (a *app) aliasAddCmd() *cobra.Command {
	var (
		w        writeFlags
		ip       string
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Give the router another address, for devices of another network", Args: cobra.NoArgs,
		Example: "  router-admin lan aliases add --ip 192.168.2.1/24",
		RunE: func(cmd *cobra.Command, _ []string) error {
			v := router.LANAlias{Enabled: !disabled}
			if err := setAlias(&v, ip); err != nil {
				return err
			}
			return addItem(a, cmd, w, aliasKind, v)
		},
	}
	aliasFlag(cmd, &ip)
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the alias turned off")
	return w.register(cmd)
}

func (a *app) aliasEditCmd(arg string) *cobra.Command {
	var (
		w  writeFlags
		ip string
	)
	cmd := &cobra.Command{
		Use: "edit <" + arg + ">", Short: "Change the address of a LAN alias", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, aliasKind, args[0], func(v *router.LANAlias) error { return setAlias(v, ip) })
		},
	}
	aliasFlag(cmd, &ip)
	return w.register(cmd)
}
