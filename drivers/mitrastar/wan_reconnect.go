package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

const (
	wanCountersPage   = "traffic_wan.cgi"
	wanCountersTable  = "traffic_wan_frame2.cgi"
	wanInterfacesPage = "dynamicDNS_InterfaceIndex.cgi"

	reconnectPolls = 30
	reconnectPause = 2 * time.Second
)

var resetRe = regexp.MustCompile(`ppp_reset\('(\w+)'\)`)

// wanInterfaces returns the name of each WAN connection by interface, such as
// "Internet" for ppp0. The page is the only one that relates them.
func (d device) wanInterfaces(ctx context.Context) (optionTexts, error) {
	p, err := d.page(ctx, wanInterfacesPage)
	if err != nil {
		return nil, err
	}
	o := p.optionTexts("DyDNS_Interface")
	return o, p.err
}

// option is a choice of a select.
type optionText struct{ value, text string }

type optionTexts []optionText

func (p *page) optionTexts(name string) optionTexts {
	sel := p.doc.Find(`select[name="` + name + `"]`).First()
	if sel.Length() == 0 {
		p.fail("field %s not found", name)
	}
	var out optionTexts
	for _, o := range sel.Find("option").EachIter() {
		value, _ := o.Attr("value")
		out = append(out, optionText{value, clean(o.Text())})
	}
	return out
}

func (o optionTexts) texts() []string {
	out := make([]string, len(o))
	for i, x := range o {
		out[i] = x.text
	}
	return out
}

// text returns the text of a value.
func (o optionTexts) text(value string) (string, bool) {
	for _, x := range o {
		if x.value == value {
			return x.text, true
		}
	}
	return "", false
}

// value is the inverse of text.
func (o optionTexts) value(text string) (string, bool) {
	for _, x := range o {
		if x.text == text {
			return x.value, true
		}
	}
	return "", false
}

// pppSession is a PPP connection that the panel can restart.
type pppSession struct {
	iface, name string
	uptime      int64 // seconds, 0 if unknown
}

func (d device) pppSessions(ctx context.Context) ([]pppSession, error) {
	names, err := d.wanInterfaces(ctx)
	if err != nil {
		return nil, err
	}
	p, err := d.page(ctx, wanCountersTable)
	if err != nil {
		return nil, err
	}
	if !p.has("Connect_Interface_0") {
		p.fail("no connections found")
	}
	var out []pppSession
	for i := 0; p.has(fmt.Sprintf("Connect_Interface_%d", i)); i++ {
		onclick, _ := p.byID(fmt.Sprintf("Reset_Button_%d", i)).Attr("onclick")
		m := resetRe.FindStringSubmatch(onclick)
		if m == nil {
			continue
		}
		name, ok := names.text(m[1])
		if !ok {
			p.fail("interface %s has no name", m[1])
		}
		out = append(out, pppSession{m[1], name, parseUptime(p.text(fmt.Sprintf("If_Conn_Uptime_%d", i)))})
	}
	return out, p.err
}

// wanReconnect implements router.Action. It drops a PPP session, which the
// router then dials again on its own.
type wanReconnect struct{ writer }

var _ router.Impacter[router.WANReconnect] = wanReconnect{}

func (w wanReconnect) Check(ctx context.Context, in router.WANReconnect) error {
	_, err := w.find(ctx, in.Name)
	return err
}

func (wanReconnect) Impact(context.Context, router.WANReconnect) (router.Impact, error) {
	return router.Impact{Warning: "the Internet stops working until the operator accepts the connection again, usually in seconds"}, nil
}

func (w wanReconnect) find(ctx context.Context, name string) (pppSession, error) {
	all, err := w.pppSessions(ctx)
	if err != nil {
		return pppSession{}, err
	}
	var names []string
	for _, s := range all {
		if strings.EqualFold(s.name, name) || name == "" && len(all) == 1 {
			return s, nil
		}
		names = append(names, s.name)
	}
	if len(all) == 0 {
		return pppSession{}, errors.New("there is no PPP connection to restart")
	}
	return pppSession{}, fmt.Errorf("choose the connection to restart: %s", strings.Join(names, ", "))
}

func (w wanReconnect) Run(ctx context.Context, in router.WANReconnect, emit func(router.WANReconnected)) error {
	s, err := w.find(ctx, in.Name)
	if err != nil {
		return err
	}
	before, err := w.wanByName(ctx, s.name)
	if err != nil {
		return err
	}
	if err := w.post(ctx, "/cgi-bin/"+wanCountersPage, url.Values{"resetflag": {"1"}, "pppreset": {s.iface}}); err != nil {
		return err
	}
	// The old session may still be shown for a moment, so having an address is
	// not enough.
	down := !before.IP.IsValid()
	var last error
	for range reconnectPolls {
		if wait.Sleep(ctx, reconnectPause) != nil {
			break
		}
		var now router.WAN
		if now, last = w.wanByName(ctx, s.name); last != nil {
			continue // the panel may be busy
		}
		if !now.IP.IsValid() {
			down = true
			continue
		}
		if down || now.IP != before.IP || w.restarted(ctx, s) {
			emit(router.WANReconnected{Name: s.name, Before: before.IP, After: now.IP})
			return nil
		}
	}
	switch {
	case last != nil && ctx.Err() == nil:
		return fmt.Errorf("the connection was restarted, but its state could not be read: %w", last)
	case down:
		return errors.New("the connection was restarted, but it is still down; check it with: router-admin wan")
	}
	return errors.New("the router accepted the request, but the connection does not seem to have restarted")
}

// restarted reports whether a session is younger than it was.
func (w wanReconnect) restarted(ctx context.Context, was pppSession) bool {
	now, err := w.find(ctx, was.name)
	return err == nil && now.uptime > 0 && now.uptime < was.uptime
}

func (d device) wanByName(ctx context.Context, name string) (router.WAN, error) {
	all, err := d.wan(ctx)
	if err != nil {
		return router.WAN{}, err
	}
	for _, c := range all {
		if c.Name == name {
			return c, nil
		}
	}
	return router.WAN{}, fmt.Errorf("the router has no WAN connection called %q", name)
}
