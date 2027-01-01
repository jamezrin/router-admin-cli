package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) qosCmd() *cobra.Command {
	cmd := getCmd(a, "qos", "Show and change which traffic goes first", pickQoSSettings, func(s router.QoSSettings) [][]string {
		return [][]string{{"QoS", onOff(s.Enabled)}, {"Upstream", kbps(s.UpstreamKbps, "automatic")}}
	})
	cmd.AddCommand(
		a.qosSwitchCmd("on", true), a.qosSwitchCmd("off", false), a.qosUpstreamCmd(),
		a.qosSchedulerCmd(), a.qosClassesCmd(), a.qosQueuesCmd(), a.qosShapersCmd(),
	)
	return cmd
}

func pickQoSSettings(r *router.Router) router.Reader[router.QoSSettings] { return r.QoS.Settings }

func describeQoSSettings(s router.QoSSettings) string {
	return fmt.Sprintf("QoS %s, upstream %s", onOff(s.Enabled), kbps(s.UpstreamKbps, "automatic"))
}

// kbps shows a speed, or what it means if there is none.
func kbps(n int, none string) string {
	if n == 0 {
		return none
	}
	return fmt.Sprintf("%d kbps", n)
}

func (a *app) qosSwitchCmd(name string, on bool) *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: name, Short: "Turn QoS " + name, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pickQoSSettings, describeQoSSettings, func(s *router.QoSSettings) error {
				s.Enabled = on
				return nil
			})
		},
	})
}

func (a *app) qosUpstreamCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "upstream <kbps or auto>", Short: "Set the upload speed that QoS shares out", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rate := 0
			if args[0] != "auto" {
				var err error
				if rate, err = strconv.Atoi(args[0]); err != nil || rate <= 0 {
					return fmt.Errorf("%q is not a speed in kbps or auto", args[0])
				}
			}
			return editSetting(a, cmd, w, pickQoSSettings, describeQoSSettings, func(s *router.QoSSettings) error {
				s.UpstreamKbps = rate
				return nil
			})
		},
	})
}

func (a *app) qosSchedulerCmd() *cobra.Command {
	pick := func(r *router.Router) router.Reader[router.QoSScheduler] { return r.QoS.Scheduler }
	cmd := getCmd(a, "scheduler", "Show and change how the router chooses between queues", pick, func(s router.QoSScheduler) [][]string {
		return [][]string{{"Scheduler", string(s.Mode)}}
	})
	set := func(use, short string, mode router.SchedulerMode) *cobra.Command {
		var w writeFlags
		return w.register(&cobra.Command{
			Use: use, Short: short, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return editSetting(a, cmd, w, pick, func(s router.QoSScheduler) string { return "scheduler: " + string(s.Mode) },
					func(s *router.QoSScheduler) error {
						s.Mode = mode
						return nil
					})
			},
		})
	}
	cmd.AddCommand(
		set("strict", "Always serve the queue with the highest priority first", router.StrictPriority),
		set("weighted", "Serve all queues in proportion to their weights", router.WeightedRoundRobin),
	)
	return cmd
}

var queueKind = kind[router.QoSQueue]{
	noun: "queue",
	pick: pickQueues,
	keys: func(q router.QoSQueue) []string { return []string{q.ID, q.Name} },
	describe: func(q router.QoSQueue) string {
		return fmt.Sprintf("%s for %s, %s, %s, %s", q.Name, q.Interface, queueShare(q), kbps(q.RateKbps, "no limit"), enabledText(q.Enabled))
	},
}

// queueShare is what the scheduler goes by.
func queueShare(q router.QoSQueue) string {
	if q.Weight != 0 {
		return fmt.Sprintf("weight %d", q.Weight)
	}
	return fmt.Sprintf("priority %d", q.Priority)
}

func pickQueues(r *router.Router) router.Lister[router.QoSQueue] { return r.QoS.Queues }

type queueFlags struct {
	name, iface            string
	priority, weight, rate int
}

func (f *queueFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.name, "name", "", "name of the queue")
	cmd.Flags().StringVar(&f.iface, "interface", "WAN", "interface that the queue is for")
	cmd.Flags().IntVar(&f.priority, "priority", 0, "with the strict scheduler: from 0, the lowest, to 7")
	cmd.Flags().IntVar(&f.weight, "weight", 0, "with the weighted scheduler: from 1 to 15")
	cmd.MarkFlagsMutuallyExclusive("priority", "weight")
	cmd.Flags().IntVar(&f.rate, "rate", 0, "speed limit in kbps, or 0 for none")
}

// apply sets on q the fields whose flags were given.
func (f *queueFlags) apply(cmd *cobra.Command, q *router.QoSQueue) error {
	given := cmd.Flags().Changed
	if given("name") {
		q.Name = f.name
	}
	if given("interface") {
		q.Interface = f.iface
	}
	if given("priority") {
		q.Priority = f.priority
	}
	if given("weight") {
		q.Weight = f.weight
	}
	if given("rate") {
		q.RateKbps = f.rate
	}
	return nil
}

func (a *app) qosQueuesCmd() *cobra.Command {
	cmd := listCmd(a, "queues", "List and change the queues of outgoing traffic", pickQueues, func(v []router.QoSQueue) [][]string {
		rows := [][]string{{"ID", "NAME", "INTERFACE", "SHARE", "LIMIT", "ENABLED"}}
		for _, q := range v {
			rows = append(rows, []string{q.ID, q.Name, q.Interface, queueShare(q), kbps(q.RateKbps, "-"), yesNo(q.Enabled)})
		}
		return rows
	})
	var add, edit queueFlags
	addCmd := qosAddCmd(a, queueKind, &add, func(on bool) router.QoSQueue { return router.QoSQueue{Interface: "WAN", Enabled: on} })
	_ = addCmd.MarkFlagRequired("name")
	addCmd.MarkFlagsOneRequired("priority", "weight")
	editCmd := qosEditCmd(a, queueKind, "name or id", &edit)
	editCmd.MarkFlagsOneRequired("name", "interface", "priority", "weight", "rate")
	cmd.AddCommand(addCmd, editCmd, removeCmd(a, queueKind, "name or id"))
	cmd.AddCommand(toggleCmds(a, queueKind, "name or id", func(q *router.QoSQueue, on bool) { q.Enabled = on })...)
	return cmd
}

var shaperKind = kind[router.QoSShaper]{
	noun: "shaper",
	pick: pickShapers,
	keys: func(s router.QoSShaper) []string { return []string{s.ID, s.Interface} },
	describe: func(s router.QoSShaper) string {
		return fmt.Sprintf("%s limited to %d kbps, %s", s.Interface, s.RateKbps, enabledText(s.Enabled))
	},
}

func pickShapers(r *router.Router) router.Lister[router.QoSShaper] { return r.QoS.Shapers }

type shaperFlags struct {
	iface string
	rate  int
}

func (f *shaperFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.iface, "interface", "", "interface to limit; a wrong one lists those of the router")
	cmd.Flags().IntVar(&f.rate, "rate", 0, "speed limit in kbps")
}

// apply sets on s the fields whose flags were given.
func (f *shaperFlags) apply(cmd *cobra.Command, s *router.QoSShaper) error {
	if cmd.Flags().Changed("interface") {
		s.Interface = f.iface
	}
	if cmd.Flags().Changed("rate") {
		s.RateKbps = f.rate
	}
	return nil
}

func (a *app) qosShapersCmd() *cobra.Command {
	cmd := listCmd(a, "shapers", "List and change the speed limits of interfaces", pickShapers, func(v []router.QoSShaper) [][]string {
		rows := [][]string{{"ID", "INTERFACE", "LIMIT", "ENABLED"}}
		for _, s := range v {
			rows = append(rows, []string{s.ID, s.Interface, kbps(s.RateKbps, "-"), yesNo(s.Enabled)})
		}
		return rows
	})
	var add, edit shaperFlags
	addCmd := qosAddCmd(a, shaperKind, &add, func(on bool) router.QoSShaper { return router.QoSShaper{Enabled: on} })
	_ = addCmd.MarkFlagRequired("interface")
	_ = addCmd.MarkFlagRequired("rate")
	editCmd := qosEditCmd(a, shaperKind, "interface or id", &edit)
	editCmd.MarkFlagsOneRequired("interface", "rate")
	cmd.AddCommand(addCmd, editCmd, removeCmd(a, shaperKind, "interface or id"))
	cmd.AddCommand(toggleCmds(a, shaperKind, "interface or id", func(s *router.QoSShaper, on bool) { s.Enabled = on })...)
	return cmd
}

// itemFlags are the flags with the fields of an item.
type itemFlags[T any] interface {
	register(*cobra.Command)
	apply(*cobra.Command, *T) error
}

// qosAddCmd builds the command that adds an item. Empty returns one to start from.
func qosAddCmd[T router.Item[T]](a *app, k kind[T], f itemFlags[T], empty func(enabled bool) T) *cobra.Command {
	var (
		w        writeFlags
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a " + k.noun, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			v := empty(!disabled)
			if err := f.apply(cmd, &v); err != nil {
				return err
			}
			return addItem(a, cmd, w, k, v)
		},
	}
	f.register(cmd)
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the "+k.noun+" turned off")
	return w.register(cmd)
}

// qosEditCmd builds the command that changes the given fields of an item.
func qosEditCmd[T router.Item[T]](a *app, k kind[T], arg string, f itemFlags[T]) *cobra.Command {
	var w writeFlags
	cmd := &cobra.Command{
		Use: "edit <" + arg + ">", Short: "Change a " + k.noun, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, k, args[0], func(v *T) error { return f.apply(cmd, v) })
		},
	}
	f.register(cmd)
	return w.register(cmd)
}
