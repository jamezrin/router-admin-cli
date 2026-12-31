// Package router defines what a home router can do, independently of how any
// particular model exposes it. Drivers implement it; the CLI consumes it.
package router

import (
	"context"
	"errors"
	"fmt"
)

var (
	// ErrBadPassword means the router rejected the password.
	ErrBadPassword = errors.New("the router rejected the password")
	// ErrNotDetected means no driver recognised the router.
	ErrNotDetected = errors.New("no driver recognised this router")
)

// Identity is what can be learned about a router without logging in.
type Identity struct {
	Driver string `json:"driver"`
	Vendor string `json:"vendor"`
	// Model is empty if the router only tells it after logging in.
	Model string `json:"model"`
	// Tested reports whether the driver was verified against this model. See
	// Features for what was tested in detail.
	Tested bool `json:"tested"`
}

// Credentials log in to a router. Username is empty when the router has none.
type Credentials struct {
	Username string
	Password string
}

// Format keeps the password out of logs and errors.
func (Credentials) Format(f fmt.State, _ rune) { fmt.Fprint(f, "{"+redacted+"}") }

// Driver supports one family of routers that share a protocol. A family is not
// an ISP: the same operator may ship routers with unrelated protocols.
type Driver interface {
	Name() string
	// Detect identifies the router at baseURL without logging in. It returns
	// ErrNotDetected if the router belongs to another family.
	Detect(ctx context.Context, baseURL string) (Identity, error)
	// Open logs in. The caller must Close the returned router.
	Open(ctx context.Context, baseURL string, c Credentials) (*Router, error)
}

// Detect returns the first driver that recognises the router at baseURL. If none
// does, it returns the errors of those that could not tell.
func Detect(ctx context.Context, drivers []Driver, baseURL string) (Driver, Identity, error) {
	var failed []error
	for _, d := range drivers {
		id, err := d.Detect(ctx, baseURL)
		switch {
		case err == nil:
			return d, id, nil
		case !errors.Is(err, ErrNotDetected):
			failed = append(failed, fmt.Errorf("%s: %w", d.Name(), err))
		}
	}
	if len(failed) > 0 {
		return nil, Identity{}, errors.Join(failed...)
	}
	return nil, Identity{}, ErrNotDetected
}
