package router

import (
	"context"
	"errors"
	"io"
)

// ErrUnsupported means the model or firmware does not offer a feature.
var ErrUnsupported = errors.New("not supported by this router")

// Router is an open session with a router. Features are grouped by area, and a
// nil feature is one the router does not support: use Get and List, which turn
// that into ErrUnsupported. Features that can be changed also implement
// Editor or Setting: use Editable or Changeable to find out.
//
// Data types have one file per feature. Fields a router does not report are
// left empty, or nil where the zero value would be a plausible reading.
type Router struct {
	System  System
	Network Network
	WiFi    WiFi
	NAT     NAT

	// Closer ends the session. Routers often allow very few at a time.
	io.Closer
}

// Areas keep one blank line between features, sorted by field name, so that
// features added in parallel rarely conflict.

type System struct {
	Status Reader[Status]
}

type Network struct {
	Clients Lister[Client]

	LAN Reader[LAN]

	Leases Lister[StaticLease]

	// StaticDHCP is nil if static leases are always honoured.
	StaticDHCP Reader[StaticDHCP]

	Traffic Lister[Traffic]

	WAN Lister[WAN]
}

type WiFi struct {
	Networks Lister[WiFiNetwork]

	Radios Lister[Radio]

	Stations Lister[Station]
}

type NAT struct {
	Forwards Lister[PortForward]
}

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
