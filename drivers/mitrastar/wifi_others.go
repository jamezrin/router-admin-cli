package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// othersPage is the page with the advanced settings of a radio. As in
// networkPage, it posts all of them.
type othersPage struct {
	*page
	band         band
	form         url.Values
	mode         string
	width, power int
}

// Names of the modes by the code in the pages. Those of 2.4GHz are numbers.
var (
	modes24 = map[string]string{"0": "b+g", "1": "b", "4": "g", "6": "n", "7": "g+n", "9": "b+g+n", "12": "ax", "13": "acng"}
	modes5  = map[string]string{"11ax": "ax", "11ac": "ac", "11n5G": "n", "11an": "a+n", "11a": "a"}
)

func (o *othersPage) modes() map[string]string {
	if o.band.name == router.Band24 {
		return modes24
	}
	return modes5
}

func (d device) othersPage(ctx context.Context, b band) (*othersPage, error) {
	p, err := d.page(ctx, b.radio+"_others.cgi")
	if err != nil {
		return nil, err
	}
	o := &othersPage{page: p, band: b}
	code := p.jsVar("WlModeVal")
	o.mode = o.modes()[code]
	if o.mode == "" {
		p.fail("unknown 802.11 mode %q", code)
	}
	if b.name == router.Band24 {
		o.width = p.atoi("bandwidth", strings.TrimSuffix(p.jsVar("selectedBW"), "MHz"))
		o.power = p.atoi("transmit power", p.jsVar("selectedVal"))
		o.form = url.Values{
			"sysSubmit":        {"Apply"},
			"FragThreshold":    {p.attr("wlFrgThrshld", "value")},
			"WirelessMode":     {code},
			"TxPreamble":       {p.selectedByName("wlPreamble")},
			"TxPower":          {strconv.Itoa(o.power)},
			"HT_BW":            {bit(o.width > 20)},
			"DtimPeriod":       {p.attr("wlDtmIntvl", "value")},
			"HT_GI":            {p.selectedByName("wlShortGI")},
			"ControlSideband":  {p.selectedByName("Ctrl_Sideband")},
			"Coexistence":      {p.selectedByName("OBSS_Coex")},
			"RTS_Threshold":    {p.attr("RTS_Threshold", "value")},
			"BeaconInterval":   {p.attr("Beacon_Interval", "value")},
			"GlobalMaxClients": {p.attr("Global_max_clients", "value")},
			"Pmf":              {p.selectedByName("wlPmf")},
			"EnableUniqueSSID": {p.selectedByName("Unique_SSID")},
		}
		return o, p.err
	}
	o.width = p.atoi("bandwidth", strings.TrimSuffix(p.jsVar("Bandwidth"), "MHz"))
	o.form = url.Values{
		"sysSubmit": {"Apply"},
		// The page posts the value of a list item, which is always 0.
		"Country":            {"0"},
		"Wirelessband":       {code},
		"BeaconInterval":     {p.input("BeaconInterval")},
		"DtimInterval":       {p.input("DTIMInterval")},
		"Beamforming":        {bit(p.checked("Beamforming"))},
		"AirtimeFairness":    {bit(p.checked("Airtime"))},
		"ShortGI":            {p.selectedByName("ShortGI")},
		"EnableScs":          {strconv.FormatBool(p.checked("SCS"))},
		"Pmf":                {p.selectedByName("wlPmf_5G")},
		"EnableTDWR":         {bit(p.checked("TDWR"))},
		"EnableRoaming_flag": {"1"},
		"EnableRoaming":      {p.selectedByName("Roaming")},
		"EnableUniqueSSID":   {p.selectedByName("Unique_SSID")},
		"EnableSDfs":         {bit(p.checked("SDFS"))},
		"Bandwidth":          {strconv.Itoa(o.width)},
	}
	return o, p.err
}

// radioForm returns the form that sets the mode, width and power of r.
func (o *othersPage) radioForm(r router.Radio) (url.Values, error) {
	form := maps.Clone(o.form)
	possible := strings.Split(o.jsVar("PossibleModeList"), ",")
	code := ""
	var names []string
	for _, c := range possible {
		names = append(names, o.modes()[c])
		if o.modes()[c] == r.Mode {
			code = c
		}
	}
	if code == "" {
		return nil, fmt.Errorf("the %s radio has no mode %q; use one of %s", r.Band, r.Mode, strings.Join(names, ", "))
	}
	if widths := o.widths(r.Mode); !slices.Contains(widths, r.WidthMHz) {
		return nil, fmt.Errorf("the %s radio cannot use %d MHz in mode %s; use one of %s", r.Band, r.WidthMHz, r.Mode, numbers(widths))
	}
	if o.band.name == router.Band5 {
		if r.TxPowerPercent != 0 {
			return nil, errors.New("this router cannot change the power of its 5GHz radio")
		}
		form.Set("Wirelessband", code)
		form.Set("Bandwidth", strconv.Itoa(r.WidthMHz))
		return form, o.err
	}
	if powers := strings.Split(o.jsVar("possibleTxPowerList"), ","); !slices.Contains(powers, strconv.Itoa(r.TxPowerPercent)) {
		return nil, fmt.Errorf("the %s radio cannot use %d%% of its power; use one of %s", r.Band, r.TxPowerPercent, strings.Join(powers, ", "))
	}
	form.Set("WirelessMode", code)
	form.Set("HT_BW", bit(r.WidthMHz > 20))
	form.Set("TxPower", strconv.Itoa(r.TxPowerPercent))
	return form, o.err
}

// widths returns the channel widths that the page offers in a mode.
func (o *othersPage) widths(mode string) []int {
	if o.band.name == router.Band24 {
		if mode == "b" || mode == "g" || mode == "b+g" || o.jsVar("bitmapBandwidth") == "1" {
			return []int{20}
		}
		return []int{20, 40}
	}
	limit := 80 // the page hides 160
	switch mode {
	case "a":
		limit = 20
	case "n":
		limit = 40
	}
	var out []int
	for _, s := range strings.Split(o.jsVar("BandwidthList"), ",") {
		if w := o.atoi("BandwidthList", s); w <= limit {
			out = append(out, w)
		}
	}
	return out
}

func numbers(list []int) string {
	text := make([]string, len(list))
	for i, n := range list {
		text[i] = strconv.Itoa(n)
	}
	return strings.Join(text, ", ")
}
