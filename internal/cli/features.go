package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// featureSupport adds the limits to the JSON output.
type featureSupport struct {
	router.Support
	Limits any `json:"limits,omitempty"`
}

func (a *app) featuresCmd() *cobra.Command {
	return a.featureCmd("features", "Show what this program can do with your router", func(ctx context.Context, r *router.Router, notes io.Writer) (any, [][]string, error) {
		var (
			out  []featureSupport
			rows [][]string
		)
		for _, s := range router.Features(r) {
			f := featureSupport{Support: s}
			// Some routers have to be asked, so only do it if the limits are shown.
			if a.json {
				limits, err := s.Limits(ctx)
				if err != nil {
					fmt.Fprintf(notes, "warning: %s: could not read the limits: %v\n", s.Name, err)
				}
				f.Limits = limits
			}
			out = append(out, f)
			rows = append(rows, []string{s.Name, accessText(s), s.Summary})
		}
		return out, rows, nil
	})
}

func accessText(s router.Support) string {
	text := map[router.Access]string{
		router.AccessNone:      "not supported",
		router.AccessReadWrite: "read, write",
	}[s.Access]
	if text == "" {
		text = string(s.Access)
	}
	switch {
	case s.Untested && s.Access == router.AccessReadWrite:
		return "read only (changes are untested on this model)"
	case s.Untested:
		return text + " (untested on this model)"
	}
	return text
}
