package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) sessionsCmd() *cobra.Command {
	return a.featureCmd("sessions", "List the open NAT sessions per device", func(ctx context.Context, r *router.Router, notes io.Writer) (any, [][]string, error) {
		v, err := router.List(ctx, r.NAT.Sessions)
		if err != nil {
			return nil, nil, err
		}
		if len(v) == 0 {
			v = []router.ClientSessions{}
			fmt.Fprintln(notes, "Note: the router reports no sessions. Some firmwares have this table but never fill it.")
		}
		return v, sessionTable(v), nil
	})
}

func sessionTable(v []router.ClientSessions) [][]string {
	rows := [][]string{{"NAME", "IP", "MAC", "SESSIONS"}}
	for _, s := range v {
		rows = append(rows, []string{dash(s.Name), addr(s.IP), s.MAC, strconv.Itoa(s.Sessions)})
	}
	return rows
}
