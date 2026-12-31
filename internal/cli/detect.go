package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) detectCmd() *cobra.Command {
	return &cobra.Command{
		Use: "detect", Short: "Identify the router without logging in", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
			defer cancel()
			_, id, err := router.Detect(ctx, a.drivers, baseURL(a.host))
			if err != nil {
				return fmt.Errorf("%s: %w", a.host, err)
			}
			return a.print(cmd.OutOrStdout(), id, [][]string{
				{"Vendor", id.Vendor}, {"Model", dash(id.Model)}, {"Driver", id.Driver}, {"Tested", yesNo(id.Tested)},
			})
		},
	}
}
