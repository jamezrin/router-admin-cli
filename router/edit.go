package router

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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

// Edit changes a setting or one item of a list. In a list, a nil Before adds
// After and a nil After removes Before. Otherwise After replaces Before.
type Edit[T any] struct {
	Before *T `json:"before"`
	After  *T `json:"after"`
}

// Editor is a list that can be changed. Use Save rather than calling Apply, so
// that every write is checked and verified in the same way.
type Editor[T any] interface {
	Lister[T]
	Writer[T]
}

// Setting is a single value that can be changed. Use SaveSetting rather than
// calling Apply.
type Setting[T any] interface {
	Reader[T]
	Writer[T]
}

// Writer makes changes to a feature.
type Writer[T any] interface {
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

// Changeable returns r as a Setting, or ErrReadOnly or ErrUnsupported.
func Changeable[T any](r Reader[T]) (Setting[T], error) {
	if r == nil {
		return nil, ErrUnsupported
	}
	s, ok := r.(Setting[T])
	if !ok {
		return nil, ErrReadOnly
	}
	return s, nil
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
	want := expected(before, e)
	return write(ctx, ed, e, func(ctx context.Context) (bool, error) {
		after, err := ed.List(ctx)
		return sameItems(want, count(after)), err
	})
}

// SaveSetting checks and applies e, then reads the setting back to confirm it.
// Once the write starts, cancelling ctx does not stop it.
func SaveSetting[T any](ctx context.Context, s Setting[T], e Edit[T]) error {
	return write(ctx, s, e, func(ctx context.Context) (bool, error) {
		after, err := s.Get(ctx)
		return err == nil && reflect.DeepEqual(after, *e.After), err
	})
}

// write checks and applies e once, then waits until verify succeeds.
func write[T any](ctx context.Context, w Writer[T], e Edit[T], verify func(context.Context) (bool, error)) error {
	if err := w.Check(ctx, e); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if err := w.Apply(ctx, e); err != nil {
		return err
	}
	var err error
	for _, d := range verifyDelays {
		time.Sleep(d)
		var ok bool
		if ok, err = verify(ctx); err == nil && ok {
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
