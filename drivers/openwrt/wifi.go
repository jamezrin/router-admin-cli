package openwrt

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// wlan is the state of a radio or of one of its networks. It has no key.
type wlan struct {
	Phy       string `json:"phy"`
	SSID      string `json:"ssid"`
	BSSID     string `json:"bssid"`
	Mode      string `json:"mode"`
	Channel   int    `json:"channel"`
	Frequency int    `json:"frequency"` // in MHz
}

func (w wlan) band() router.Band {
	switch {
	case w.Frequency >= 5925 && w.Frequency < 7200:
		return router.Band6
	case w.Frequency >= 5000 && w.Frequency < 5925:
		return router.Band5
	case w.Frequency >= 2400 && w.Frequency < 2500:
		return router.Band24
	}
	return ""
}

// wlans returns the state of radios or network devices by name. It has nothing
// for those that are off.
func (d device) wlans(ctx context.Context, names []string) (map[string]wlan, error) {
	out := map[string]wlan{}
	if len(names) == 0 {
		return out, nil
	}
	calls := make([]call, len(names))
	for i, n := range names {
		calls[i] = call{"iwinfo", "info", map[string]string{"device": n}}
	}
	as, err := d.batch(ctx, calls...)
	if err != nil {
		return nil, err
	}
	for i, a := range as {
		var w wlan
		err := a.decode(&w)
		if errors.Is(err, statusNotFound) || errors.Is(err, statusNoData) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", names[i], err)
		}
		out[names[i]] = w
	}
	return out, nil
}

// radio is a router.Radio and the hardware it belongs to.
type radio struct {
	router.Radio
	phy string
}

func (d device) radioList(ctx context.Context) ([]radio, error) {
	sections, err := d.sections(ctx, "wireless", "wifi-device")
	if errors.Is(err, statusNotFound) {
		return nil, nil // a router without WiFi has no such file
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, len(sections))
	for i, s := range sections {
		names[i] = s.name
	}
	state, err := d.wlans(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([]radio, len(sections))
	for i, s := range sections {
		w := state[s.name]
		r := router.Radio{Name: s.name, Band: bandOf(s), Enabled: !s.on("disabled", false), Channel: w.Channel, Mode: s.get("htmode"), MAC: w.BSSID}
		if r.Channel == 0 {
			r.Channel, _ = strconv.Atoi(s.get("channel")) // 0 if it is "auto"
		}
		out[i] = radio{r, w.Phy}
	}
	return out, nil
}

// bandOf returns the band a radio is set to use.
func bandOf(s section) router.Band {
	switch band := s.get("band"); band {
	case "2g":
		return router.Band24
	case "5g":
		return router.Band5
	case "6g":
		return router.Band6
	default:
		return router.Band(band)
	}
}

func (d device) radios(ctx context.Context) ([]router.Radio, error) {
	list, err := d.radioList(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]router.Radio, len(list))
	for i, r := range list {
		out[i] = r.Radio
	}
	return out, nil
}

// networkOptions are the only ones read of a WiFi network. Never add the key.
var networkOptions = []string{"device", "mode", "ssid", "encryption", "disabled"}

// networksPerRequest is how many WiFi networks are asked for at a time.
const networksPerRequest = 16

// networks reads the WiFi networks option by option, by their position, because
// the router sends the key along with a whole section.
func (d device) networks(ctx context.Context) ([]router.WiFiNetwork, error) {
	radios, err := d.radioList(ctx)
	if err != nil || len(radios) == 0 {
		return nil, err
	}
	var out []router.WiFiNetwork
	for first := 0; ; first += networksPerRequest {
		sections, err := d.networkSections(ctx, first)
		if err != nil {
			return nil, err
		}
		for _, s := range sections {
			if mode := s.get("mode"); mode != "" && mode != "ap" {
				continue // the router is a client of another network
			}
			security := s.get("encryption")
			if security == "" {
				security = "none"
			}
			// WiFi 7 networks may use several radios.
			for _, name := range s.options["device"].words() {
				n := router.WiFiNetwork{ID: s.name, SSID: s.get("ssid"), Radio: name, Enabled: !s.on("disabled", false), Security: security}
				if i := slices.IndexFunc(radios, func(r radio) bool { return r.Name == name }); i >= 0 {
					n.Band = radios[i].Band
				}
				out = append(out, n)
			}
		}
		if len(sections) < networksPerRequest {
			return out, nil
		}
	}
}

// networkSections reads the WiFi networks from a position on. They are named by
// position, as "uci" accepts.
func (d device) networkSections(ctx context.Context, first int) ([]section, error) {
	var calls []call
	for i := range networksPerRequest {
		for _, o := range networkOptions {
			calls = append(calls, call{"uci", "get", map[string]string{
				"config": "wireless", "section": fmt.Sprintf("@wifi-iface[%d]", first+i), "option": o,
			}})
		}
	}
	as, err := d.batch(ctx, calls...)
	if err != nil {
		return nil, err
	}
	var out []section
	for i := range networksPerRequest {
		s := section{name: fmt.Sprintf("@wifi-iface[%d]", first+i), options: map[string]text{}}
		for j, o := range networkOptions {
			a := as[i*len(networkOptions)+j]
			if a.err != nil {
				return nil, a.err
			}
			if a.data == nil {
				continue // the option is not set, or there is no such network
			}
			var v struct {
				Value *text `json:"value"`
			}
			if err := a.decode(&v); err != nil {
				return nil, err
			}
			if v.Value == nil {
				return nil, fmt.Errorf("WiFi networks: %w", errUnexpected)
			}
			s.options[o] = *v.Value
		}
		if len(s.options) == 0 {
			break
		}
		out = append(out, s)
	}
	return out, nil
}

func (d device) stations(ctx context.Context) ([]router.Station, error) {
	devices, err := d.netDevices(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range slices.Sorted(maps.Keys(devices)) {
		if devices[name].Wireless {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	state, err := d.wlans(ctx, names)
	if err != nil {
		return nil, err
	}
	radios, err := d.radioList(ctx)
	if err != nil {
		return nil, err
	}
	hints, err := d.hints(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.Station
	for _, name := range names {
		w, ok := state[name]
		if !ok || w.Mode != "Master" {
			continue
		}
		var v struct {
			Results []struct {
				MAC    string `json:"mac"`
				Signal int    `json:"signal"`
				Sent   struct {
					Rate int `json:"rate"` // in kbit/s
				} `json:"tx"`
			} `json:"results"`
		}
		if err := d.call(ctx, "iwinfo", "assoclist", map[string]string{"device": name}, &v); err != nil {
			return nil, err
		}
		if v.Results == nil {
			return nil, fmt.Errorf("WiFi stations: %w", errUnexpected)
		}
		for _, r := range v.Results {
			mac := strings.ToLower(r.MAC)
			s := router.Station{MAC: mac, SSID: w.SSID, Radio: radioOf(radios, w), Band: w.band(), RateMbps: r.Sent.Rate / 1000, RSSIDBm: r.Signal}
			if ips := hints[mac].IPv4; len(ips) > 0 {
				s.IP = ips[0]
			}
			out = append(out, s)
		}
	}
	return out, nil
}

// radioOf returns the name of the radio of a network. The band is needed too
// because the radios of one chip may share its phy.
func radioOf(radios []radio, w wlan) string {
	for _, r := range radios {
		if r.phy == w.Phy && r.Band == w.band() {
			return r.Name
		}
	}
	return ""
}
