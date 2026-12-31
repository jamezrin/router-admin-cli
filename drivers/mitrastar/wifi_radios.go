package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

// band holds the ids and pages that differ between the two radios.
type band struct {
	name                        router.Band
	radio                       string // as in the names of the pages
	status, ssid, security, mac string
	morePage, moreSuffix        string
	stationPage, stationSuffix  string
	inUse                       string // the channel, in the page of the main network
}

var bands = []band{
	{
		name: router.Band24, radio: "wlan", status: "MLG_Home_Status_Value", ssid: "MLG_Home_WLAN_SSID_Value",
		security: "MLG_Home_Security_Mode_Value", mac: "MLG_WiFi_MAC_Value",
		morePage: "wlan_moreAP.cgi", stationPage: "wlan_staionInfo_list",
		inUse: "OperatingChannel",
	},
	{
		name: router.Band5, radio: "wlan5", status: "MLG_Home_5G_Status_Value", ssid: "MLG_Home_5G_WLAN_SSID_Value",
		security: "MLG_Home_5G_Security_Mode_Value", mac: "MLG_Home_5G_WiFi_MAC_Value",
		morePage: "wlan5_moreAP.cgi", moreSuffix: "_5G",
		stationPage: "wlan5_staionInfo_list", stationSuffix: "_5G",
		inUse: "OperatingChannel5G",
	},
}

func (d device) radios(ctx context.Context) ([]router.Radio, error) {
	status, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.Radio
	for _, b := range bands {
		r, err := d.radioPages(ctx, b)
		if err != nil {
			return nil, err
		}
		r.MAC = mac(status.text(b.mac))
		out = append(out, r.Radio)
	}
	return out, status.err
}

// radioPages are the two that share the settings of a radio.
type radioPages struct {
	router.Radio              // without its MAC address
	main         *networkPage // on, off and channel
	others       *othersPage  // the rest
}

func (d device) radioPages(ctx context.Context, b band) (*radioPages, error) {
	main, err := d.networkPage(ctx, b, 0)
	if err != nil {
		return nil, err
	}
	others, err := d.othersPage(ctx, b)
	if err != nil {
		return nil, err
	}
	r := &radioPages{main: main, others: others}
	r.Radio = router.Radio{
		Name: b.radio, Band: b.name, Enabled: main.radioOn,
		Channel: main.channel(), Mode: others.mode, WidthMHz: others.width, TxPowerPercent: others.power,
	}
	if r.Channel == 0 {
		r.AutoChannel = true
		if r.Enabled {
			r.Channel = int(main.int(b.inUse))
		}
	}
	return r, main.err
}

// radioEditor implements router.Editor.
type radioEditor struct{ writer }

var _ router.Impacter[router.Edit[router.Radio]] = radioEditor{}

func (w radioEditor) List(ctx context.Context) ([]router.Radio, error) { return w.radios(ctx) }

func (w radioEditor) Check(ctx context.Context, e router.Edit[router.Radio]) error {
	_, _, err := w.prepare(ctx, e)
	return err
}

func (w radioEditor) Apply(ctx context.Context, e router.Edit[router.Radio]) error {
	page, form, err := w.prepare(ctx, e)
	if err != nil {
		return err
	}
	return w.post(ctx, "/cgi-bin/"+page, form)
}

// prepare reads the pages of the radio, checks e against them and returns the
// one to write to, with its form.
func (w radioEditor) prepare(ctx context.Context, e router.Edit[router.Radio]) (string, url.Values, error) {
	switch {
	case e.Before == nil && e.After == nil:
		return "", nil, errEmptyEdit
	case e.Before == nil || e.After == nil:
		return "", nil, errors.New("radios cannot be added or removed, only turned on or off")
	}
	b, a := *e.Before, *e.After
	i := slices.IndexFunc(bands, func(x band) bool { return x.radio == b.Name })
	if i < 0 {
		return "", nil, router.ErrStale
	}
	now, err := w.radioPages(ctx, bands[i])
	if err != nil {
		return "", nil, err
	}
	now.MAC = b.MAC // it cannot change
	if now.Radio != b {
		return "", nil, router.ErrStale
	}
	if a.Name != b.Name || a.Band != b.Band || a.MAC != b.MAC {
		return "", nil, errors.New("the name, band and MAC address of a radio cannot change")
	}

	onMain := a.Enabled != b.Enabled || a.AutoChannel != b.AutoChannel || !a.AutoChannel && a.Channel != b.Channel
	onOthers := a.Mode != b.Mode || a.WidthMHz != b.WidthMHz || a.TxPowerPercent != b.TxPowerPercent
	if onMain && onOthers {
		return "", nil, errors.New("this router cannot change the channel or turn the radio on or off together with its mode, width or power: make two changes")
	}
	if onOthers {
		form, err := now.others.radioForm(a)
		return now.others.name, form, err
	}

	form, err := now.main.submit(now.main.WiFiNetwork)
	if err != nil {
		return "", nil, fmt.Errorf("the page of the radio also has the network %s: %w", now.main.SSID, err)
	}
	now.main.form = form
	if a.AutoChannel {
		now.main.setChannel(0)
	} else {
		if possible := strings.Split(now.main.jsVar("PossibleChannels"), ","); !slices.Contains(possible, strconv.Itoa(a.Channel)) {
			return "", nil, fmt.Errorf("the %s radio has no channel %d; use one of %s, or automatic", a.Band, a.Channel, strings.Join(possible, ", "))
		}
		now.main.setChannel(a.Channel)
	}
	form.Set("wlRadio", bit(a.Enabled))
	return now.main.name, form, now.main.err
}

// Impact implements router.Impacter.
func (w radioEditor) Impact(ctx context.Context, e router.Edit[router.Radio]) (router.Impact, error) {
	b, a := *e.Before, *e.After
	warnings := []string{fmt.Sprintf("devices on the %s WiFi may lose their connection for a minute", b.Band)}
	timeout := time.Duration(0) // the default
	i := slices.IndexFunc(bands, func(x band) bool { return x.radio == b.Name })
	now, err := w.radioPages(ctx, bands[i])
	if err != nil {
		return router.Impact{}, err
	}
	if !a.Enabled && b.Enabled {
		warnings[0] = fmt.Sprintf("every device on the %s WiFi is disconnected and cannot come back", b.Band)
	}
	if a.Enabled != b.Enabled || a.AutoChannel != b.AutoChannel || a.Channel != b.Channel {
		warnings = append(warnings, now.main.wpsWarning(now.main.Hidden)...)
	}
	if a.Band == router.Band5 && a.Channel != b.Channel && !a.AutoChannel && a.Channel >= 52 && a.Channel <= 144 {
		wait := "a minute"
		if a.Channel >= 116 && a.Channel <= 128 {
			wait, timeout = "10 minutes", 12*time.Minute
		}
		warnings = append(warnings, fmt.Sprintf("radars also use channel %d, so the router listens for %s before the WiFi comes back, and may move to another channel later", a.Channel, wait))
	}
	if a.Band == router.Band5 && b.AutoChannel && !a.AutoChannel {
		warnings = append(warnings, "a fixed channel turns off scs and smart-dfs of wifi-advanced-5, which stay off afterwards")
	}
	own, err := w.ownStations(ctx)
	if err != nil {
		return router.Impact{}, err
	}
	out := router.Impact{Warning: strings.Join(warnings, "; ")}
	if slices.ContainsFunc(own, func(s router.Station) bool { return s.Radio == b.Name }) {
		out.Lockout = !a.Enabled
		out.Reconnect = &router.Reconnect{Timeout: timeout}
	}
	return out, now.main.err
}
