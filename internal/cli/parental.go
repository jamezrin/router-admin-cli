package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var parentalKind = kind[router.ParentalRule]{
	noun: "rule",
	pick: pickParental,
	keys: func(r router.ParentalRule) []string { return []string{r.ID, r.Name} },
	describe: func(r router.ParentalRule) string {
		return fmt.Sprintf("%s: %s is blocked %s from %s to %s", r.Name, r.MAC, r.Days, r.From, r.To)
	},
}

func pickParental(r *router.Router) router.Lister[router.ParentalRule] { return r.Security.Parental }

func (a *app) parentalCmd() *cobra.Command {
	cmd := listCmd(a, "parental", "List and change the times at which devices are blocked", pickParental, parentalTable)
	cmd.AddCommand(a.parentalAddCmd(), removeCmd(a, parentalKind, "name or id"))
	return cmd
}

func parentalTable(v []router.ParentalRule) [][]string {
	rows := [][]string{{"ID", "NAME", "DEVICE", "DAYS", "FROM", "TO"}}
	for _, r := range v {
		rows = append(rows, []string{r.ID, r.Name, r.MAC, r.Days.String(), r.From.String(), r.To.String()})
	}
	return rows
}

func (a *app) parentalAddCmd() *cobra.Command {
	var (
		w                            writeFlags
		name, device, days, from, to string
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Block a device at certain times", Args: cobra.NoArgs,
		Example: "  router-admin parental add --name tablet --device 01:23:45:67:89:ab --days mon-fri --from 22:00 --to 23:59",
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			r := router.ParentalRule{Name: name}
			if r.MAC, err = parseMAC("--device", device); err != nil {
				return err
			}
			if r.Name == "" {
				r.Name = strings.ReplaceAll(r.MAC, ":", "")
			}
			if r.Days, err = router.ParseDays(days); err != nil {
				return fmt.Errorf("--days: %w", err)
			}
			if r.From, err = router.ParseTimeOfDay(from); err != nil {
				return fmt.Errorf("--from: %w", err)
			}
			if r.To, err = router.ParseTimeOfDay(to); err != nil {
				return fmt.Errorf("--to: %w", err)
			}
			return addItem(a, cmd, w, parentalKind, r)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name of the rule (default: the MAC address without colons)")
	cmd.Flags().StringVar(&device, "device", "", "MAC address of the device")
	cmd.Flags().StringVar(&days, "days", "all", "days such as mon-fri or sat,sun")
	cmd.Flags().StringVar(&from, "from", "", "time at which the device is blocked, such as 22:00")
	cmd.Flags().StringVar(&to, "to", "", "time at which it is allowed again")
	for _, f := range []string{"device", "from", "to"} {
		_ = cmd.MarkFlagRequired(f)
	}
	return w.register(cmd)
}
