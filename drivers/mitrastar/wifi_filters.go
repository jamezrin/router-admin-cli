package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const maxFilterDevices = 28 // in each network

// wifiFilterModes are in the order of their codes.
var wifiFilterModes = []router.FilterMode{router.FilterOff, router.FilterDeny, router.FilterAllow}

func (b band) filterPage() string { return b.radio + "_MACAuthentication.cgi" }

func (d device) filters(ctx context.Context) ([]router.WiFiFilter, error) {
	var out []router.WiFiFilter
	for _, b := range bands {
		of, err := d.bandFilters(ctx, b)
		if err != nil {
			return nil, err
		}
		out = append(out, of...)
	}
	return out, nil
}

// bandFilters returns the filters of a band, by the index of their network.
func (d device) bandFilters(ctx context.Context, b band) ([]router.WiFiFilter, error) {
	p, err := d.page(ctx, b.filterPage())
	if err != nil {
		return nil, err
	}
	var out []router.WiFiFilter
	for i, o := range p.doc.Find(`select[name="wlSsidIdx"] option`).EachIter() {
		if o.AttrOr("value", "") != strconv.Itoa(i) {
			p.fail("the networks are not in order")
		}
		code := p.atoi("the mode", p.input(fmt.Sprintf("FltMacMode%d", i)))
		if code < 0 || code >= len(wifiFilterModes) {
			p.fail("unknown mode %d", code)
			break
		}
		out = append(out, router.WiFiFilter{Network: networkID(b, i), SSID: o.Text(), Band: b.name, Mode: wifiFilterModes[code]})
	}
	if n := d.profile.ssidsPerBand; len(out) == 0 || n != 0 && len(out) != n {
		p.fail("found %d networks", len(out))
	}
	return out, p.err
}

var (
	filterListRe = regexp.MustCompile(`macAddr\s*=\s*new Array\(([^)]*)\)`)
	filterSlotRe = regexp.MustCompile(`"([^"]*)"`)
)

// filterMACs reads the list of a network from the dialog that adds to it. The
// table of the panel depends on the network that was last chosen in it.
func (d device) filterMACs(ctx context.Context, b band, index int) ([]string, error) {
	p, err := d.page(ctx, fmt.Sprintf("%s_macfilter_add.cgi?ssididx=%d", b.radio, index))
	if err != nil {
		return nil, err
	}
	if got := p.input("wlSsidIdx"); got != strconv.Itoa(index) {
		p.fail("asked for network %d but got %q", index, got)
	}
	slots := filterSlotRe.FindAllStringSubmatch(p.find(filterListRe, "the list of devices"), -1)
	if len(slots) == 0 { // free ones are there too
		p.fail("the list of devices is not readable")
	}
	var out []string
	for _, m := range slots {
		if m[1] == "" || m[1] == "N/A" {
			continue
		}
		if hw, err := net.ParseMAC(m[1]); err != nil || len(hw) != 6 {
			p.fail("%q is not a MAC address", m[1])
		}
		out = append(out, mac(m[1]))
	}
	return out, p.err
}

func (d device) filterDevices(ctx context.Context) ([]router.WiFiFilterDevice, error) {
	filters, err := d.filters(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.WiFiFilterDevice
	for _, f := range filters {
		b, i, _ := findNetwork(f.Network)
		macs, err := d.filterMACs(ctx, b, i)
		if err != nil {
			return nil, err
		}
		for _, m := range macs {
			out = append(out, router.WiFiFilterDevice{Network: f.Network, SSID: f.SSID, Band: f.Band, MAC: m})
		}
	}
	return out, nil
}

// filter returns the filter of a network with its list, or ErrStale if there is
// no such network.
func (d device) filter(ctx context.Context, network string) (f router.WiFiFilter, macs []string, err error) {
	b, i, ok := findNetwork(network)
	if !ok {
		return f, nil, router.ErrStale
	}
	all, err := d.bandFilters(ctx, b)
	if err != nil {
		return f, nil, err
	}
	if i >= len(all) {
		return f, nil, router.ErrStale
	}
	macs, err = d.filterMACs(ctx, b, i)
	return all[i], macs, err
}

func (d device) postFilter(ctx context.Context, network string, form url.Values) error {
	b, i, _ := findNetwork(network)
	form.Set("saveflag", "1")
	form.Set("wlSsidIdx", strconv.Itoa(i))
	return d.post(ctx, "/cgi-bin/"+b.filterPage(), form)
}

// filterEditor implements router.Editor.
type filterEditor struct{ writer }

var _ router.Impacter[router.Edit[router.WiFiFilter]] = filterEditor{}

func (w filterEditor) List(ctx context.Context) ([]router.WiFiFilter, error) { return w.filters(ctx) }

func (w filterEditor) Check(ctx context.Context, e router.Edit[router.WiFiFilter]) error {
	switch {
	case e.Before == nil && e.After == nil:
		return errEmptyEdit
	case e.Before == nil || e.After == nil:
		return errors.New("every network has one filter: it can only be turned on or off")
	}
	now, macs, err := w.filter(ctx, e.Before.Network)
	if err != nil {
		return err
	}
	if now != *e.Before {
		return router.ErrStale
	}
	want := now
	want.Mode = e.After.Mode
	switch {
	case *e.After != want:
		return errors.New("only the mode of a filter can change")
	case !slices.Contains(wifiFilterModes, want.Mode):
		return fmt.Errorf("the mode of a filter cannot be %q", want.Mode)
	case want.Mode == router.FilterAllow && len(macs) == 0:
		return errors.New("the list is empty, so nobody could join: add devices first")
	}
	return nil
}

func (w filterEditor) Apply(ctx context.Context, e router.Edit[router.WiFiFilter]) error {
	if err := w.Check(ctx, e); err != nil {
		return err
	}
	return w.postFilter(ctx, e.Before.Network, url.Values{
		"wlFltMacMode": {strconv.Itoa(slices.Index(wifiFilterModes, e.After.Mode))},
		"wlanWEPFlag":  {"1"}, // change the mode
		"disableWPS":   {"1"}, // the page always sends it
	})
}

// Impact implements router.Impacter.
func (w filterEditor) Impact(ctx context.Context, e router.Edit[router.WiFiFilter]) (router.Impact, error) {
	_, macs, err := w.filter(ctx, e.Before.Network)
	if err != nil {
		return router.Impact{}, err
	}
	var warnings []string
	if e.After.Mode == router.FilterAllow {
		warnings = append(warnings, fmt.Sprintf("only the %d devices of the list can join %q", len(macs), e.After.SSID))
	}
	if strings.HasSuffix(e.Before.Network, "-0") {
		warnings = append(warnings, fmt.Sprintf("the router may turn WPS off on %s", e.After.Band))
	}
	return w.filterImpact(ctx, *e.After, macs, warnings)
}

// filterImpact tells if a filter, as it will be, shuts this computer out.
func (d device) filterImpact(ctx context.Context, f router.WiFiFilter, macs, warnings []string) (router.Impact, error) {
	own, err := d.ownStations(ctx)
	if err != nil {
		return router.Impact{}, err
	}
	warnings = append([]string{fmt.Sprintf("devices on the %s WiFi may lose their connection for some seconds", f.Band)}, warnings...)
	out := router.Impact{Warning: strings.Join(warnings, "; "), Settle: wifiSettle}
	for _, s := range own {
		if s.Band != f.Band {
			continue
		}
		out.Reconnect = &router.Reconnect{}
		listed := slices.Contains(macs, s.MAC)
		if s.SSID == f.SSID && (f.Mode == router.FilterAllow && !listed || f.Mode == router.FilterDeny && listed) {
			out.Lockout = true
		}
	}
	return out, nil
}

// filterDeviceEditor implements router.Editor.
type filterDeviceEditor struct{ writer }

var _ router.Impacter[router.Edit[router.WiFiFilterDevice]] = filterDeviceEditor{}

func (w filterDeviceEditor) Limits(context.Context) (any, error) {
	return struct {
		MaxPerNetwork int `json:"max_per_network"`
	}{maxFilterDevices}, nil
}

func (w filterDeviceEditor) List(ctx context.Context) ([]router.WiFiFilterDevice, error) {
	return w.filterDevices(ctx)
}

func (w filterDeviceEditor) Check(ctx context.Context, e router.Edit[router.WiFiFilterDevice]) error {
	_, _, err := w.prepare(ctx, e)
	return err
}

// prepare checks e and returns the filter with its list as it will be.
func (w filterDeviceEditor) prepare(ctx context.Context, e router.Edit[router.WiFiFilterDevice]) (router.WiFiFilter, []string, error) {
	x := e.Before
	switch {
	case e.Before == nil && e.After == nil:
		return router.WiFiFilter{}, nil, errEmptyEdit
	case e.Before != nil && e.After != nil:
		return router.WiFiFilter{}, nil, errors.New("this router cannot replace a device in one step: add one and remove the other")
	case x == nil:
		x = e.After
	}
	f, macs, err := w.filter(ctx, x.Network)
	if err != nil {
		return f, nil, err
	}
	if x.SSID != f.SSID || x.Band != f.Band {
		return f, nil, router.ErrStale
	}
	listed := slices.Contains(macs, x.MAC)
	if e.Before != nil {
		if !listed {
			return f, nil, router.ErrStale
		}
		if f.Mode == router.FilterAllow && len(macs) == 1 {
			return f, nil, errors.New("this is the last device that can join: first turn the filter off")
		}
		return f, slices.DeleteFunc(macs, func(m string) bool { return m == x.MAC }), nil
	}
	hw, err := net.ParseMAC(x.MAC)
	switch {
	case err != nil || len(hw) != 6 || hw.String() != x.MAC:
		return f, nil, fmt.Errorf("%q is not a MAC address like 01:23:45:67:89:ab", x.MAC)
	case hw[0]&1 != 0 || x.MAC == "00:00:00:00:00:00":
		return f, nil, fmt.Errorf("%s does not identify a single device", x.MAC)
	case listed:
		return f, nil, fmt.Errorf("%s is already in the list of %q", x.MAC, x.SSID)
	case len(macs) >= maxFilterDevices:
		return f, nil, fmt.Errorf("the list of %q already has %d devices, its maximum", x.SSID, maxFilterDevices)
	}
	return f, append(macs, x.MAC), nil
}

func (w filterDeviceEditor) Apply(ctx context.Context, e router.Edit[router.WiFiFilterDevice]) error {
	f, _, err := w.prepare(ctx, e)
	if err != nil {
		return err
	}
	if e.After != nil {
		return w.postFilter(ctx, f.Network, url.Values{
			"wlanWEPFlag": {"3"}, // add
			"MACAddr":     {strings.ToUpper(e.After.MAC)},
		})
	}
	form := url.Values{
		"wlanWEPFlag": {"4"}, // delete
		"delMAC":      {strings.ToUpper(e.Before.MAC)},
		// The page sends 0 only for the last device of an allow list, which
		// prepare refuses.
		"disableWPS": {"1"},
	}
	if f.Band == router.Band24 {
		form.Set("empty", "")
	}
	return w.postFilter(ctx, f.Network, form)
}

// Impact implements router.Impacter.
func (w filterDeviceEditor) Impact(ctx context.Context, e router.Edit[router.WiFiFilterDevice]) (router.Impact, error) {
	f, macs, err := w.prepare(ctx, e)
	if err != nil {
		return router.Impact{}, err
	}
	warnings := []string{"the router may keep one list for the networks of both bands, so this can change them all"}
	out, err := w.filterImpact(ctx, f, macs, warnings)
	if err != nil {
		return out, err
	}
	all, err := w.filters(ctx)
	if err != nil {
		return out, err
	}
	for _, other := range all {
		if other.Mode == router.FilterOff || other.Network == f.Network {
			continue
		}
		i, err := w.filterImpact(ctx, other, macs, nil)
		if err != nil {
			return out, err
		}
		out.Lockout = out.Lockout || i.Lockout
		if i.Reconnect != nil {
			out.Reconnect = i.Reconnect
		}
	}
	return out, nil
}

var _ router.Spreader[router.WiFiFilterDevice] = filterDeviceEditor{}

// Spread implements router.Spreader: a device added to the list of one network
// appeared in those of all of them, and was removed from all too.
func (w filterDeviceEditor) Spread(ctx context.Context, want []router.WiFiFilterDevice, e router.Edit[router.WiFiFilterDevice]) ([]router.WiFiFilterDevice, error) {
	if e.After == nil {
		return slices.DeleteFunc(want, func(x router.WiFiFilterDevice) bool { return x.MAC == e.Before.MAC }), nil
	}
	all, err := w.filters(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range all {
		x := router.WiFiFilterDevice{Network: f.Network, SSID: f.SSID, Band: f.Band, MAC: e.After.MAC}
		if !slices.Contains(want, x) {
			want = append(want, x)
		}
	}
	return want, nil
}
