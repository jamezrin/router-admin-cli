package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	dmzPage = "dmz.cgi"
	noDMZ   = "0.0.0.0"
)

func (d device) dmz(ctx context.Context) (router.DMZ, error) {
	v, _, err := d.dmzHost(ctx)
	return v, err
}

// dmzHost also returns the index of the WAN connection.
func (d device) dmzHost(ctx context.Context) (router.DMZ, string, error) {
	p, err := d.page(ctx, dmzPage)
	if err != nil {
		return router.DMZ{}, "", err
	}
	// The page shows the host of one connection, and has only been seen with one.
	wans := p.byID("NAT_DMZ_Index").Find("option")
	if n := wans.Length(); n != 1 {
		p.fail("found %d WAN connections instead of 1", n)
	}
	v := router.DMZ{Interface: clean(wans.Text())}
	if host := p.input("dmzHostIP"); host != noDMZ {
		v.Host = p.addr("dmzHostIP", host)
	}
	return v, p.input("DMZ_Index"), p.err
}

func newDMZSetting(w writer) router.Setting[router.DMZ] {
	return setting[router.DMZ]{writer: w, name: dmzPage, read: w.dmz, form: w.dmzForm, warning: func(after router.DMZ) string {
		if !after.Host.IsValid() {
			return ""
		}
		return fmt.Sprintf("every port of %s is exposed to the Internet, except those that port rules send elsewhere", after.Host)
	}}
}

func (d device) dmzForm(ctx context.Context, before, after router.DMZ) (url.Values, error) {
	if after.Interface != before.Interface {
		return nil, errors.New("the WAN connection of the DMZ cannot be changed")
	}
	_, index, err := d.dmzHost(ctx)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"reloadFlag": {"1"},
		"dmzFlag":    {"1"},
		"dmz_active": {"No"},
		"dmzHostIP":  {noDMZ},
		"dmz_index":  {index},
	}
	if after.Host == (netip.Addr{}) {
		return form, nil
	}
	lan, err := lanSettings{writer{device: d}}.Get(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkTarget(after.Host, lan.IP); err != nil {
		return nil, err
	}
	form.Set("dmz_active", "Yes")
	form.Set("dmzHostIP", after.Host.String())
	return form, nil
}
