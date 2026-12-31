package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickPhone(r *router.Router) router.Reader[router.PhoneSettings] { return r.VoIP.Phone }

func (a *app) voipPhoneCmd() *cobra.Command {
	cmd := getCmd(a, "phone", "Show and change the settings of the phones", pickPhone, func(s router.PhoneSettings) [][]string {
		return [][]string{{"Region", s.Region}, {"Call service", string(s.CallService)}}
	})
	cmd.AddCommand(a.voipPhoneSetCmd())
	return cmd
}

func (a *app) voipPhoneSetCmd() *cobra.Command {
	var (
		w               writeFlags
		region, service string
	)
	cmd := &cobra.Command{
		Use: "set", Short: "Change the region or the call service", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pickPhone,
				func(s router.PhoneSettings) string {
					return fmt.Sprintf("region %s, call service %s", s.Region, s.CallService)
				},
				func(s *router.PhoneSettings) error {
					if cmd.Flags().Changed("region") {
						s.Region = strings.ToUpper(region)
					}
					if cmd.Flags().Changed("call-service") {
						s.CallService = router.CallService(service)
					}
					return nil
				})
		},
	}
	cmd.Flags().StringVar(&region, "region", "", "country code, such as ES")
	cmd.Flags().StringVar(&service, "call-service", "", "keys used during calls: europe or usa")
	cmd.MarkFlagsOneRequired("region", "call-service")
	return w.register(cmd)
}

var speedDialKind = kind[router.SpeedDial]{
	noun: "speed dial key",
	pick: func(r *router.Router) router.Lister[router.SpeedDial] { return r.VoIP.SpeedDial },
	keys: func(s router.SpeedDial) []string { return []string{strconv.Itoa(s.Key)} },
	describe: func(s router.SpeedDial) string {
		out := fmt.Sprintf("key %d: %s", s.Key, dash(s.Number))
		if s.Name != "" {
			out += " (" + s.Name + ")"
		}
		return out
	},
}

func (a *app) speedDialCmd() *cobra.Command {
	cmd := listCmd(a, "speed-dial", "List and change the keys that dial a number", speedDialKind.pick, func(v []router.SpeedDial) [][]string {
		rows := [][]string{{"KEY", "NUMBER", "NAME"}}
		for _, s := range v {
			rows = append(rows, []string{strconv.Itoa(s.Key), dash(s.Number), dash(s.Name)})
		}
		return rows
	})
	cmd.AddCommand(a.speedDialSetCmd(), removeCmd(a, speedDialKind, "key"), a.speedDialClearCmd())
	return cmd
}

func (a *app) speedDialSetCmd() *cobra.Command {
	var (
		w    writeFlags
		name string
	)
	cmd := &cobra.Command{
		Use: "set <key> <number>", Short: "Set the number of a key", Args: cobra.ExactArgs(2),
		Example: "  router-admin voip speed-dial set 1 600000001 --name Home",
		RunE: func(cmd *cobra.Command, args []string) error {
			key, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("%q is not a key", args[0])
			}
			return editItems(a, cmd, w, speedDialKind, func(now []router.SpeedDial) (e router.Edit[router.SpeedDial], _ error) {
				after := router.SpeedDial{Key: key}
				for _, s := range now {
					if s.Key == key {
						e.Before, after = &s, s
					}
				}
				after.Number = args[1]
				if cmd.Flags().Changed("name") {
					after.Name = name
				}
				e.After = &after
				return e, nil
			})
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "whose number it is")
	return w.register(cmd)
}

// speedDialClearCmd removes the keys one at a time, as any list is changed, but
// asks only once.
func (a *app) speedDialClearCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "clear", Short: "Empty every key", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.writeSession(cmd, w, func(ctx context.Context, r *router.Router) error {
				ed, err := router.Editable(speedDialKind.pick(r))
				if err := w.accept(cmd, err); err != nil {
					return err
				}
				keys, err := ed.List(ctx)
				if err != nil {
					return err
				}
				for _, s := range keys {
					if err := ed.Check(ctx, router.Edit[router.SpeedDial]{Before: &s}); err != nil {
						return err
					}
				}
				c := router.Change{
					Before: keys, After: []router.SpeedDial{}, Unchanged: len(keys) == 0, Verified: true,
					Do: func(ctx context.Context) error {
						for _, s := range keys {
							if err := router.Save(ctx, ed, router.Edit[router.SpeedDial]{Before: &s}); err != nil {
								return fmt.Errorf("key %d: %w", s.Key, err)
							}
						}
						return nil
					},
				}
				return a.make(ctx, cmd, w, c, describeKeys)
			})
		},
	})
}

func describeKeys(v any) string {
	var out []string
	for _, s := range v.([]router.SpeedDial) {
		out = append(out, speedDialKind.describe(s))
	}
	if len(out) == 0 {
		return "no keys"
	}
	return strings.Join(out, ", ")
}
