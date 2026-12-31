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

// The network map is where clients are renamed. The table of clients,
// connection_table_list.cgi, has the same ones but keeps their first names.
const (
	mapPage     = "network_map.cgi"
	mapListPage = "network_map_draw.cgi"
)

var mapRe = regexp.MustCompile(`^showElement\('([^']*)',(\d+),'([^']*)','([^']*)',\s*(\d+)\)`)

// mapEntry is a client as the network map has it.
type mapEntry struct{ name, kind, ip, mac, index string }

func (d device) networkMap(ctx context.Context) ([]mapEntry, error) {
	p, err := d.page(ctx, mapListPage)
	if err != nil {
		return nil, err
	}
	if p.doc.Find(".cssTr").Length() == 0 {
		p.fail("network map not found")
	}
	var out []mapEntry
	p.doc.Find("img[onclick]").Each(func(_ int, s *goquery.Selection) {
		m := mapRe.FindStringSubmatch(s.AttrOr("onclick", ""))
		if m == nil {
			p.fail("device of the network map not recognised")
			return
		}
		out = append(out, mapEntry{m[1], m[2], m[3], m[4], m[5]})
	})
	return out, p.err
}

func (d device) clients(ctx context.Context) ([]router.Client, error) {
	entries, err := d.networkMap(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.Client
	for _, e := range entries {
		out = append(out, router.Client{Name: clean(e.name), MAC: mac(e.mac), IP: optionalAddr(e.ip)})
	}
	return out, nil
}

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
	entries, err := r.networkMap(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if mac(e.mac) == mac(in.MAC) {
			// The type of device is sent as it was.
			return url.Values{
				"sessionKey": {""}, "submitSave": {"1"},
				"DevIpaddr": {e.ip}, "DevName": {in.Name}, "DevSelect": {e.kind}, "MACaddr": {e.mac}, "clientIndex": {e.index},
			}, nil
		}
	}
	return nil, fmt.Errorf("the router does not know any device with the MAC address %q", in.MAC)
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
