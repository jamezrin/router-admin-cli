package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestVoIPAccounts(t *testing.T) {
	r := open(t, newFakeRouter(t))
	equal(t, list(t, r.VoIP.Accounts), []router.VoIPAccount{{ID: "1", Name: "1", Enabled: true, Provider: "provider", Number: "900000001"}})
	equal(t, list(t, r.VoIP.Providers), []router.VoIPProvider{{
		ID: "1", Name: "provider", Enabled: true, Domain: "example.com", Server: "sip.example.com:5060", Registrar: "reg.example.com:5060",
		Proxy: "203.0.113.15:5070", LocalPort: 5070, Transport: "UDP", RTP: ports(50000, 51000), DTMF: "RFC2833", Fax: "T38", ExpirySeconds: 600,
	}})

	for name, id := range map[string]string{sipAccountsPage: "SIP_Account_Value_1", sipProvidersPage: "SIP_SProvider_Name_1"} {
		page := strings.Replace(fixture(t, name+".html"), id, "renamed", 1)
		r := saved(t, map[string]string{name: page})
		_, accounts := r.VoIP.Accounts.List(t.Context())
		if name == sipProvidersPage {
			_, accounts = r.VoIP.Providers.List(t.Context())
		}
		if accounts == nil {
			t.Errorf("%s: no error for a table with an unreadable row", name)
		}
	}
}
