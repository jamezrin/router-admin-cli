package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jamezrin/router-admin-cli/router"
)

// writeFlags are shared by every command that changes the router.
type writeFlags struct{ dryRun, yes bool }

func (w *writeFlags) register(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().BoolVar(&w.dryRun, "dry-run", false, "check and show the change without making it")
	cmd.Flags().BoolVarP(&w.yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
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
	return a.writeSession(cmd, w, func(ctx context.Context, r *router.Router) error {
		ed, err := router.Editable(k.pick(r))
		if err != nil {
			return err
		}
		items, err := ed.List(ctx)
		if err != nil {
			return err
		}
		e, err := plan(items)
		if err != nil {
			return err
		}
		same := e.Before != nil && e.After != nil && *e.Before == *e.After
		if err := change(ctx, a, cmd, w, ed, e, same, k.describe, func(ctx context.Context) error { return router.Save(ctx, ed, e) }); err != nil {
			return err
		}
		if k.after != nil && e.After != nil {
			k.after(ctx, r, cmd.ErrOrStderr())
		}
		return nil
	})
}

// writeSession is session for commands that change the router. It fails early
// if nobody can confirm the change.
func (a *app) writeSession(cmd *cobra.Command, w writeFlags, f func(context.Context, *router.Router) error) error {
	if !w.dryRun && !w.yes && !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("refusing to change the router without confirmation: use --yes or --dry-run")
	}
	return a.session(cmd, f)
}

// editResult is the JSON output of commands that change the router.
type editResult[T any] struct {
	router.Edit[T]
	Applied bool `json:"applied"`
}

// change checks, shows, confirms and saves e.
func change[T any](ctx context.Context, a *app, cmd *cobra.Command, w writeFlags, wr router.Writer[T], e router.Edit[T], same bool, describe func(T) string, save func(context.Context) error) error {
	msg := cmd.ErrOrStderr()
	result := func(applied bool) error {
		if !a.json {
			return nil
		}
		return a.print(cmd.OutOrStdout(), editResult[T]{e, applied}, nil)
	}
	if same {
		fmt.Fprintln(msg, "Nothing to change.")
		return result(false)
	}
	if err := wr.Check(ctx, e); err != nil {
		return err
	}
	if e.Before != nil {
		fmt.Fprintln(msg, "-", printable(describe(*e.Before)))
	}
	if e.After != nil {
		fmt.Fprintln(msg, "+", printable(describe(*e.After)))
	}
	if w.dryRun {
		fmt.Fprintln(msg, "Dry run: nothing was changed.")
		return result(false)
	}
	if !w.yes {
		if err := confirm(cmd.Context(), msg, cmd.InOrStdin()); err != nil {
			return err
		}
	}
	// Time spent at the prompt does not count.
	ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
	defer cancel()
	if err := save(ctx); err != nil {
		return err
	}
	fmt.Fprintln(msg, "Done. The router confirms the change.")
	return result(true)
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
