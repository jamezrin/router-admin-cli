package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) logsCmd() *cobra.Command {
	var (
		category, level string
		min             router.LogLevel
		untested        bool
	)
	cmd := a.featureCmd("logs", "Show the system log", func(ctx context.Context, r *router.Router, _ io.Writer) (any, [][]string, error) {
		all, err := listLog(ctx, r.System.Log, category, untested)
		if err != nil {
			return nil, nil, err
		}
		v := []router.LogEntry{}
		for _, e := range all {
			if e.Level.AtLeast(min) {
				v = append(v, e)
			}
		}
		return v, logTable(v), nil
	})
	cmd.Flags().StringVar(&category, "category", "", "show only a category, as named by the router")
	cmd.Flags().BoolVar(&untested, "allow-untested", false, "accept a --category never tried on this model and firmware")
	cmd.Flags().StringVar(&level, "level", "debug", "show only this level and more severe ones: "+logLevelNames())
	cmd.PreRunE = func(*cobra.Command, []string) (err error) {
		if min, err = router.ParseLogLevel(level); err != nil {
			return fmt.Errorf("--level: %w", err)
		}
		return nil
	}
	cmd.AddCommand(a.logActionCmds()...)
	return cmd
}

func listLog(ctx context.Context, l router.Lister[router.LogEntry], category string, untested bool) ([]router.LogEntry, error) {
	if category == "" {
		return router.List(ctx, l)
	}
	c, err := router.ByCategory(l)
	switch {
	case errors.Is(err, router.ErrUntested) && !untested:
		return nil, errors.New("--category was never tried on this model and firmware. It changes what the router's log page shows, and then puts it back; add --allow-untested to accept the risk")
	case err != nil && !errors.Is(err, router.ErrUntested):
		return nil, fmt.Errorf("--category: %w", err)
	}
	return c.ListCategory(ctx, category)
}

func logTable(v []router.LogEntry) [][]string {
	rows := [][]string{{"TIME", "LEVEL", "MESSAGE"}}
	for _, e := range v {
		rows = append(rows, []string{e.Time, string(e.Level), e.Message})
	}
	return rows
}

func logLevelNames() string {
	names := make([]string, len(router.LogLevels))
	for i, l := range router.LogLevels {
		names[i] = string(l)
	}
	return strings.Join(names, ", ")
}
