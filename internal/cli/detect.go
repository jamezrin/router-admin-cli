package cli

import (
	"context"

	"github.com/spf13/cobra"
)

func (a *app) detectCmd() *cobra.Command {
	return &cobra.Command{
		Use: "detect", Short: "Identify the router without logging in", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, err := a.target(cmd)
			if err != nil {
				return err
			}
			t.Driver = "" // show whatever answers
			ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
			defer cancel()
			_, id, err := a.detect(ctx, t)
			if err != nil {
				return adviseTrust(t, err)
			}
			return a.print(cmd.OutOrStdout(), id, [][]string{
				{"Vendor", id.Vendor}, {"Model", dash(id.Model)}, {"Driver", id.Driver}, {"Tested", yesNo(id.Tested)},
			})
		},
	}
}
