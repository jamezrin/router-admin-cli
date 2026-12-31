package mitrastar

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	sipAccountsPage   = "sipAccount_list.cgi"
	sipProvidersPage  = "sipServiceProvider_list.cgi"
	sipProviderDialog = "sipServiceProvider_setting.cgi?editnum=%d" // from 0
)

func (d device) voipAccounts(ctx context.Context) ([]router.VoIPAccount, error) {
	p, err := d.page(ctx, sipAccountsPage)
	if err != nil {
		return nil, err
	}
	if !p.has("MLG_SIP_Account_Table") {
		p.fail("account table not found")
	}
	var out []router.VoIPAccount
	for i := 1; p.has(fmt.Sprintf("SIP_Account_Value_%d", i)); i++ {
		out = append(out, router.VoIPAccount{
			ID:       strconv.Itoa(i),
			Name:     p.text(fmt.Sprintf("SIP_Account_Value_%d", i)),
			Enabled:  p.checked(fmt.Sprintf("SIP_Account_Active_%d", i)),
			Provider: p.text(fmt.Sprintf("SIP_Account_SerProv_%d", i)),
			Number:   p.text(fmt.Sprintf("SIP_Account_Num_%d", i)),
		})
	}
	p.wantRows("VoIP accounts", len(out))
	return out, p.err
}

func (d device) voipProviders(ctx context.Context) ([]router.VoIPProvider, error) {
	p, err := d.page(ctx, sipProvidersPage)
	if err != nil {
		return nil, err
	}
	if !p.has("MLG_SIP_Service_Provider_Table") {
		p.fail("provider table not found")
	}
	n := 0
	for p.has(fmt.Sprintf("SIP_SProvider_Name_%d", n+1)) {
		n++
	}
	if p.wantRows("VoIP providers", n); p.err != nil {
		return nil, p.err
	}
	var out []router.VoIPProvider
	for i := range n {
		v, err := d.voipProvider(ctx, i)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// voipProvider reads the dialog of a provider, as the table lacks most fields.
func (d device) voipProvider(ctx context.Context, i int) (router.VoIPProvider, error) {
	p, err := d.page(ctx, fmt.Sprintf(sipProviderDialog, i))
	if err != nil {
		return router.VoIPProvider{}, err
	}
	fax, ok := map[string]string{"0": "G711", "1": "T38"}[p.chosen("FAX_Option")]
	if !ok {
		p.fail("unknown fax option")
	}
	return router.VoIPProvider{
		ID:            strconv.Itoa(i + 1),
		Name:          p.input("SIPSerProNameData"),
		Enabled:       p.checked("SIPSerProvider"),
		Domain:        p.input("SIPSerDomain"),
		Server:        p.hostPort("MainSIPSerAddress", "SIPServerPortData"),
		Registrar:     p.hostPort("RegisterSerAddress", "RegisterServerPorttData"),
		Proxy:         p.hostPort("ServerAddress", "ServerPort"),
		LocalPort:     p.port(p.input("SIPLocalPortData")),
		Transport:     p.input("TransportType_data"),
		RTP:           router.PortRange{From: p.port(p.input("StartPort")), To: p.port(p.input("EndPort"))},
		DTMF:          p.input("DTMFMode_data"),
		Fax:           fax,
		ExpirySeconds: p.atoi("Expiration_Duration", p.input("Expiration_Duration")),
	}, p.err
}

// hostPort joins two fields, or returns "" if the host is not set.
func (p *page) hostPort(host, port string) string {
	h, n := p.input(host), p.input(port)
	if h == "" || h == noAddr {
		return ""
	}
	return net.JoinHostPort(h, n)
}

// wantRows checks that every row of a table with a header was read.
func (p *page) wantRows(what string, read int) {
	if rows := p.doc.Find("tr").Length() - 1; p.err == nil && rows != read {
		p.fail("read %d %s out of %d", read, what, rows)
	}
}
