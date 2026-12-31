// Package router defines what a home router can do, independently of how any
// particular model exposes it. Drivers implement it; the CLI consumes it.
package router

import (
	"context"
	"errors"
	"fmt"
	"io"
)

var (
	// ErrUnsupported means the model or firmware does not offer a feature.
	ErrUnsupported = errors.New("not supported by this router")
	// ErrBadPassword means the router rejected the password.
	ErrBadPassword = errors.New("the router rejected the password")
	// ErrNotDetected means no driver recognised the router.
	ErrNotDetected = errors.New("no driver recognised this router")
)

// Reader reads a single value, such as the LAN settings.
type Reader[T any] interface {
	Get(ctx context.Context) (T, error)
}

// Lister reads a list of things, such as port forwards.
type Lister[T any] interface {
	List(ctx context.Context) ([]T, error)
}

// ReaderFunc adapts a function to Reader.
type ReaderFunc[T any] func(ctx context.Context) (T, error)

func (f ReaderFunc[T]) Get(ctx context.Context) (T, error) { return f(ctx) }

// ListerFunc adapts a function to Lister.
type ListerFunc[T any] func(ctx context.Context) ([]T, error)

func (f ListerFunc[T]) List(ctx context.Context) ([]T, error) { return f(ctx) }

// Router is an open session with a router. Features are grouped by area, and a
// nil feature is one the router does not support: use Get and List, which turn
// that into ErrUnsupported. Features that can be changed also implement
// Editor or Setting: use Editable or Changeable to find out.
type Router struct {
	System  System
	Network Network
	WiFi    WiFi
	NAT     NAT

	// Closer ends the session. Routers often allow very few at a time.
	io.Closer
}

type System struct {
	Status Reader[Status]
}

type Network struct {
	WAN     Lister[WAN]
	LAN     Reader[LAN]
	Clients Lister[Client]
	Leases  Lister[StaticLease]
	// StaticDHCP is nil if static leases are always honoured.
	StaticDHCP Reader[StaticDHCP]
	Traffic    Lister[Traffic]
}

type WiFi struct {
	Radios   Lister[Radio]
	Networks Lister[WiFiNetwork]
	Stations Lister[Station]
}

type NAT struct {
	Forwards Lister[PortForward]
}

// Get reads r, or returns ErrUnsupported if the router lacks the feature.
func Get[T any](ctx context.Context, r Reader[T]) (T, error) {
	if r == nil {
		var zero T
		return zero, ErrUnsupported
	}
	return r.Get(ctx)
}

// List reads l, or returns ErrUnsupported if the router lacks the feature.
func List[T any](ctx context.Context, l Lister[T]) ([]T, error) {
	if l == nil {
		return nil, ErrUnsupported
	}
	return l.List(ctx)
}

// Identity is what can be learned about a router without logging in.
type Identity struct {
	Driver string `json:"driver"`
	Vendor string `json:"vendor"`
	Model  string `json:"model"`
	// Tested reports whether the driver was verified against this model.
	Tested bool `json:"tested"`
}

// Credentials log in to a router. Username is empty when the router has none.
type Credentials struct {
	Username string
	Password string
}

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

// Detect returns the first driver that recognises the router at baseURL.
func Detect(ctx context.Context, drivers []Driver, baseURL string) (Driver, Identity, error) {
	for _, d := range drivers {
		id, err := d.Detect(ctx, baseURL)
		switch {
		case err == nil:
			return d, id, nil
		case !errors.Is(err, ErrNotDetected):
			return nil, Identity{}, fmt.Errorf("%s: %w", d.Name(), err)
		}
	}
	return nil, Identity{}, ErrNotDetected
}
