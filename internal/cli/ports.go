package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jamezrin/router-admin-cli/router"
)

type portEdit = router.Edit[router.PortForward]

// planFunc decides what to change given the current rules.
type planFunc func(rules []router.PortForward) (portEdit, error)

// writeFlags are shared by every command that changes the router.
type writeFlags struct{ dryRun, yes bool }

func (w *writeFlags) register(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().BoolVar(&w.dryRun, "dry-run", false, "check and show the change without making it")
	cmd.Flags().BoolVarP(&w.yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}

func (a *app) portCmds() []*cobra.Command {
	return []*cobra.Command{a.portAddCmd(), a.portEditCmd(), a.portToggleCmd("enable", true), a.portToggleCmd("disable", false), a.portRemoveCmd()}
}

// ruleFlags describe a rule on the command line.
type ruleFlags struct {
	name, protocol, target, external, internal string
}

func (f *ruleFlags) register(cmd *cobra.Command, protocol string) {
	cmd.Flags().StringVar(&f.name, "name", "", "rule name")
	cmd.Flags().StringVar(&f.protocol, "protocol", protocol, "tcp, udp or both")
	cmd.Flags().StringVar(&f.target, "target", "", "IP address of the device that receives the traffic")
	cmd.Flags().StringVar(&f.external, "external", "", "port or range open to the internet, such as 443 or 7000-7010")
	cmd.Flags().StringVar(&f.internal, "internal", "", "port or range on the device (default: same as external)")
}

// apply sets on r the fields whose flags were given.
func (f *ruleFlags) apply(cmd *cobra.Command, r *router.PortForward) (err error) {
	set := cmd.Flags().Changed
	if set("name") {
		r.Name = f.name
	}
	if set("protocol") || r.Protocol == "" {
		if r.Protocol, err = parseProtocol(f.protocol); err != nil {
			return err
		}
	}
	if set("target") {
		if r.Target, err = netip.ParseAddr(f.target); err != nil {
			return fmt.Errorf("--target: %q is not an IP address", f.target)
		}
	}
	if set("external") {
		mirrored := r.Internal == r.External
		if r.External, err = parseRange(f.external); err != nil {
			return fmt.Errorf("--external: %w", err)
		}
		if mirrored {
			r.Internal = r.External
		}
	}
	if set("internal") {
		if r.Internal, err = parseRange(f.internal); err != nil {
			return fmt.Errorf("--internal: %w", err)
		}
		// A single port stands for the start of a range as long as the external one.
		if last := int(r.Internal.From) + r.External.Len() - 1; r.Internal.Len() == 1 && last <= math.MaxUint16 {
			r.Internal.To = uint16(last)
		}
	}
	return nil
}

func (a *app) portAddCmd() *cobra.Command {
	var (
		w        writeFlags
		f        ruleFlags
		disabled bool
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a rule", Args: cobra.NoArgs,
		Example: "  router-admin ports add --name web --target 192.168.1.50 --external 443 --internal 8443",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r := router.PortForward{Enabled: !disabled}
			if err := f.apply(cmd, &r); err != nil {
				return err
			}
			return a.editPorts(cmd, w, func([]router.PortForward) (portEdit, error) { return portEdit{After: &r}, nil })
		},
	}
	f.register(cmd, "tcp")
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the rule turned off")
	for _, name := range []string{"name", "target", "external"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return w.register(cmd)
}

func (a *app) portEditCmd() *cobra.Command {
	var (
		w writeFlags
		f ruleFlags
	)
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change the given fields of a rule", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.editPorts(cmd, w, replaceRule(args[0], func(r *router.PortForward) error { return f.apply(cmd, r) }))
		},
	}
	f.register(cmd, "")
	cmd.MarkFlagsOneRequired("name", "protocol", "target", "external", "internal")
	return w.register(cmd)
}

func (a *app) portToggleCmd(verb string, enabled bool) *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: verb + " <name or id>", Short: strings.ToUpper(verb[:1]) + verb[1:] + " a rule", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.editPorts(cmd, w, replaceRule(args[0], func(r *router.PortForward) error {
				r.Enabled = enabled
				return nil
			}))
		},
	})
}

func (a *app) portRemoveCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "rm <name or id>", Short: "Remove a rule", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.editPorts(cmd, w, func(rules []router.PortForward) (portEdit, error) {
				r, err := findRule(rules, args[0])
				return portEdit{Before: &r}, err
			})
		},
	})
}

func replaceRule(key string, change func(*router.PortForward) error) planFunc {
	return func(rules []router.PortForward) (portEdit, error) {
		before, err := findRule(rules, key)
		if err != nil {
			return portEdit{}, err
		}
		after := before
		if err := change(&after); err != nil {
			return portEdit{}, err
		}
		return portEdit{Before: &before, After: &after}, nil
	}
}

// findRule finds the only rule with a name or id.
func findRule(rules []router.PortForward, key string) (router.PortForward, error) {
	var found []router.PortForward
	for _, r := range rules {
		if r.Name == key || r.ID == key {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return router.PortForward{}, fmt.Errorf("no rule has the name or id %q", key)
	case 1:
		return found[0], nil
	}
	ids := make([]string, len(found))
	for i, r := range found {
		ids[i] = fmt.Sprintf("%s (%s)", r.ID, r.Name)
	}
	return router.PortForward{}, fmt.Errorf("%q matches several rules: %s", key, strings.Join(ids, ", "))
}

// editResult is the JSON output of commands that change the router.
type editResult struct {
	portEdit
	Applied bool `json:"applied"`
}

// editPorts plans, shows, confirms and saves a change to the port rules.
func (a *app) editPorts(cmd *cobra.Command, w writeFlags, plan planFunc) error {
	tty := term.IsTerminal(int(os.Stdin.Fd()))
	if !w.dryRun && !w.yes && !tty {
		return errors.New("refusing to change the router without confirmation: use --yes or --dry-run")
	}
	return a.session(cmd, func(ctx context.Context, r *router.Router) error {
		ed, err := router.Editable(r.NAT.Forwards)
		if err != nil {
			return err
		}
		rules, err := ed.List(ctx)
		if err != nil {
			return err
		}
		e, err := plan(rules)
		if err != nil {
			return err
		}
		msg := cmd.ErrOrStderr()
		if e.Before != nil && e.After != nil && *e.Before == *e.After {
			fmt.Fprintln(msg, "Nothing to change.")
			return a.printEdit(cmd.OutOrStdout(), e, false)
		}
		if err := ed.Check(ctx, e); err != nil {
			return err
		}
		showEdit(msg, e)
		if w.dryRun {
			fmt.Fprintln(msg, "Dry run: nothing was changed.")
			return a.printEdit(cmd.OutOrStdout(), e, false)
		}
		if !w.yes {
			if err := confirm(cmd.Context(), msg, cmd.InOrStdin()); err != nil {
				return err
			}
		}
		// Time spent at the prompt does not count.
		ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
		defer cancel()
		if err := router.Save(ctx, ed, e); err != nil {
			return err
		}
		fmt.Fprintln(msg, "Done. The router confirms the change.")
		return a.printEdit(cmd.OutOrStdout(), e, true)
	})
}

func (a *app) printEdit(w io.Writer, e portEdit, applied bool) error {
	if !a.json {
		return nil
	}
	return a.print(w, editResult{e, applied}, nil)
}

func showEdit(w io.Writer, e portEdit) {
	line := func(sign string, r *router.PortForward) {
		if r == nil {
			return
		}
		state := "enabled"
		if !r.Enabled {
			state = "disabled"
		}
		fmt.Fprintf(w, "%s %s: %s %s -> %s port %s, %s\n", sign, printable(r.Name), r.Protocol, r.External, r.Target, r.Internal, state)
	}
	line("-", e.Before)
	line("+", e.After)
}

func confirm(ctx context.Context, w io.Writer, in io.Reader) error {
	fmt.Fprint(w, "Make this change? [y/N] ")
	answer, err := await(ctx, func() (string, error) { return bufio.NewReader(in).ReadString('\n') })
	if err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(w)
		return err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("cancelled; nothing was changed")
}

func parseProtocol(s string) (router.Protocol, error) {
	switch strings.ToLower(s) {
	case "tcp":
		return router.TCP, nil
	case "udp":
		return router.UDP, nil
	case "both", "tcp+udp":
		return router.TCPUDP, nil
	}
	return "", fmt.Errorf("--protocol: %q is not tcp, udp or both", s)
}

func parseRange(s string) (router.PortRange, error) {
	from, to, ranged := strings.Cut(s, "-")
	if !ranged {
		to = from
	}
	a, err1 := strconv.ParseUint(from, 10, 16)
	b, err2 := strconv.ParseUint(to, 10, 16)
	r := router.PortRange{From: uint16(a), To: uint16(b)}
	if err1 != nil || err2 != nil || !r.Valid() {
		return router.PortRange{}, fmt.Errorf("%q is not a port or range", s)
	}
	return r, nil
}
