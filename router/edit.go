package router

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrReadOnly means a feature can be read but not changed on this router.
	ErrReadOnly = errors.New("read-only on this router")
	// ErrStale means the router's settings changed since they were read.
	ErrStale = errors.New("the router's settings changed in the meantime; nothing was written")
	// ErrUnverified means the settings read back after a write are not the
	// expected ones.
	ErrUnverified = errors.New("the router's settings are not what was expected after the change; check them")
)

// Edit changes one item of a list. A nil Before adds After, a nil After removes
// Before, and otherwise After replaces Before.
type Edit[T any] struct {
	Before *T `json:"before"`
	After  *T `json:"after"`
}

// Editor is a list that can be changed. Use Save rather than calling Apply, so
// that every write is checked and verified in the same way.
type Editor[T any] interface {
	Lister[T]
	// Check reports why the router would refuse e. It never writes.
	Check(ctx context.Context, e Edit[T]) error
	// Apply writes e. It must return ErrStale without writing if e.Before is no
	// longer what the router has, and must not retry a write.
	Apply(ctx context.Context, e Edit[T]) error
}

// Item is an element of an editable list.
type Item[T any] interface {
	comparable
	// WithoutID returns the item without the identifier the router gave it,
	// which may change when other items do.
	WithoutID() T
}

// Editable returns l as an Editor, or ErrReadOnly or ErrUnsupported.
func Editable[T any](l Lister[T]) (Editor[T], error) {
	if l == nil {
		return nil, ErrUnsupported
	}
	e, ok := l.(Editor[T])
	if !ok {
		return nil, ErrReadOnly
	}
	return e, nil
}

// writeTimeout bounds a write and its verification.
const writeTimeout = 45 * time.Second

// verifyDelays are the waits before each attempt to verify a write, as routers
// may take a few seconds to apply one.
var verifyDelays = []time.Duration{0, time.Second, 2 * time.Second, 4 * time.Second}

// Save checks and applies e, then reads the list back to confirm that e and
// nothing else changed. Once the write starts, cancelling ctx does not stop it.
func Save[T Item[T]](ctx context.Context, ed Editor[T], e Edit[T]) error {
	before, err := ed.List(ctx)
	if err != nil {
		return err
	}
	if err := ed.Check(ctx, e); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if err := ed.Apply(ctx, e); err != nil {
		return err
	}
	want := expected(before, e)
	for _, d := range verifyDelays {
		time.Sleep(d)
		var after []T
		if after, err = ed.List(ctx); err == nil && sameItems(want, count(after)) {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("%w: could not read them back: %w", ErrUnverified, err)
	}
	return ErrUnverified
}

// expected counts the items that should exist once e is applied to list.
func expected[T Item[T]](list []T, e Edit[T]) map[T]int {
	n := count(list)
	if e.Before != nil {
		n[(*e.Before).WithoutID()]--
	}
	if e.After != nil {
		n[(*e.After).WithoutID()]++
	}
	return n
}

func count[T Item[T]](list []T) map[T]int {
	n := map[T]int{}
	for _, v := range list {
		n[v.WithoutID()]++
	}
	return n
}

func sameItems[T comparable](a, b map[T]int) bool {
	for v, n := range a {
		if b[v] != n {
			return false
		}
	}
	for v, n := range b {
		if a[v] != n {
			return false
		}
	}
	return true
}
