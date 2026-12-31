package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// getCmd builds a command that shows one feature with a single value.
func getCmd[T any](a *app, use, short string, pick func(*router.Router) router.Reader[T], table func(T) [][]string) *cobra.Command {
	return a.featureCmd(use, short, func(ctx context.Context, r *router.Router, _ io.Writer) (any, [][]string, error) {
		v, err := router.Get(ctx, pick(r))
		if err != nil {
			return nil, nil, err
		}
		v = reveal(a, v)
		return v, table(v), nil
	})
}

// listCmd builds a command that shows one feature with many values. The first
// table row is the header.
func listCmd[T any](a *app, use, short string, pick func(*router.Router) router.Lister[T], table func([]T) [][]string) *cobra.Command {
	return a.featureCmd(use, short, func(ctx context.Context, r *router.Router, _ io.Writer) (any, [][]string, error) {
		v, err := router.List(ctx, pick(r))
		if err != nil {
			return nil, nil, err
		}
		if v == nil {
			v = []T{} // [] rather than null in JSON
		}
		v = reveal(a, v)
		return v, table(v), nil
	})
}

type readFunc func(ctx context.Context, r *router.Router, notes io.Writer) (value any, table [][]string, err error)

func (a *app) featureCmd(use, short string, read readFunc) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var (
				v     any
				table [][]string
			)
			err := a.session(cmd, func(ctx context.Context, r *router.Router) (err error) {
				v, table, err = read(ctx, r, cmd.ErrOrStderr())
				return err
			})
			if err != nil {
				return err
			}
			return a.print(cmd.OutOrStdout(), v, table)
		},
	}
}
