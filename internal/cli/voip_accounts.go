package cli

import (
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) voipAccountsCmd() *cobra.Command {
	return listCmd(a, "accounts", "List the phone numbers of the router",
		func(r *router.Router) router.Lister[router.VoIPAccount] { return r.VoIP.Accounts },
		func(v []router.VoIPAccount) [][]string {
			rows := [][]string{{"ID", "NAME", "NUMBER", "PROVIDER", "ENABLED"}}
			for _, x := range v {
				rows = append(rows, []string{x.ID, x.Name, dash(x.Number), dash(x.Provider), yesNo(x.Enabled)})
			}
			return rows
		})
}

func (a *app) voipProvidersCmd() *cobra.Command {
	return listCmd(a, "providers", "Show the services that phone numbers connect to",
		func(r *router.Router) router.Lister[router.VoIPProvider] { return r.VoIP.Providers },
		func(v []router.VoIPProvider) [][]string {
			var rows [][]string
			for i, x := range v {
				if i > 0 {
					rows = append(rows, []string{""})
				}
				rows = append(rows,
					[]string{"Provider", x.Name},
					[]string{"Enabled", yesNo(x.Enabled)},
					[]string{"Domain", dash(x.Domain)},
					[]string{"Server", dash(x.Server)},
					[]string{"Registrar", dash(x.Registrar)},
					[]string{"Outbound proxy", dash(x.Proxy)},
					[]string{"Local port", strconv.Itoa(int(x.LocalPort))},
					[]string{"Transport", dash(x.Transport)},
					[]string{"Audio ports", x.RTP.String()},
					[]string{"DTMF", dash(x.DTMF)},
					[]string{"Fax", dash(x.Fax)},
					[]string{"Registers every", (time.Duration(x.ExpirySeconds) * time.Second).String()})
			}
			return rows
		})
}
