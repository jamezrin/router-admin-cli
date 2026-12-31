package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var offTimeKind = kind[router.WiFiOffTime]{
	noun: "time",
	pick: func(r *router.Router) router.Lister[router.WiFiOffTime] { return r.WiFi.OffTimes },
	keys: func(t router.WiFiOffTime) []string { return []string{t.ID, t.Name} },
	describe: func(t router.WiFiOffTime) string {
		return fmt.Sprintf("%s: no WiFi on %s from %s to %s, %s", t.Name, t.Days, t.From, t.To, enabledText(t.Enabled))
	},
	after: noteSchedule,
}

func pickSchedule(r *router.Router) router.Reader[router.WiFiSchedule] { return r.WiFi.Schedule }

func pickClock(r *router.Router) router.Reader[router.Clock] { return r.WiFi.ScheduleClock }

func clockText(c router.Clock) string { return c.Time.Format("Mon 2006-01-02 15:04") }

// noteSchedule tells what decides if the times have an effect: the switch and
// the clock.
func noteSchedule(ctx context.Context, r *router.Router, msg io.Writer) {
	if r.WiFi.ScheduleClock != nil {
		if c, err := r.WiFi.ScheduleClock.Get(ctx); err == nil {
			fmt.Fprintf(msg, "Note: the clock of the router says %s\n", clockText(c))
		}
	}
	if r.WiFi.Schedule != nil {
		if s, err := r.WiFi.Schedule.Get(ctx); err == nil && !s.Enabled {
			fmt.Fprintln(msg, "Note: the router ignores all these times until you run: router-admin wifi schedule switch on")
		}
	}
}

func (a *app) wifiScheduleCmd() *cobra.Command {
	cmd := a.featureCmd("schedule", "List and change the times when the WiFi is off", func(ctx context.Context, r *router.Router, notes io.Writer) (any, [][]string, error) {
		v, err := router.List(ctx, offTimeKind.pick(r))
		if err != nil {
			return nil, nil, err
		}
		if v == nil {
			v = []router.WiFiOffTime{}
		}
		noteSchedule(ctx, r, notes)
		rows := [][]string{{"ID", "NAME", "DAYS", "OFF FROM", "TO", "ENABLED"}}
		for _, t := range v {
			rows = append(rows, []string{t.ID, t.Name, t.Days.String(), t.From.String(), t.To.String(), yesNo(t.Enabled)})
		}
		return v, rows, nil
	})
	cmd.AddCommand(
		a.wifiScheduleAddCmd(),
		getCmd(a, "clock", "Show the clock that the schedule follows", pickClock, func(c router.Clock) [][]string {
			return [][]string{{clockText(c)}}
		}),
		a.wifiScheduleEditCmd(),
		removeCmd(a, offTimeKind, "name or id"),
		a.wifiScheduleSwitchCmd(),
	)
	cmd.AddCommand(toggleCmds(a, offTimeKind, "name or id", func(t *router.WiFiOffTime, on bool) { t.Enabled = on })...)
	return cmd
}

type offTimeFlags struct {
	name, days, from, to string
}

func (f *offTimeFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.name, "name", "", "name of the time")
	cmd.Flags().StringVar(&f.days, "days", "", "such as mon-fri, sat,sun or all")
	cmd.Flags().StringVar(&f.from, "from", "", "when the WiFi goes off, such as 01:00")
	cmd.Flags().StringVar(&f.to, "to", "", "when it comes back, on the same day")
}

// apply sets on t the fields whose flags were given.
func (f *offTimeFlags) apply(cmd *cobra.Command, t *router.WiFiOffTime) (err error) {
	if cmd.Flags().Changed("name") {
		t.Name = f.name
	}
	if cmd.Flags().Changed("days") {
		if t.Days, err = router.ParseDays(f.days); err != nil {
			return fmt.Errorf("--days: %w", err)
		}
	}
	if cmd.Flags().Changed("from") {
		if t.From, err = router.ParseTimeOfDay(f.from); err != nil {
			return fmt.Errorf("--from: %w", err)
		}
	}
	if cmd.Flags().Changed("to") {
		if t.To, err = router.ParseTimeOfDay(f.to); err != nil {
			return fmt.Errorf("--to: %w", err)
		}
	}
	return nil
}

func (a *app) wifiScheduleAddCmd() *cobra.Command {
	var (
		w writeFlags
		f offTimeFlags
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a time when the WiFi is off", Args: cobra.NoArgs,
		Example: "  router-admin wifi schedule add --days mon-fri --from 01:00 --to 07:00",
		RunE: func(cmd *cobra.Command, _ []string) error {
			t := router.WiFiOffTime{Enabled: true}
			if err := f.apply(cmd, &t); err != nil {
				return err
			}
			if t.Name == "" {
				t.Name = fmt.Sprintf("%s %s-%s", t.Days, t.From, t.To)
			}
			return addItem(a, cmd, w, offTimeKind, t)
		},
	}
	f.register(cmd)
	for _, name := range []string{"days", "from", "to"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return w.register(cmd)
}

func (a *app) wifiScheduleEditCmd() *cobra.Command {
	var (
		w writeFlags
		f offTimeFlags
	)
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change a time when the WiFi is off", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, offTimeKind, args[0], func(t *router.WiFiOffTime) error { return f.apply(cmd, t) })
		},
	}
	f.register(cmd)
	cmd.MarkFlagsOneRequired("name", "days", "from", "to")
	return w.register(cmd)
}

func (a *app) wifiScheduleSwitchCmd() *cobra.Command {
	var (
		w     writeFlags
		force bool
	)
	cmd := &cobra.Command{
		Use: "switch <on|off>", Short: "Make the router honour or ignore the schedule",
		Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs), ValidArgs: []string{"on", "off"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return editSetting(a, cmd, w, pickSchedule, func(s router.WiFiSchedule) string {
				text := "WiFi schedule: " + onOff(s.Enabled)
				if s.Force {
					text += ", even if the WiFi is in use"
				}
				return text
			}, func(s *router.WiFiSchedule) error {
				s.Enabled = args[0] == "on"
				if cmd.Flags().Changed("force") {
					s.Force = force
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "turn the WiFi off even if there are devices on it")
	return w.register(cmd)
}
