package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// switchCmds builds the commands that turn a setting on and off.
func switchCmds[T any](a *app, noun string, pick func(*router.Router) router.Reader[T], describe func(T) string, set func(v *T, on bool)) []*cobra.Command {
	build := func(verb string, on bool) *cobra.Command {
		var w writeFlags
		return w.register(&cobra.Command{
			Use: verb, Short: "Turn " + verb + " " + noun, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return editSetting(a, cmd, w, pick, describe, func(v *T) error {
					set(v, on)
					return nil
				})
			},
		})
	}
	return []*cobra.Command{build("on", true), build("off", false)}
}
