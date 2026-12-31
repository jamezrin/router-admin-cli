package mitrastar

import (
	"context"
	"fmt"

	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) voip(ctx context.Context) (router.VoIPStatus, error) {
	p, err := d.page(ctx, "VoIPStatus_list.cgi")
	if err != nil {
		return router.VoIPStatus{}, err
	}
	// There are three tables: accounts, their calls, and phones.
	for _, id := range []string{"SIPStatus_SIPAccount_Text", "CallStatus_SIPAccount_Text", "PhoneStatus_SIPAccount_Text"} {
		p.text(id)
	}
	s := router.VoIPStatus{Accounts: []router.SIPAccount{}, Phones: []router.Phone{}}
	for i := 1; p.has(fmt.Sprintf("SIPStatus_SIP_Account_%d", i)); i++ {
		sip := func(field string) string { return p.text(fmt.Sprintf("SIPStatus_%s_%d", field, i)) }
		call := func(field string) string { return p.text(fmt.Sprintf("CallStatus_%s_%d", field, i)) }
		a := router.SIPAccount{
			Name:             sip("SIP_Account"),
			Registered:       sip("Register") == "Up",
			LastRegistration: sip("LastRegTime"),
			URL:              sip("SIP_URL"),
			LastIncoming:     sip("LastIncomingNum"),
			LastOutgoing:     sip("LastOutcomingNum"),
			Call:             router.Call{Status: call("Status")},
		}
		if name := call("SIPAccount"); name != a.Name {
			p.fail("the call of account %s belongs to %q", a.Name, name)
		}
		// An idle line shows a duration of 0 with a peer called "None".
		if a.Call.Status != "Idle" {
			a.Call.Peer, a.Call.Duration, a.Call.Codec = call("PeerNumber"), call("Duration"), call("Codec")
		}
		s.Accounts = append(s.Accounts, a)
	}
	for i := 1; p.has(fmt.Sprintf("PhoneStatus_SIPAccount_%d", i)); i++ {
		phone := func(field string) string { return p.text(fmt.Sprintf("PhoneStatus_%s_%d", field, i)) }
		s.Phones = append(s.Phones, router.Phone{
			Name:     phone("SIPAccount"),
			Status:   phone("Status"),
			Outgoing: phone("OutingNum"),
			Incoming: phone("IncomingNum"),
		})
	}
	return s, p.err
}
