package mitrastar

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	connectionModePage = "multipuesto.cgi"
	passthroughPage    = "passthrough.cgi"

	modeMulti  = "multi"
	modeSingle = "single"
)

// connectionModes are the values of the page's RN_SelNATMode.
var connectionModes = map[string]string{"0": modeMulti, "2": modeSingle}

// ConnectionMode is the operator's choice between "multipuesto" and
// "monopuesto".
type ConnectionMode struct {
	Mode string `json:"mode" enum:"multi,single" help:"multi: the router connects and shares the Internet; single: one computer connects with its own PPPoE client"`
}

// connectionMode implements router.Setting.
type connectionMode struct{ writer }

var _ router.Impacter[router.Edit[ConnectionMode]] = connectionMode{}

func (m connectionMode) Get(ctx context.Context) (ConnectionMode, error) {
	p, err := m.page(ctx, connectionModePage)
	if err != nil {
		return ConnectionMode{}, err
	}
	mode, ok := connectionModes[p.jsVar("mode")]
	if !ok {
		p.fail("unknown connection mode")
	}
	return ConnectionMode{mode}, p.err
}

func (m connectionMode) Check(ctx context.Context, e router.Edit[ConnectionMode]) error {
	_, err := m.prepare(ctx, e)
	return err
}

func (m connectionMode) Apply(ctx context.Context, e router.Edit[ConnectionMode]) error {
	form, err := m.prepare(ctx, e)
	if err != nil {
		return err
	}
	return m.post(ctx, "/cgi-bin/"+connectionModePage, form)
}

// Impact assumes that both changes restart the router, as they send the same
// flag. The panel only announces it for the single mode.
func (connectionMode) Impact(_ context.Context, e router.Edit[ConnectionMode]) (router.Impact, error) {
	restart := &router.Reconnect{Delay: 20 * time.Second, Timeout: 5 * time.Minute}
	if e.After.Mode == modeSingle {
		return router.Impact{
			Warning:   "the router restarts and stops routing: every device loses the Internet, except one computer with its own PPPoE client",
			Lockout:   true,
			Reconnect: restart,
		}, nil
	}
	return router.Impact{
		Warning:   "the router restarts and connects with the operator's default settings and user, replacing changes made to the Internet connection",
		Reconnect: restart,
	}, nil
}

func (m connectionMode) prepare(ctx context.Context, e router.Edit[ConnectionMode]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	p, err := m.page(ctx, connectionModePage)
	if err != nil {
		return nil, err
	}
	now, ok := connectionModes[p.jsVar("mode")]
	if !ok {
		p.fail("unknown connection mode")
	}
	// The page has the operator's shared credentials in its script, and shows
	// them in fields that cannot be edited.
	field := func(id string) string {
		return p.find(regexp.MustCompile(`getElementById\("`+id+`"\)\.value\s*=\s*'([^'\n]*)'`), id)
	}
	form := url.Values{
		"submitSave":     {"1"},
		"sessionKey":     {""},
		"wan_dhcpEnable": {"1"},
		"natEnable":      {"Enable"},
		"wan_PPPGetIP":   {"Dynamic"},
		"wanTypeRadio":   {"2"},
		"wan_ENCAP":      {"PPPoE LLC"},
		"WAN_IPAddr":     {"0.0.0.0"},
		"WAN_Subnet":     {"0.0.0.0"},
		"WAN_Gateway":    {"0.0.0.0"},
		"pppUserName":    {field("pppUserName")},
		"pppPassword":    {field("pppPassword")},
		"restoreFlag":    {"1"},
	}
	if p.err != nil {
		return nil, p.err
	}
	if now != e.Before.Mode {
		return nil, router.ErrStale
	}
	value, ok := keyFor(connectionModes, e.After.Mode)
	if !ok {
		return nil, fmt.Errorf("the mode must be %s or %s", modeMulti, modeSingle)
	}
	form.Set("mode", value)
	if e.After.Mode == modeSingle {
		form.Set("natEnable", "Disabled")
		form.Set("wanTypeRadio", "3")
		form.Set("wan_ENCAP", "1483 Bridged Only LLC")
	}
	return form, nil
}

// PPPoEPassthrough lets the PPPoE frames of the LAN through to the operator,
// next to the router's own connection.
type PPPoEPassthrough struct {
	Enabled bool `json:"enabled"`
}

// pppoePassthrough implements router.Setting.
type pppoePassthrough struct{ writer }

var _ router.Impacter[router.Edit[PPPoEPassthrough]] = pppoePassthrough{}

func (s pppoePassthrough) Get(ctx context.Context) (PPPoEPassthrough, error) {
	p, err := s.page(ctx, passthroughPage)
	if err != nil {
		return PPPoEPassthrough{}, err
	}
	v := PPPoEPassthrough{p.checked("pppToBridge")}
	return v, p.err
}

func (s pppoePassthrough) Check(ctx context.Context, e router.Edit[PPPoEPassthrough]) error {
	if e.Before == nil || e.After == nil {
		return errEmptyEdit
	}
	now, err := s.Get(ctx)
	if err == nil && now != *e.Before {
		err = router.ErrStale
	}
	return err
}

func (s pppoePassthrough) Apply(ctx context.Context, e router.Edit[PPPoEPassthrough]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	enable := "0"
	if e.After.Enabled {
		enable = "1"
	}
	return s.post(ctx, "/cgi-bin/"+passthroughPage, url.Values{"enableFlag": {enable}})
}

func (pppoePassthrough) Impact(context.Context, router.Edit[PPPoEPassthrough]) (router.Impact, error) {
	return router.Impact{Warning: "the Internet connection may restart"}, nil
}
