package mitrastar

import (
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestVoIP(t *testing.T) {
	page := fixture(t, "VoIPStatus_list.cgi.html")
	read := func(page string) router.Reader[router.VoIPStatus] {
		return saved(t, map[string]string{"VoIPStatus_list.cgi": page}).VoIP.Status
	}
	want := router.VoIPStatus{
		Accounts: []router.SIPAccount{{
			Name: "SIP1", Registered: true, LastRegistration: "Thu Jan 1 10:00:00 2026", URL: "line1@sip.example",
			Call: router.Call{Status: "Idle"},
		}},
		Phones: []router.Phone{{Name: "Phone1", Status: "On-Hook", Outgoing: "SIP1", Incoming: "SIP1"}},
	}
	equal(t, get(t, read(page)), want)

	busy := strings.NewReplacer(`_Status_1">Idle`, `_Status_1">In call`, `Duration_1">0`, `Duration_1">63`,
		`Codec_1">`, `Codec_1">G711a`, `PeerNumber_1">None`, `PeerNumber_1">600000000`, `Register_1">Up`, `Register_1">Down`).Replace(page)
	want.Accounts[0].Registered = false
	want.Accounts[0].Call = router.Call{Status: "In call", Peer: "600000000", Duration: "63", Codec: "G711a"}
	equal(t, get(t, read(busy)), want)

	for name, page := range map[string]string{
		"other page":         "<html></html>",
		"missing field":      strings.Replace(page, "SIPStatus_Register_1", "renamed", 1),
		"calls out of order": strings.Replace(page, `CallStatus_SIPAccount_1">SIP1`, `CallStatus_SIPAccount_1">SIP2`, 1),
	} {
		if got, err := read(page).Get(t.Context()); err == nil {
			t.Errorf("%s: got %+v, want an error", name, got)
		}
	}
}
