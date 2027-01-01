package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"github.com/jamezrin/router-admin-cli/router"
)

func (b band) wpsPage() string { return b.radio + "_wps.cgi?SSID_INDEX=0" }

func (d device) wps(ctx context.Context) ([]router.WPS, error) {
	var out []router.WPS
	for _, b := range bands {
		_, on, err := d.wpsForm(ctx, b)
		if err != nil {
			return nil, err
		}
		out = append(out, router.WPS{Radio: b.radio, Band: b.name, Enabled: on})
	}
	return out, nil
}

// wpsForm returns what the WPS page of a band would post now, and whether WPS
// is on. Reading the page does not start a pairing.
func (d device) wpsForm(ctx context.Context, b band) (url.Values, bool, error) {
	p, err := d.page(ctx, b.wpsPage())
	if err != nil {
		return nil, false, err
	}
	on := p.checked("enableWPS")
	if on == p.checked("disableWPS") {
		p.fail("it is not clear whether WPS is on")
	}
	if b.name == router.Band5 {
		return url.Values{
			"saveflag":         {"1"},
			"ConfigState":      {"WPSProcess"},
			"EnabledWPS":       {bit(on)},
			"APMode":           {p.selectedByName("WPS_APModeSelection")},
			"WscConfigState":   {"2"}, // configured
			"SetupLock":        {p.input("SetupLock")},
			"SetupLockedState": {p.input("SetupLockedState")},
			"TriggerType":      {"none"},
		}, on, p.err
	}
	form := url.Values{
		"saveflag":               {"1"},
		"WPSStatus_UnConfigured": {"1"},
		"WpsFlag":                {"4"}, // save
		"UseWPS_Selection":       {bit(on)},
		"WPSLocked":              {"No"},
	}
	for _, name := range []string{"SSID_INDEX", "WPSActiveFlag", "WpsStart", "WpsConfModeAll", "WPSMode_Selection", "WpsReleaseConfig", "WpsConfModeNone", "WPSConfigured", "NewPinCode"} {
		form.Set(name, p.input(name))
	}
	return form, on, p.err
}

// wpsEditor implements router.Editor.
type wpsEditor struct{ writer }

var _ router.Impacter[router.Edit[router.WPS]] = wpsEditor{}

func (w wpsEditor) List(ctx context.Context) ([]router.WPS, error) { return w.wps(ctx) }

var _ router.Spreader[router.WPS] = wpsEditor{}

// Spread implements router.Spreader: turning WPS on or off at 2.4GHz did it at
// 5GHz too, with unique-ssid on. It was not tried without it.
func (w wpsEditor) Spread(_ context.Context, want []router.WPS, e router.Edit[router.WPS]) ([]router.WPS, error) {
	for i := range want {
		want[i].Enabled = e.After.Enabled
	}
	return want, nil
}

func (w wpsEditor) Check(ctx context.Context, e router.Edit[router.WPS]) error {
	_, _, err := w.prepare(ctx, e)
	return err
}

func (w wpsEditor) Apply(ctx context.Context, e router.Edit[router.WPS]) error {
	w.recent = nil // see recentPages
	b, form, err := w.prepare(ctx, e)
	if err != nil {
		return err
	}
	return w.post(ctx, "/cgi-bin/"+b.radio+"_wps.cgi", form)
}

func (w wpsEditor) prepare(ctx context.Context, e router.Edit[router.WPS]) (band, url.Values, error) {
	switch {
	case e.Before == nil && e.After == nil:
		return band{}, nil, errEmptyEdit
	case e.Before == nil || e.After == nil || e.Before.Radio != e.After.Radio || e.Before.Band != e.After.Band:
		return band{}, nil, errors.New("WPS can only be turned on or off")
	}
	i := slices.IndexFunc(bands, func(b band) bool { return b.radio == e.Before.Radio && b.name == e.Before.Band })
	if i < 0 {
		return band{}, nil, router.ErrStale
	}
	b, on := bands[i], e.After.Enabled
	form, now, err := w.wpsForm(ctx, b)
	if err != nil {
		return b, nil, err
	}
	if now != e.Before.Enabled {
		return b, nil, router.ErrStale
	}
	if on {
		if err := w.checkWPS(ctx, b); err != nil {
			return b, nil, err
		}
	}
	if b.name == router.Band5 {
		form.Set("EnabledWPS", bit(on))
	} else {
		form.Set("UseWPS_Selection", bit(on))
		// The page changes this flag with the switch: all methods or none.
		if on != now {
			form.Set("WPSActiveFlag", map[bool]string{true: "7", false: "0"}[on])
		}
	}
	return b, form, nil
}

// checkWPS reports why the main network of a band cannot have WPS.
func (d device) checkWPS(ctx context.Context, b band) error {
	n, err := d.networkPage(ctx, b, 0)
	switch {
	case err != nil:
		return err
	case !n.Enabled:
		return fmt.Errorf("WPS needs the main %s network, which is off", b.name)
	case n.Hidden:
		return fmt.Errorf("WPS does not work with a hidden network: first unhide %q", n.SSID)
	case n.Security == router.SecurityWEP, n.Security == router.SecurityWPA, !n.known:
		return fmt.Errorf("WPS does not work with the security of %q, %s", n.SSID, n.Security)
	}
	return nil
}

const wpsSpreads = "the router may turn it on or off on both bands"

// Impact implements router.Impacter.
func (wpsEditor) Impact(_ context.Context, e router.Edit[router.WPS]) (router.Impact, error) {
	if !e.After.Enabled {
		return router.Impact{Settle: wifiSettle, Warning: wpsSpreads}, nil
	}
	return router.Impact{Settle: wifiSettle, Warning: wpsSpreads + "; WPS lets anyone who can press the button of the router join without the key, and its PIN method is insecure: this panel does not offer it, but does not tell either if the router still accepts it"}, nil
}

// wpsPairing implements router.Action. Only the 5GHz page has code to pair, and
// none of its buttons uses it.
type wpsPairing struct{ writer }

func (w wpsPairing) Check(ctx context.Context, in router.WPSPairing) error {
	_, err := w.prepare(ctx, in)
	return err
}

func (w wpsPairing) prepare(ctx context.Context, in router.WPSPairing) (url.Values, error) {
	i := slices.IndexFunc(bands, func(b band) bool { return b.name == in.Band && (in.Radio == "" || in.Radio == b.radio) })
	if i < 0 {
		return nil, fmt.Errorf("there is no such radio on %s", in.Band)
	}
	b := bands[i]
	if b.name != router.Band5 {
		return nil, fmt.Errorf("this router can only start a pairing on 5GHz: for %s, press its WPS button", b.name)
	}
	form, on, err := w.wpsForm(ctx, b)
	if err != nil {
		return nil, err
	}
	if !on {
		return nil, errors.New("WPS is off: first run router-admin wifi wps on --band 5")
	}
	if err := w.checkWPS(ctx, b); err != nil {
		return nil, err
	}
	form.Set("TriggerType", "pbc")
	return form, nil
}

func (w wpsPairing) Run(ctx context.Context, in router.WPSPairing, _ func(router.None)) error {
	form, err := w.prepare(ctx, in)
	if err != nil {
		return err
	}
	return w.post(ctx, "/cgi-bin/"+bands[1].radio+"_wps.cgi", form)
}

func (wpsPairing) Impact(context.Context, router.WPSPairing) (router.Impact, error) {
	return router.Impact{Warning: "for two minutes, any device nearby can join without the key"}, nil
}

var _ router.Impacter[router.WPSPairing] = wpsPairing{}
