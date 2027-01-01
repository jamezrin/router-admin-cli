// Package mitrastar drives MitraStar HGU routers, as supplied by Movistar and
// O2 in Spain.
//
// These routers have two web interfaces that share one session: the operator's
// simplified pages and MitraStar's own, reached through "Configuración
// avanzada". Each feature reads whichever one exposes it best. The native pages
// are usually better because their values carry element ids.
package mitrastar

import (
	"context"
	"errors"
	"regexp"

	"github.com/jamezrin/router-admin-cli/router"
)

// Driver implements router.Driver.
type Driver struct{}

var modelRe = regexp.MustCompile(`sampleImg_(GPT\w+)`)

func (Driver) Name() string { return "mitrastar" }

func (d Driver) Detect(ctx context.Context, e router.Endpoint) (router.Identity, error) {
	c, err := newClient(e)
	if err != nil {
		return router.Identity{}, err
	}
	page, err := c.get(ctx, loginPath)
	if err != nil {
		// Another vendor may well redirect or refuse this request.
		if errors.Is(err, errExpired) || errors.Is(err, errStatus) {
			return router.Identity{}, router.ErrNotDetected
		}
		return router.Identity{}, err
	}
	return identify(page)
}

func identify(page string) (router.Identity, error) {
	m := modelRe.FindStringSubmatch(page)
	if m == nil || !sidRe.MatchString(page) {
		return router.Identity{}, router.ErrNotDetected
	}
	p, tested := profileOf(m[1])
	return router.Identity{Driver: Driver{}.Name(), Vendor: "MitraStar", Model: p.name, Tested: tested}, nil
}

func (Driver) Open(ctx context.Context, e router.Endpoint, cr router.Credentials) (*router.Router, error) {
	c, err := newClient(e)
	if err != nil {
		return nil, err
	}
	page, err := c.login(ctx, cr.Password)
	if err != nil {
		return nil, err
	}
	model := ""
	if m := modelRe.FindStringSubmatch(page); m != nil {
		model = m[1]
	}
	p, known := profileOf(model)
	d := device{fetch: c.get, post: c.post, session: c, profile: p}
	if known {
		// Without the firmware, all writes are untested.
		d.firmware, _ = d.readFirmware(ctx)
	}
	return newRouter(d.remember(), c), nil
}
