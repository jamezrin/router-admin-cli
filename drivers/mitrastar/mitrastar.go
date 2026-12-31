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

// tested maps the models verified against real hardware to their label name.
var tested = map[string]string{
	"GPT2742GX4X5v6": "GPT-2742GX4X5 v6",
}

func (Driver) Name() string { return "mitrastar" }

func (d Driver) Detect(ctx context.Context, baseURL string) (router.Identity, error) {
	c, err := newClient(baseURL)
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
	id := router.Identity{Driver: Driver{}.Name(), Vendor: "MitraStar", Model: m[1]}
	if name, ok := tested[m[1]]; ok {
		id.Model, id.Tested = name, true
	}
	return id, nil
}

func (Driver) Open(ctx context.Context, baseURL string, cr router.Credentials) (*router.Router, error) {
	c, err := newClient(baseURL)
	if err != nil {
		return nil, err
	}
	page, err := c.login(ctx, cr.Password)
	if err != nil {
		return nil, err
	}
	// Other models may read well enough, but writing to them is a gamble.
	var post postFunc
	if id, err := identify(page); err == nil && id.Tested {
		post = c.post
	}
	return newRouter(c.get, post, c), nil
}
