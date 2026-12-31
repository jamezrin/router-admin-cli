package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// settingKind tells the generic commands how to handle one setting.
type settingKind[T any] struct {
	pick     func(*router.Router) router.Reader[T]
	describe func(T) string
}

// setCmd builds a command that changes a setting in a fixed way.
func setCmd[T any](a *app, use, short string, k settingKind[T], set func(*T)) *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, k.pick, k.describe, func(v *T) error {
				set(v)
				return nil
			})
		},
	})
}
