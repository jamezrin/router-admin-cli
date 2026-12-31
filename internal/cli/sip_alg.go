package cli

import (
	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var sipALGKind = settingKind[router.SIPALG]{
	pick:     func(r *router.Router) router.Reader[router.SIPALG] { return r.NAT.SIPALG },
	describe: func(s router.SIPALG) string { return "SIP ALG " + onOff(s.Enabled) },
}

func (a *app) sipALGCmd() *cobra.Command {
	cmd := getCmd(a, "sip-alg", "Show and change SIP ALG, which can break phones of other VoIP providers", sipALGKind.pick,
		func(s router.SIPALG) [][]string { return [][]string{{"SIP ALG", onOff(s.Enabled)}} })
	cmd.AddCommand(
		setCmd(a, "on", "Turn on SIP ALG", sipALGKind, func(s *router.SIPALG) { s.Enabled = true }),
		setCmd(a, "off", "Turn off SIP ALG", sipALGKind, func(s *router.SIPALG) { s.Enabled = false }),
	)
	return cmd
}
