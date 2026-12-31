package cli

import "github.com/spf13/cobra"

func (a *app) natCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "nat", Short: "Address translation options"}
	cmd.AddCommand(a.sipALGCmd())
	return cmd
}
