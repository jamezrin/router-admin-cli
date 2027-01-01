package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jamezrin/router-admin-cli/router"
)

// writeFlags are shared by every command that changes the router.
type writeFlags struct {
	dryRun, yes, allowDisconnect, allowUntested bool

	// phrase, if any, has to be typed to confirm, instead of "y".
	phrase, typed string
}

func (w *writeFlags) register(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().BoolVar(&w.dryRun, "dry-run", false, "check and show the change without making it")
	cmd.Flags().BoolVarP(&w.yes, "yes", "y", false, "do not ask for confirmation")
	cmd.Flags().BoolVar(&w.allowDisconnect, "allow-disconnect", false, "with --yes, also accept changes that may lock you out")
	w.registerUntested(cmd)
	return cmd
}

// registerPhrase is register for commands that must not be confirmed out of
// habit: they have no --yes, and phrase has to be typed.
func (w *writeFlags) registerPhrase(cmd *cobra.Command, phrase string) *cobra.Command {
	w.phrase = phrase
	cmd.Flags().BoolVar(&w.dryRun, "dry-run", false, "check and show the change without making it")
	cmd.Flags().StringVar(&w.typed, "confirm", "", fmt.Sprintf("confirm without being asked, by giving the word %q", phrase))
	w.registerUntested(cmd)
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if !cmd.Flags().Changed("confirm") {
			return nil
		}
		if w.typed != phrase {
			return fmt.Errorf("--confirm must be %q", phrase)
		}
		w.yes, w.allowDisconnect = true, true
		return nil
	}
	return cmd
}

func (w *writeFlags) registerUntested(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&w.allowUntested, "allow-untested", false, "accept changes never tried on this model and firmware")
}

// accept turns ErrUntested into a warning if the user accepts the risk. A dry
// run has none.
func (w writeFlags) accept(cmd *cobra.Command, err error) error {
	if !errors.Is(err, router.ErrUntested) {
		return err
	}
	if !w.allowUntested && !w.dryRun {
		return fmt.Errorf("%w; try --dry-run first, and --allow-untested to accept the risk", err)
	}
	fmt.Fprintln(cmd.ErrOrStderr(), "Warning: this was never tried on this model and firmware.")
	return nil
}

// kind tells the generic write commands how to handle one type of item.
type kind[T router.Item[T]] struct {
	noun string
	pick func(*router.Router) router.Lister[T]
	// keys returns what identifies an item on the command line.
	keys     func(T) []string
	describe func(T) string
	// after runs once a change to items was saved or planned. Optional.
	after func(ctx context.Context, r *router.Router, msg io.Writer)
}

// find returns the only item with a key.
func (k kind[T]) find(items []T, key string) (T, error) {
	var (
		zero   T
		found  []T
		labels []string
	)
	for _, v := range items {
		for _, x := range k.keys(v) {
			if x != "" && strings.EqualFold(x, key) {
				found = append(found, v)
				labels = append(labels, strings.Join(k.keys(v), " "))
				break
			}
		}
	}
	switch len(found) {
	case 0:
		return zero, fmt.Errorf("no %s matches %q", k.noun, key)
	case 1:
		return found[0], nil
	}
	return zero, fmt.Errorf("%q matches several %ss: %s", key, k.noun, strings.Join(labels, ", "))
}

// addItem adds v.
func addItem[T router.Item[T]](a *app, cmd *cobra.Command, w writeFlags, k kind[T], v T) error {
	return editItems(a, cmd, w, k, func([]T) (router.Edit[T], error) { return router.Edit[T]{After: &v}, nil })
}

// replaceItem applies change to the item with a key.
func replaceItem[T router.Item[T]](a *app, cmd *cobra.Command, w writeFlags, k kind[T], key string, change func(*T) error) error {
	return editItems(a, cmd, w, k, func(items []T) (e router.Edit[T], err error) {
		before, err := k.find(items, key)
		if err != nil {
			return e, err
		}
		after := before
		if err := change(&after); err != nil {
			return e, err
		}
		return router.Edit[T]{Before: &before, After: &after}, nil
	})
}

// removeCmd builds the command that removes an item.
func removeCmd[T router.Item[T]](a *app, k kind[T], arg string) *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "rm <" + arg + ">", Short: "Remove a " + k.noun, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return editItems(a, cmd, w, k, func(items []T) (router.Edit[T], error) {
				v, err := k.find(items, args[0])
				return router.Edit[T]{Before: &v}, err
			})
		},
	})
}

// toggleCmds builds the commands that turn an item on and off.
func toggleCmds[T router.Item[T]](a *app, k kind[T], arg string, set func(v *T, enabled bool)) []*cobra.Command {
	build := func(verb, short string, enabled bool) *cobra.Command {
		var w writeFlags
		return w.register(&cobra.Command{
			Use: verb + " <" + arg + ">", Short: short + " a " + k.noun, Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return replaceItem(a, cmd, w, k, args[0], func(v *T) error {
					set(v, enabled)
					return nil
				})
			},
		})
	}
	return []*cobra.Command{build("enable", "Turn on", true), build("disable", "Turn off", false)}
}

// editItems plans, shows, confirms and saves a change to a list.
func editItems[T router.Item[T]](a *app, cmd *cobra.Command, w writeFlags, k kind[T], plan func([]T) (router.Edit[T], error)) error {
	return planItems(a, cmd, w, k, func(_ context.Context, _ *router.Router, items []T) (router.Edit[T], error) { return plan(items) })
}

// planItems is editItems for changes that depend on other features.
func planItems[T router.Item[T]](a *app, cmd *cobra.Command, w writeFlags, k kind[T], plan func(context.Context, *router.Router, []T) (router.Edit[T], error)) error {
	return a.writeSession(cmd, w, func(ctx context.Context, r *router.Router) error {
		ed, err := router.Editable(k.pick(r))
		if err := w.accept(cmd, err); err != nil {
			return err
		}
		items, err := ed.List(ctx)
		if err != nil {
			return err
		}
		e, err := plan(ctx, r, items)
		if err != nil {
			return err
		}
		c, err := router.Plan(ctx, ed, e)
		if err != nil {
			return err
		}
		if err := a.make(ctx, cmd, w, c, func(v any) string { return k.describe(v.(T)) }); err != nil {
			return err
		}
		if k.after != nil && e.After != nil {
			k.after(ctx, r, cmd.ErrOrStderr())
		}
		return nil
	})
}

// editSetting plans, shows, confirms and saves a change to a setting. Its set
// changes a copy of the current value.
func editSetting[T any](a *app, cmd *cobra.Command, w writeFlags, pick func(*router.Router) router.Reader[T], describe func(T) string, set func(*T) error) error {
	return a.writeSession(cmd, w, func(ctx context.Context, r *router.Router) error {
		s, err := router.Changeable(pick(r))
		if err := w.accept(cmd, err); err != nil {
			return err
		}
		before, err := s.Get(ctx)
		if err != nil {
			return err
		}
		after := before
		if err := set(&after); err != nil {
			return err
		}
		c, err := router.PlanSetting(ctx, s, router.Edit[T]{Before: &before, After: &after})
		if err != nil {
			return err
		}
		return a.make(ctx, cmd, w, c, func(v any) string { return describe(v.(T)) })
	})
}

// writeSession is session for commands that change the router. It fails early
// if nobody can confirm the change.
func (a *app) writeSession(cmd *cobra.Command, w writeFlags, f func(context.Context, *router.Router) error) error {
	if !w.dryRun && !w.yes && !interactive() {
		return w.unconfirmed()
	}
	return a.session(cmd, f)
}

var errNoConfirmation = errors.New("refusing to change the router without confirmation")

func (w writeFlags) unconfirmed() error {
	flag := "--yes"
	if w.phrase != "" {
		flag = "--confirm " + w.phrase
	}
	return fmt.Errorf("%w: use %s or --dry-run", errNoConfirmation, flag)
}

// interactive reports whether there is someone to ask. Tests replace it.
var interactive = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// changeResult is the JSON output of commands that change the router.
type changeResult struct {
	Before  any           `json:"before"`
	After   any           `json:"after"`
	Applied bool          `json:"applied"`
	Impact  router.Impact `json:"impact,omitzero"`
}

// make shows, confirms and makes a change. Every command that changes the
// router ends here.
func (a *app) make(ctx context.Context, cmd *cobra.Command, w writeFlags, c router.Change, describe func(any) string) error {
	msg := cmd.ErrOrStderr()
	result := func(applied bool) error {
		if !a.json {
			return nil
		}
		return a.print(cmd.OutOrStdout(), changeResult{c.Before, c.After, applied, c.Impact}, nil)
	}
	if c.Unchanged {
		fmt.Fprintln(msg, "Nothing to change.")
		return result(false)
	}
	if c.Before != nil {
		fmt.Fprintln(msg, "-", printable(describe(c.Before)))
	}
	if c.After != nil {
		fmt.Fprintln(msg, "+", printable(describe(c.After)))
	}
	for _, name := range c.Secrets {
		fmt.Fprintf(msg, "* %s changed\n", name)
	}
	if c.Impact.Warning != "" {
		fmt.Fprintf(msg, "Warning: %s.\n", printable(c.Impact.Warning))
	}
	if c.Impact.Lockout {
		fmt.Fprintln(msg, "Warning: this may lock you out of the router.")
	}
	if c.Impact.Reverts {
		fmt.Fprintln(msg, "The router will undo it by itself if it does not work.")
	}
	switch {
	case w.dryRun:
		fmt.Fprintln(msg, "Dry run: nothing was changed.")
		return result(false)
	case w.yes && c.Impact.Lockout && !c.Impact.Reverts && !w.allowDisconnect:
		return errors.New("refusing a change that may lock you out: add --allow-disconnect to --yes")
	case !w.yes && !interactive():
		return w.unconfirmed()
	case !w.yes:
		if err := confirm(cmd.Context(), msg, cmd.InOrStdin(), w.phrase); err != nil {
			return err
		}
	}
	// Time spent at the prompt does not count.
	ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
	defer cancel()
	back := c.Impact.Reconnect
	if back != nil || c.Impact.Settle > 0 {
		fmt.Fprintln(msg, "Making the change and waiting for the router. This can take some minutes.")
	}
	err := c.Do(ctx)
	if back != nil && back.Address.IsValid() && (err == nil || errors.Is(err, router.ErrDisconnected)) {
		fmt.Fprintf(msg, "Note: from now on, use --host %s\n", back.Address)
	}
	if err != nil {
		return err
	}
	if c.Verified {
		fmt.Fprintln(msg, "Done. The router confirms the change.")
	} else {
		fmt.Fprintln(msg, "Done.")
	}
	return result(true)
}

// confirm asks for "y", or for phrase if there is one.
func confirm(ctx context.Context, w io.Writer, in io.Reader, phrase string) error {
	question, accepted := "Make this change? [y/N] ", []string{"y", "yes"}
	if phrase != "" {
		question, accepted = fmt.Sprintf("Type %q to confirm: ", phrase), []string{phrase}
	}
	ok, err := ask(ctx, w, in, question, accepted...)
	if err == nil && !ok {
		err = errors.New("cancelled; nothing was changed")
	}
	return err
}

// ask reports whether the answer to question is one of accepted.
func ask(ctx context.Context, w io.Writer, in io.Reader, question string, accepted ...string) (bool, error) {
	fmt.Fprint(w, question)
	answer, err := await(ctx, func() (string, error) { return bufio.NewReader(in).ReadString('\n') })
	if err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(w)
		return false, err
	}
	return slices.Contains(accepted, strings.ToLower(strings.TrimSpace(answer))), nil
}
