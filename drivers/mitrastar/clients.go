package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

func (d device) clients(ctx context.Context) ([]router.Client, error) {
	p, err := d.page(ctx, "connection_table_list.cgi")
	if err != nil {
		return nil, err
	}
	if !p.has("MLG_MACAddress_ConnectionStatus") {
		p.fail("client table not found")
	}
	var out []router.Client
	for i := 1; p.has(fmt.Sprintf("MLG_MAC_Address_%d", i)); i++ {
		out = append(out, router.Client{
			Name: p.optional(fmt.Sprintf("MLG_HostName_%d", i)),
			MAC:  mac(p.text(fmt.Sprintf("MLG_MAC_Address_%d", i))),
			IP:   optionalAddr(p.text(fmt.Sprintf("MLG_IP_Address_%d", i))),
		})
	}
	return out, p.err
}

// The network map is where clients are renamed. It has the same names as the
// table of clients.
const (
	mapPage     = "network_map.cgi"
	mapListPage = "network_map_draw.cgi"
)

var mapRe = regexp.MustCompile(`^showElement\('([^']*)',(\d+),'([^']*)','([^']*)',\s*(\d+)\)`)

// renameClient implements router.Action.
type renameClient struct{ writer }

func (r renameClient) Check(ctx context.Context, in router.ClientName) error {
	_, err := r.prepare(ctx, in)
	return err
}

func (r renameClient) Run(ctx context.Context, in router.ClientName, _ func(router.None)) error {
	form, err := r.prepare(ctx, in)
	if err != nil {
		return err
	}
	if err := r.post(ctx, "/cgi-bin/"+mapPage, form); err != nil {
		return err
	}
	for _, d := range []time.Duration{0, time.Second, 3 * time.Second} {
		if err := wait.Sleep(ctx, d); err != nil {
			return err
		}
		clients, err := r.clients(ctx)
		if err != nil {
			return fmt.Errorf("%w: could not read them back: %w", router.ErrUnverified, err)
		}
		for _, c := range clients {
			if c.MAC == mac(in.MAC) && c.Name == in.Name {
				return nil
			}
		}
	}
	return router.ErrUnverified
}

func (r renameClient) prepare(ctx context.Context, in router.ClientName) (url.Values, error) {
	if err := checkClientName(in.Name); err != nil {
		return nil, err
	}
	p, err := r.page(ctx, mapListPage)
	if err != nil {
		return nil, err
	}
	var form url.Values
	devices := p.doc.Find("img[onclick]")
	if devices.Length() == 0 {
		p.fail("network map not found")
	}
	devices.Each(func(_ int, s *goquery.Selection) {
		m := mapRe.FindStringSubmatch(s.AttrOr("onclick", ""))
		if m == nil {
			p.fail("device of the network map not recognised")
			return
		}
		if mac(m[4]) == mac(in.MAC) {
			// The type of device is sent as it was.
			form = url.Values{
				"sessionKey": {""}, "submitSave": {"1"},
				"DevIpaddr": {m[3]}, "DevName": {in.Name}, "DevSelect": {m[2]}, "MACaddr": {m[4]}, "clientIndex": {m[5]},
			}
		}
	})
	if p.err == nil && form == nil {
		return nil, fmt.Errorf("the router does not know any device with the MAC address %q", in.MAC)
	}
	return form, p.err
}

// checkClientName is stricter than the panel, which checks nothing and writes
// names inside scripts.
func checkClientName(s string) error {
	if s == "" || len(s) > 63 || strings.TrimSpace(s) != s ||
		strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' || strings.ContainsRune(`'"\<>&`, r) }) {
		return errors.New("a name must have between 1 and 63 plain characters, without quotes, \\, <, > or &")
	}
	return nil
}
