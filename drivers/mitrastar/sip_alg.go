package mitrastar

import (
	"context"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

const sipALGPage = "SIP_ALG.cgi"

// sipALG goes by the ids of the radio buttons: the value of the one that turns
// it on is "No".
func (d device) sipALG(ctx context.Context) (router.SIPALG, error) {
	p, err := d.page(ctx, sipALGPage)
	if err != nil {
		return router.SIPALG{}, err
	}
	return router.SIPALG{Enabled: p.radio("ALG_SIP")}, p.err
}

func newSIPALGSetting(w writer) router.Setting[router.SIPALG] {
	return setting[router.SIPALG]{writer: w, name: sipALGPage, read: w.sipALG, form: func(_ context.Context, _, after router.SIPALG) (url.Values, error) {
		state := "off"
		if after.Enabled {
			state = "on"
		}
		return url.Values{"saveflag": {"1"}, "ALG_SIP_H": {state}}, nil
	}}
}
