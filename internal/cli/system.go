package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickSystem(r *router.Router) router.Reader[router.SystemSettings] { return r.System.Settings }

func (a *app) systemCmd() *cobra.Command {
	cmd := getCmd(a, "system", "Show and change the settings of the admin panel", pickSystem,
		func(s router.SystemSettings) [][]string {
			return [][]string{{"Session timeout", s.SessionTimeout.String()}}
		})
	cmd.AddCommand(a.systemSetCmd())
	return cmd
}

func (a *app) systemSetCmd() *cobra.Command {
	var (
		w       writeFlags
		timeout time.Duration
	)
	cmd := &cobra.Command{
		Use: "set", Short: "Change the given settings", Args: cobra.NoArgs,
		Example: "  router-admin system set --session-timeout 10m",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pickSystem,
				func(s router.SystemSettings) string { return "session timeout: " + s.SessionTimeout.String() },
				func(s *router.SystemSettings) error {
					s.SessionTimeout = router.Duration(timeout)
					return nil
				})
		},
	}
	cmd.Flags().DurationVar(&timeout, "session-timeout", 0, "log out after this long without activity, such as 10m")
	_ = cmd.MarkFlagRequired("session-timeout")
	return w.register(cmd)
}

func (a *app) changePasswordCmd() *cobra.Command {
	var (
		w    writeFlags
		file string
	)
	cmd := &cobra.Command{
		Use: "password", Short: "Change the password of the router", Args: cobra.NoArgs,
		Long: `Change the password of the router.

It asks for the new password twice. Then it logs in with it, once, to verify the
change.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Before the session, so that typing does not keep one open.
			var (
				in  router.PasswordChange
				err error
			)
			if file == "" {
				in.New, err = askSecret(cmd.Context(), cmd.ErrOrStderr(), "password")
			} else {
				var text string
				text, err = readSecretFile(file)
				in.New = router.NewSecret(text)
			}
			if err != nil {
				return err
			}
			err = runAction(a, cmd, w, action[router.PasswordChange, router.None]{
				pick:     func(r *router.Router) router.Action[router.PasswordChange, router.None] { return r.System.Password },
				describe: func(router.PasswordChange) string { return "a new password for the router" },
			}, in)
			if err == nil && !w.dryRun {
				fmt.Fprintln(cmd.ErrOrStderr(), "Use the new password from now on, also where you saved it.")
			}
			return err
		},
	}
	cmd.Flags().StringVar(&file, "new-password-file", "", "read the new password from this file")
	return w.register(cmd)
}
