package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	remoteSwitchPage = "RemMagGeneral.cgi"
	snmpPage         = "RemMagSNMP.cgi"
	maxTrusted       = 4
	noAddr           = "0.0.0.0" // an unused end of a range
)

// remotePage is a page of the panel with one or two services, all of which are
// sent in the same form.
type remotePage struct {
	name     string
	flag     string   // the field that tells the router to save
	fields   []string // sent as they are; those of the services come on top
	services []remoteService
}

// remoteService has the names of the fields of a service.
type remoteService struct {
	name   string
	access string
	port   string // empty if it has none
	// choice are the radio buttons for any address or only some, which the
	// script sends as mode and any.
	choice, mode, any string
	addr              string // prefix of the ends of the ranges, numbered from 1
}

var commonRemoteFields = []string{"PageNum", "Activate_H", "Application_H", "CommonDisActivateRDO", "CommonActivateRDO"}

var remotePages = []remotePage{
	{
		name: "RemMagWWW.cgi", flag: "RemMagWWW_H",
		fields: append([]string{"Activate_H2", "Application_H2", "is_chile_flag"}, commonRemoteFields...),
		services: []remoteService{
			{"http", "WWWAccessInterface", "serverWebPort", "btnwww2", "btnwww", "radioFlag", "serverWebClientIP"},
			{"https", "HttpsAccessInterface", "serverHttpsPort", "btnHttps2", "btnHttps", "radioFlag2", "serverHttpsClientIP"},
		},
	},
	{
		name: "RemMagSSH.cgi", flag: "RemMagSSH_H", fields: commonRemoteFields,
		services: []remoteService{{"ssh", "SSHAccessInterface", "SSHservicePort", "btnssh", "btnssh1", "radioFlag", "txtsship"}},
	},
	{
		name: snmpPage, flag: "RemMagSNMP_H", fields: append(snmpFields, commonRemoteFields...),
		services: []remoteService{{"snmp", "SNMPAccessInterface", "SNMPservicePort", "btnsnmp", "btnsnmp1", "radioFlag", "txtsnmpip"}},
	},
	{
		name: "RemMagDNS.cgi", flag: "RemMagDNS_H", fields: commonRemoteFields,
		services: []remoteService{{"dns", "DNSAccessInterface", "DNSservicePort", "btndns", "btndns1", "radioFlag", "txtdnsip"}},
	},
	{
		name: "RemMagICMP.cgi", flag: "RemMagICMP_H", fields: commonRemoteFields,
		services: []remoteService{{"ping", "MISCAccessInterface", "", "btnicmp", "btnicmp1", "radioFlag", "txticmpip"}},
	},
}

// reservedPorts are used by the router: 7547 for the operator's management
// (CWMP), 5555 for TR-064 and 49152 for WPS.
var reservedPorts = []uint16{7547, 5555, 49152}

func accessValue(lan, wan bool) string {
	switch {
	case lan && wan:
		return "Both"
	case lan:
		return "LAN"
	case wan:
		return "WAN"
	}
	return "Disable"
}

func (s remoteService) read(p *page) router.RemoteService {
	out := router.RemoteService{Name: s.name}
	switch v := p.option(s.access); v {
	case "Both":
		out.LAN, out.WAN = true, true
	case "LAN":
		out.LAN = true
	case "WAN":
		out.WAN = true
	case "Disable":
	default:
		p.fail("unknown access %q", v)
	}
	if s.port != "" {
		out.Port = p.port(p.input(s.port))
	}
	switch v := p.chosen(s.choice); v {
	case "all":
	case "range":
		out.Trusted = s.trusted(p)
	default:
		p.fail("unknown range type %q", v)
	}
	return out
}

func (s remoteService) trusted(p *page) router.AddrRanges {
	var out []router.AddrRange
	for i := 1; i < 2*maxTrusted; i += 2 {
		from, to := p.input(s.end(i)), p.input(s.end(i+1))
		if from == noAddr && to == noAddr {
			continue
		}
		if to == noAddr {
			to = from
		}
		r, err := router.ParseAddrRange(from + "-" + to)
		if err != nil {
			p.fail("invalid range of trusted addresses")
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		p.fail("no trusted addresses")
	}
	return router.NewAddrRanges(out...)
}

func (s remoteService) end(i int) string { return s.addr + strconv.Itoa(i) }

// form returns what the page would send if nothing had been changed.
func (g remotePage) form(p *page) url.Values {
	form := p.form(g.fields)
	form.Set(g.flag, "1")
	for _, s := range g.services {
		names := []string{s.access}
		if s.port != "" {
			names = append(names, s.port)
		}
		for i := range 2 * maxTrusted {
			names = append(names, s.end(i+1))
		}
		for name, v := range p.form(names) {
			form[name] = v
		}
		s.setMode(form, p.chosen(s.choice) == "all")
	}
	if g.name == snmpPage {
		form.Set("SNMPv3_enable", snmpV3Value(snmpV3On(p)))
	}
	return form
}

func (s remoteService) setMode(form url.Values, all bool) {
	form.Set(s.any, bit(all))
	form.Set(s.mode, "range")
	if all {
		form.Set(s.mode, "all")
	}
}

func (d device) remote(ctx context.Context) ([]router.RemoteService, error) {
	var out []router.RemoteService
	for _, g := range remotePages {
		p, err := d.page(ctx, g.name)
		if err != nil {
			return nil, err
		}
		for _, s := range g.services {
			out = append(out, s.read(p))
		}
		if p.err != nil {
			return nil, p.err
		}
	}
	return out, nil
}

// remoteEditor implements router.Editor for a list of fixed services.
type remoteEditor struct{ writer }

func (r remoteEditor) List(ctx context.Context) ([]router.RemoteService, error) { return r.remote(ctx) }

func (r remoteEditor) Check(ctx context.Context, e router.Edit[router.RemoteService]) error {
	_, _, err := r.prepare(ctx, e)
	return err
}

func (r remoteEditor) Apply(ctx context.Context, e router.Edit[router.RemoteService]) error {
	path, form, err := r.prepare(ctx, e)
	if err != nil {
		return err
	}
	return r.post(ctx, path, form)
}

var _ router.Impacter[router.Edit[router.RemoteService]] = remoteEditor{}

// Impact implements router.Impacter.
func (r remoteEditor) Impact(_ context.Context, e router.Edit[router.RemoteService]) (router.Impact, error) {
	b, a := *e.Before, *e.After
	var (
		i        router.Impact
		warnings []string
	)
	warn := func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }
	switch a.Name {
	case "snmp":
		i.Reconnect = &router.Reconnect{} // the page says that it resets the session
	case "http", "https":
		i.Reconnect = &router.Reconnect{} // likewise
		// It is not worth waiting long for a panel that will not answer.
		gone := &router.Reconnect{Timeout: 20 * time.Second}
		switch {
		case !a.LAN && (b.LAN || a.Port != b.Port || a.Trusted != b.Trusted):
			i.Lockout, i.Reconnect = true, gone
			warn("your network cannot use the web panel by %s, and neither can this tool. With neither http nor https, only a factory reset may bring it back", a.Name)
		case a.Port != b.Port:
			i.Lockout, i.Reconnect = true, gone
			warn("the web panel moves to port %d, which --host needs from then on. This tool cannot follow it to confirm the change", a.Port)
		case a.Trusted != b.Trusted && a.Trusted != (router.AddrRanges{}):
			i.Lockout = true
			warn("only the trusted addresses can use the web panel: make sure that this computer has one of them")
		}
	}
	opened := a.WAN && (!b.WAN || b.Trusted != a.Trusted || b.Port != a.Port)
	switch {
	case opened && a.Trusted == (router.AddrRanges{}):
		warn("this opens %s of the router to the whole Internet", a.Name)
	case opened:
		warn("this opens %s of the router to %s on the Internet", a.Name, a.Trusted)
	}
	i.Warning = strings.Join(warnings, ". Also, ")
	return i, nil
}

// prepare checks e against the current settings and returns the form that
// writes it.
func (r remoteEditor) prepare(ctx context.Context, e router.Edit[router.RemoteService]) (path string, _ url.Values, _ error) {
	if e.Before == nil && e.After == nil {
		return "", nil, errEmptyEdit
	}
	if e.Before == nil {
		return "", nil, errors.New("the services are fixed: one cannot be added")
	}
	g, s, ok := findRemote(e.Before.Name)
	if !ok {
		return "", nil, router.ErrStale
	}
	p, err := r.page(ctx, g.name)
	if err != nil {
		return "", nil, err
	}
	now, form := s.read(p), g.form(p)
	if p.err != nil {
		return "", nil, p.err
	}
	if now != *e.Before {
		return "", nil, router.ErrStale
	}
	if e.After == nil || e.After.Name != e.Before.Name {
		return "", nil, errors.New("the services are fixed: one cannot be removed or renamed, only closed")
	}
	if err := r.check(ctx, p, s, now, *e.After); err != nil {
		return "", nil, err
	}

	form.Set(s.access, accessValue(e.After.LAN, e.After.WAN))
	if s.port != "" {
		form.Set(s.port, strconv.Itoa(int(e.After.Port)))
	}
	if e.After.Trusted != now.Trusted {
		ranges := e.After.Trusted.List()
		s.setMode(form, len(ranges) == 0)
		for i := range maxTrusted {
			from, to := noAddr, noAddr
			if i < len(ranges) {
				from, to = ranges[i].From.String(), ranges[i].To.String()
			}
			form.Set(s.end(2*i+1), from)
			form.Set(s.end(2*i+2), to)
		}
	}
	return "/cgi-bin/" + g.name, form, nil
}

func findRemote(name string) (remotePage, remoteService, bool) {
	for _, g := range remotePages {
		for _, s := range g.services {
			if s.name == name {
				return g, s, true
			}
		}
	}
	return remotePage{}, remoteService{}, false
}

func (r remoteEditor) check(ctx context.Context, p *page, s remoteService, now, want router.RemoteService) error {
	if (want.LAN != now.LAN || want.WAN != now.WAN) && !p.offers(s.access, accessValue(want.LAN, want.WAN)) {
		return fmt.Errorf("the router does not offer that access for %s", s.name)
	}
	if want.Port != now.Port {
		if s.port == "" || p.disabled(s.port) {
			return fmt.Errorf("the port of %s cannot be changed", s.name)
		}
		if err := r.checkRemotePort(ctx, s.name, want.Port); err != nil {
			return err
		}
	}
	if want.Trusted == now.Trusted {
		return nil
	}
	ranges := want.Trusted.List()
	if len(ranges) > maxTrusted {
		return fmt.Errorf("the router accepts up to %d trusted addresses or ranges", maxTrusted)
	}
	for _, x := range ranges {
		if !hostAddr(x.From) || !hostAddr(x.To) {
			return fmt.Errorf("%s: the router only accepts addresses of devices", x)
		}
	}
	return nil
}

func (r remoteEditor) checkRemotePort(ctx context.Context, name string, port uint16) error {
	if port == 0 {
		return errors.New("the port must be from 1 to 65535")
	}
	if slices.Contains(reservedPorts, port) {
		return fmt.Errorf("the router uses port %d for something else", port)
	}
	all, err := r.remote(ctx)
	if err != nil {
		return err
	}
	for _, x := range all {
		if x.Name != name && x.Port == port {
			return fmt.Errorf("port %d is used by %s", port, x.Name)
		}
	}
	return nil
}

// hostAddr is the panel's idea of the address of a device.
func hostAddr(a netip.Addr) bool {
	if a.Is4() {
		b := a.As4()
		return b[0] != 0 && b[0] != 127 && b[0] <= 223 && b[3] != 0 && b[3] != 255
	}
	return a.Is6() && !a.IsUnspecified()
}

func (d device) remoteSwitch(ctx context.Context) (router.RemoteSwitch, error) {
	p, err := d.page(ctx, remoteSwitchPage)
	if err != nil {
		return router.RemoteSwitch{}, err
	}
	return router.RemoteSwitch{Enabled: p.chosen("RemoteActiveRadio") == "1"}, p.err
}

// remoteSwitch implements router.Setting.
type remoteSwitch struct{ writer }

func (s remoteSwitch) Get(ctx context.Context) (router.RemoteSwitch, error) {
	return s.device.remoteSwitch(ctx)
}

func (s remoteSwitch) Check(ctx context.Context, e router.Edit[router.RemoteSwitch]) error {
	return checkSetting(ctx, s, e)
}

func (s remoteSwitch) Apply(ctx context.Context, e router.Edit[router.RemoteSwitch]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	active := "No"
	if e.After.Enabled {
		active = "Yes"
	}
	return s.post(ctx, "/cgi-bin/"+remoteSwitchPage, url.Values{
		"RemoteGeneralFlag":     {"1"},
		"RemoteActiveRadioFlag": {active},
	})
}

var _ router.Impacter[router.Edit[router.RemoteSwitch]] = remoteSwitch{}

// Impact implements router.Impacter.
func (s remoteSwitch) Impact(ctx context.Context, e router.Edit[router.RemoteSwitch]) (router.Impact, error) {
	if !e.After.Enabled {
		return router.Impact{}, nil
	}
	services, err := s.remote(ctx)
	if err != nil {
		return router.Impact{}, err
	}
	var open []string
	for _, x := range services {
		if x.WAN {
			open = append(open, x.Name)
		}
	}
	if len(open) == 0 {
		return router.Impact{}, nil
	}
	return router.Impact{Warning: "this may open to the Internet the services that allow it: " + strings.Join(open, ", ")}, nil
}

// checkSetting returns ErrStale if the setting is no longer the one that e
// replaces.
func checkSetting[T comparable](ctx context.Context, r router.Reader[T], e router.Edit[T]) error {
	if e.Before == nil || e.After == nil {
		return errEmptyEdit
	}
	now, err := r.Get(ctx)
	if err == nil && now != *e.Before {
		err = router.ErrStale
	}
	return err
}
