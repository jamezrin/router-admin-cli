// Package openwrt drives routers that run OpenWrt with its web interface, LuCI,
// through the ubus JSON-RPC service that LuCI itself uses.
//
// It only makes calls that LuCI's own permissions allow, and never asks for a
// whole WiFi network section, as it would contain the key.
package openwrt

import (
	"context"
	"errors"

	"github.com/jamezrin/router-admin-cli/router"
)

// Driver implements router.Driver.
type Driver struct{}

func (Driver) Name() string { return "openwrt" }

// Detect asks what a visitor who has not logged in may do, which only the
// session service of OpenWrt answers. The model is not known until logging in.
func (d Driver) Detect(ctx context.Context, baseURL string) (router.Identity, error) {
	c, err := newClient(baseURL)
	if err != nil {
		return router.Identity{}, err
	}
	defer c.http.CloseIdleConnections()
	var access struct {
		Groups map[string]any `json:"access-group"`
	}
	as, err := c.batch(ctx, call{"session", "access", nil})
	if errors.Is(err, errStatus) || errors.Is(err, errUnexpected) {
		return router.Identity{}, router.ErrNotDetected
	}
	if err != nil {
		return router.Identity{}, err
	}
	if as[0].decode(&access) != nil || access.Groups["unauthenticated"] == nil {
		return router.Identity{}, router.ErrNotDetected
	}
	return router.Identity{Driver: d.Name(), Vendor: "OpenWrt"}, nil
}

func (Driver) Open(ctx context.Context, baseURL string, cr router.Credentials) (*router.Router, error) {
	c, err := newClient(baseURL)
	if err != nil {
		return nil, err
	}
	if err := c.login(ctx, cr); err != nil {
		return nil, err
	}
	d := device{client: c}
	// Without the release, all writes are untested.
	if b, err := d.board(ctx); err == nil {
		d.release = b.Release
	}
	return newRouter(d), nil
}
