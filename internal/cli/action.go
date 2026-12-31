package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// action tells runAction how to run one type of action.
type action[In, Out any] struct {
	pick func(*router.Router) router.Action[In, Out]
	// describe says what will be done, for the confirmation.
	describe func(In) string
	// show formats one result. Not needed for router.None.
	show func(Out) string
}

// runAction checks, confirms and runs an action, and prints its results as they
// arrive, each as a JSON document with --json. Commands for harmless actions
// need only w.registerUntested.
func runAction[In, Out any](a *app, cmd *cobra.Command, w writeFlags, k action[In, Out], in In) error {
	return a.session(cmd, func(ctx context.Context, r *router.Router) error {
		act, err := router.Runnable(k.pick(r))
		if err := w.accept(cmd, err); err != nil {
			return err
		}
		emit, printErr := emitter(a, cmd, k.show)
		c, err := router.PlanRun(ctx, act, in, emit)
		if err != nil {
			return err
		}
		if err := a.do(ctx, cmd, w, c, func(any) string { return k.describe(in) }); err != nil {
			return err
		}
		return *printErr
	})
}

// do is make for actions, as harmless ones need no confirmation.
func (a *app) do(ctx context.Context, cmd *cobra.Command, w writeFlags, c router.Change, describe func(any) string) error {
	if !c.Harmless {
		return a.make(ctx, cmd, w, c, describe)
	}
	if w.dryRun {
		fmt.Fprintln(cmd.ErrOrStderr(), "Dry run: nothing was done.")
		return nil
	}
	return c.Do(ctx)
}

// emitter returns a function that prints the results of an action, and where it
// leaves its first error.
func emitter[Out any](a *app, cmd *cobra.Command, show func(Out) string) (func(Out), *error) {
	first := new(error)
	return func(v Out) {
		v = reveal(a, v)
		var table [][]string
		if !a.json {
			table = [][]string{{show(v)}}
		}
		if err := a.print(cmd.OutOrStdout(), v, table); err != nil && *first == nil {
			*first = err
		}
	}, first
}
