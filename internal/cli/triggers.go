package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var triggerKind = kind[router.PortTrigger]{
	noun: "trigger",
	pick: func(r *router.Router) router.Lister[router.PortTrigger] { return r.NAT.Triggers },
	keys: func(t router.PortTrigger) []string { return []string{t.ID, t.Name} },
	describe: func(t router.PortTrigger) string {
		return fmt.Sprintf("%s: %s %s opens %s %s, %s", t.Name, t.TriggerProtocol, t.Trigger, t.OpenProtocol, t.Open, enabledText(t.Enabled))
	},
}

func (a *app) triggersCmd() *cobra.Command {
	cmd := listCmd(a, "triggers", "List and change port triggers, which open ports to the device that uses others", triggerKind.pick, triggerTable)
	cmd.AddCommand(a.triggerAddCmd(), a.triggerEditCmd(), removeCmd(a, triggerKind, "name or id"))
	cmd.AddCommand(toggleCmds(a, triggerKind, "name or id", func(t *router.PortTrigger, on bool) { t.Enabled = on })...)
	return cmd
}

func triggerTable(v []router.PortTrigger) [][]string {
	rows := [][]string{{"ID", "NAME", "TRIGGER", "PROTOCOL", "OPEN", "PROTOCOL", "ENABLED"}}
	for _, t := range v {
		rows = append(rows, []string{t.ID, t.Name, t.Trigger.String(), string(t.TriggerProtocol), t.Open.String(), string(t.OpenProtocol), yesNo(t.Enabled)})
	}
	return rows
}

// triggerFlags describe a port trigger on the command line.
type triggerFlags struct {
	name, trigger, triggerProtocol, open, openProtocol string
}

func (f *triggerFlags) register(cmd *cobra.Command, protocol string) {
	cmd.Flags().StringVar(&f.name, "name", "", "trigger name")
	cmd.Flags().StringVar(&f.trigger, "trigger", "", "port or range that a device connects to, such as 6112")
	cmd.Flags().StringVar(&f.triggerProtocol, "trigger-protocol", protocol, "tcp, udp or both")
	cmd.Flags().StringVar(&f.open, "open", "", "port or range then opened to that device, such as 6112-6119")
	cmd.Flags().StringVar(&f.openProtocol, "open-protocol", protocol, "tcp, udp or both")
}

// apply sets on t the fields whose flags were given.
func (f *triggerFlags) apply(cmd *cobra.Command, t *router.PortTrigger) (err error) {
	set := cmd.Flags().Changed
	if set("name") {
		t.Name = f.name
	}
	if set("trigger") {
		if t.Trigger, err = parseRange(f.trigger); err != nil {
			return fmt.Errorf("--trigger: %w", err)
		}
	}
	if set("trigger-protocol") || t.TriggerProtocol == "" {
		if t.TriggerProtocol, err = parseProtocol(f.triggerProtocol); err != nil {
			return fmt.Errorf("--trigger-protocol: %w", err)
		}
	}
	if set("open") {
		if t.Open, err = parseRange(f.open); err != nil {
			return fmt.Errorf("--open: %w", err)
		}
	}
	if set("open-protocol") || t.OpenProtocol == "" {
		if t.OpenProtocol, err = parseProtocol(f.openProtocol); err != nil {
			return fmt.Errorf("--open-protocol: %w", err)
		}
	}
	return nil
}

func (a *app) triggerAddCmd() *cobra.Command {
	var (
		w        writeFlags
		f        triggerFlags
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a trigger", Args: cobra.NoArgs,
		Example: "  router-admin ports triggers add --name game --trigger 6112 --open 6112-6119",
		RunE: func(cmd *cobra.Command, _ []string) error {
			t := router.PortTrigger{Enabled: !disabled}
			if err := f.apply(cmd, &t); err != nil {
				return err
			}
			return addItem(a, cmd, w, triggerKind, t)
		},
	}
	f.register(cmd, "both")
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the trigger turned off")
	for _, name := range []string{"name", "trigger", "open"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return w.register(cmd)
}

func (a *app) triggerEditCmd() *cobra.Command {
	var (
		w writeFlags
		f triggerFlags
	)
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change the given fields of a trigger", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, triggerKind, args[0], func(t *router.PortTrigger) error { return f.apply(cmd, t) })
		},
	}
	f.register(cmd, "")
	cmd.MarkFlagsOneRequired("name", "trigger", "trigger-protocol", "open", "open-protocol")
	return w.register(cmd)
}
