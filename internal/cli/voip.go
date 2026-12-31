package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) voipCmd() *cobra.Command {
	cmd := getCmd(a, "voip", "Show the status of phone lines and phones, and change the phone service",
		func(r *router.Router) router.Reader[router.VoIPStatus] { return r.VoIP.Status }, voipTable)
	cmd.AddCommand(a.voipAccountsCmd(), a.voipPhoneCmd(), a.voipProvidersCmd(), a.speedDialCmd())
	return cmd
}

func voipTable(s router.VoIPStatus) [][]string {
	var rows [][]string
	for _, a := range s.Accounts {
		rows = append(rows,
			[]string{a.Name + " registered", yesNo(a.Registered)},
			[]string{a.Name + " last registration", dash(a.LastRegistration)},
			[]string{a.Name + " URL", dash(a.URL)},
			[]string{a.Name + " last incoming", dash(a.LastIncoming)},
			[]string{a.Name + " last outgoing", dash(a.LastOutgoing)},
			[]string{a.Name + " call", callText(a.Call)})
	}
	for _, p := range s.Phones {
		rows = append(rows,
			[]string{p.Name + " status", dash(p.Status)},
			[]string{p.Name + " outgoing number", dash(p.Outgoing)},
			[]string{p.Name + " incoming number", dash(p.Incoming)})
	}
	return rows
}

func callText(c router.Call) string {
	parts := []string{c.Status, c.Peer, c.Duration, c.Codec}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " ")
}
