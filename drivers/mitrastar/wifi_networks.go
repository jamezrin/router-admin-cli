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

// network is an SSID with its index on its band, where 0 is the main one.
type network struct {
	router.WiFiNetwork
	band  band
	index int
}

func (d device) allNetworks(ctx context.Context) ([]network, error) {
	status, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return nil, err
	}
	var out []network
	for _, b := range bands {
		on := status.text(b.status) == "On"
		out = append(out, network{router.WiFiNetwork{
			ID: b.radio + "-0", SSID: status.text(b.ssid), Radio: b.radio, Band: b.name, Enabled: on, Security: status.text(b.security),
		}, b, 0})

		p, err := d.page(ctx, b.morePage)
		if err != nil {
			return nil, err
		}
		// The router always lists the guest networks, even if they are off.
		if !p.has(fmt.Sprintf("SSID_MoreAP%s_1", b.moreSuffix)) {
			p.fail("no guest networks found")
		}
		i := 1
		for ; p.has(fmt.Sprintf("SSID_MoreAP%s_%d", b.moreSuffix, i)); i++ {
			icon := p.attr(fmt.Sprintf("Active_status_icon%s_%d", b.moreSuffix, i), "src")
			out = append(out, network{router.WiFiNetwork{
				ID:       fmt.Sprintf("%s-%d", b.radio, i),
				SSID:     p.text(fmt.Sprintf("SSID_MoreAP%s_%d", b.moreSuffix, i)),
				Radio:    b.radio,
				Band:     b.name,
				Enabled:  on && iconOn(icon),
				Security: p.text(fmt.Sprintf("AuthMode_MoreAP%s_%d", b.moreSuffix, i)),
			}, b, i})
		}
		if n := d.profile.ssidsPerBand; n != 0 && i != n {
			p.fail("found %d networks instead of %d", i, n)
		}
		if p.err != nil {
			return nil, p.err
		}
	}
	return out, status.err
}

// networks reads the page of each network, as the lists lack most details.
func (d device) networks(ctx context.Context) ([]router.WiFiNetwork, error) {
	all, err := d.allNetworks(ctx) // to know how many there are
	if err != nil {
		return nil, err
	}
	var (
		out     []router.WiFiNetwork
		radioOn bool
	)
	for _, x := range all {
		n, err := d.networkPage(ctx, x.band, x.index)
		if err != nil {
			return nil, err
		}
		if x.index == 0 {
			radioOn = n.radioOn
		}
		n.Enabled = n.Enabled && radioOn
		out = append(out, n.WiFiNetwork)
	}
	return out, nil
}

// networkEditor implements router.Editor.
type networkEditor struct{ writer }

var _ router.Impacter[router.Edit[router.WiFiNetwork]] = networkEditor{}

func (w networkEditor) List(ctx context.Context) ([]router.WiFiNetwork, error) {
	return w.networks(ctx)
}

func (w networkEditor) Check(ctx context.Context, e router.Edit[router.WiFiNetwork]) error {
	_, _, err := w.prepare(ctx, e)
	return err
}

func (w networkEditor) Apply(ctx context.Context, e router.Edit[router.WiFiNetwork]) error {
	w.recent = nil // see recentPages
	n, form, err := w.prepare(ctx, e)
	if err != nil {
		return err
	}
	return w.post(ctx, n.action(), form)
}

// prepare reads the page of the network, checks e against it and returns the
// form that writes it.
func (w networkEditor) prepare(ctx context.Context, e router.Edit[router.WiFiNetwork]) (*networkPage, url.Values, error) {
	switch {
	case e.Before == nil && e.After == nil:
		return nil, nil, errEmptyEdit
	case e.Before == nil || e.After == nil:
		return nil, nil, errors.New("this router has a fixed number of networks: they can only be changed, turned on or turned off")
	}
	b, index, ok := findNetwork(e.Before.ID)
	if !ok {
		return nil, nil, router.ErrStale
	}
	main, err := w.networkPage(ctx, b, 0)
	if err != nil {
		return nil, nil, err
	}
	n := main
	if index > 0 {
		if n, err = w.networkPage(ctx, b, index); err != nil {
			return nil, nil, err
		}
		n.Enabled = n.Enabled && main.radioOn
	}
	if n.WiFiNetwork != *e.Before {
		return nil, nil, router.ErrStale
	}
	if !main.radioOn {
		return nil, nil, fmt.Errorf("the %s radio is off: turn it on before changing its networks", b.name)
	}
	if err := n.check(*e.After); err != nil {
		return nil, nil, err
	}
	form, err := n.submit(*e.After)
	if err != nil {
		return nil, nil, err
	}
	if !e.Before.Enabled && !e.After.Enabled || e.Before.Enabled && !e.After.Enabled && changesBesidesOff(*e.Before, *e.After) {
		return nil, nil, errors.New("the router ignores changes to a network that is off: turn it on with the same change, or before it")
	}
	return n, form, nil
}

// wifiSettle is how long the router may take to show a change of the WiFi. It
// restarts it, and its pages are slow meanwhile. Tests replace it.
var wifiSettle = 3 * time.Minute

// wifiCut warns of what any change of the WiFi causes.
func wifiCut(b router.Band) string {
	s := fmt.Sprintf("devices on the %s WiFi may lose their connection for a minute", b)
	if b == router.Band5 {
		s += ", and the whole router may stop for some minutes, also for devices on cable" // seen once
	}
	return s
}

func changesBesidesOff(b, a router.WiFiNetwork) bool {
	b.Enabled = a.Enabled
	return a != b
}

func findNetwork(id string) (band, int, bool) {
	for _, b := range bands {
		if s, ok := strings.CutPrefix(id, b.radio+"-"); ok {
			i, err := strconv.Atoi(s)
			return b, i, err == nil && i >= 0 && networkID(b, i) == id
		}
	}
	return band{}, 0, false
}

// check reports why the router would refuse a, or should.
func (n *networkPage) check(a router.WiFiNetwork) error {
	if a.ID != n.ID || a.Radio != n.Radio || a.Band != n.Band {
		return errors.New("a network cannot move to another radio")
	}
	if n.index == 0 && a.Isolated {
		return errors.New("this router can only isolate guest networks")
	}
	if n.index == 0 && n.band.name == router.Band5 && n.sharesSettings() && credentialsDiffer(n.WiFiNetwork, a) {
		return errors.New("while unique-ssid is on, the 5GHz network takes its name, key and security from the 2.4GHz one: change that one, or turn unique-ssid off in wifi-advanced-2.4")
	}
	if a.SSID != n.SSID {
		if err := checkSSID(a.SSID); err != nil {
			return err
		}
		if slices.Contains(n.taken(), a.SSID) {
			return fmt.Errorf("another network is already called %q", a.SSID)
		}
	}
	i := slices.IndexFunc(securityModes, func(m securityMode) bool { return m.name == a.Security })
	if a.Security != n.Security && (i < 0 || !securityModes[i].allowed(n.securityList)) {
		var names []string
		for _, m := range securityModes {
			if m.allowed(n.securityList) {
				names = append(names, m.name)
			}
		}
		return fmt.Errorf("security %q is not possible here; use one of: %s", a.Security, strings.Join(names, ", "))
	}
	if i < 0 {
		return nil // submit explains it
	}
	key, known := a.Key.Reveal()
	switch {
	case !securityModes[i].hasKey():
		if known && key != "" {
			return fmt.Errorf("a network with security %q has no key", a.Security)
		}
	case !known:
	case a.Key != n.Key || a.Security != n.Security:
		return checkKey(key)
	}
	return nil
}

// sharesSettings reports whether the main networks of both bands are one.
func (n *networkPage) sharesSettings() bool {
	return n.index == 0 && n.jsVar("uniqSSIDEnable") == "1"
}

func credentialsDiffer(a, b router.WiFiNetwork) bool {
	return a.SSID != b.SSID || a.Security != b.Security || a.Key != b.Key
}

// moreSSIDRunes are those that the panel accepts besides printable ASCII.
const moreSSIDRunes = "€´·¸ÀÁÂÃÇÈÉÊÌÍÎÑÒÓÕÖÙÚÛÜàáâãçèéêìíîñòóõöùúûü"

func checkSSID(s string) error {
	switch {
	case s == "" || len(s) > 32:
		return errors.New("a network name must have 1 to 32 bytes, where accented letters take two")
	case badSpaces(s):
		return errors.New("a network name cannot start or end with a space, or have two together")
	case strings.EqualFold(s, "quantenna"):
		return fmt.Errorf("the router reserves the name %q", s)
	}
	for _, r := range s {
		if !printable(r) && !strings.ContainsRune(moreSSIDRunes, r) {
			return fmt.Errorf("the router does not accept %q in a network name", r)
		}
	}
	return nil
}

// checkKey never repeats the key in its errors.
func checkKey(s string) error {
	switch {
	case len(s) < 8 || len(s) > 63:
		return errors.New("a WiFi key must have 8 to 63 characters")
	case badSpaces(s):
		return errors.New("a WiFi key cannot start or end with a space, or have two together")
	case strings.EqualFold(s, "qtn01234"):
		return errors.New("the router reserves that WiFi key")
	case strings.ContainsFunc(s, func(r rune) bool { return !printable(r) }):
		return errors.New("a WiFi key can only have English letters, digits and symbols")
	}
	return nil
}

func printable(r rune) bool { return r >= ' ' && r <= '~' }

func badSpaces(s string) bool { return strings.TrimSpace(s) != s || strings.Contains(s, "  ") }

// Impact implements router.Impacter.
func (w networkEditor) Impact(ctx context.Context, e router.Edit[router.WiFiNetwork]) (router.Impact, error) {
	b, a := *e.Before, *e.After
	band, index, _ := findNetwork(b.ID)
	n, err := w.networkPage(ctx, band, index)
	if err != nil {
		return router.Impact{}, err
	}
	warnings := []string{wifiCut(b.Band)}
	joinAgain := b.Enabled && a.Enabled && credentialsDiffer(b, a)
	switch {
	case b.Enabled && !a.Enabled:
		warnings = append(warnings, fmt.Sprintf("those on %q cannot come back", b.SSID))
	case joinAgain:
		warnings = append(warnings, fmt.Sprintf("those on %q must join it again with its new settings", b.SSID))
	}
	if a.Security != b.Security && (a.Security == router.SecurityOpen || a.Security == router.SecurityOpenOWE) {
		warnings = append(warnings, "anyone nearby can join it")
	}
	if key, known := a.Key.Reveal(); known && a.Key != b.Key && len(key) < 15 {
		warnings = append(warnings, "the key is short: 15 characters or more are recommended")
	}
	shared := n.sharesSettings() && band.name == router.Band24 && credentialsDiffer(b, a)
	if shared {
		warnings = append(warnings, "unique-ssid is on, so the 5GHz network probably changes too; if it does, this program reports an unexpected result")
	}
	if a.Hidden && !b.Hidden {
		warnings = append(warnings, "a hidden network has no WPS and accepts no new EasyMesh repeaters")
	}
	if index == 0 {
		warnings = append(warnings, n.wpsWarning(a.Hidden)...)
	}
	own, err := w.ownStations(ctx)
	if err != nil {
		return router.Impact{}, err
	}
	out := router.Impact{Warning: strings.Join(warnings, "; "), Settle: wifiSettle}
	for _, s := range own {
		here := s.Radio == b.Radio && s.SSID == b.SSID
		if here && (joinAgain || !a.Enabled) || shared && s.Radio != b.Radio && s.SSID == b.SSID {
			out.Lockout = true
		}
		if s.Radio == b.Radio || shared {
			out.Reconnect = &router.Reconnect{}
		}
	}
	return out, n.err
}

// wpsWarning tells of a side effect of saving the page of a main network.
func (n *networkPage) wpsWarning(hidden bool) []string {
	if !hidden && n.jsVar("WPS_Enable") == "0" {
		return []string{"the router turns WPS on again when it saves this page; check it afterwards with: router-admin wifi wps"}
	}
	return nil
}
