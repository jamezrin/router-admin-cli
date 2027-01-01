package router

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/jamezrin/router-admin-cli/internal/wait"
)

var (
	// ErrReadOnly means a feature can be read but not changed on this router.
	ErrReadOnly = errors.New("read-only on this router")
	// ErrUntested means that changes were never tried on this model and
	// firmware. It is also an ErrReadOnly.
	ErrUntested = fmt.Errorf("%w: changing it was never tried on this model and firmware", ErrReadOnly)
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
	// At is the position of After in an Ordered list once the edit is done,
	// from 0. By default After takes the place of Before, or goes last.
	At *int `json:"at,omitempty"`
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

// Writer makes changes to a feature. It may also implement Tester, Limiter,
// Impacter, Reopener, Confirmer and Ordered.
type Writer[T any] interface {
	// Check reports why the router would refuse e. It never writes.
	Check(ctx context.Context, e Edit[T]) error
	// Apply writes e. It must return ErrStale without writing if e.Before is no
	// longer what the router has, and must not retry a write.
	Apply(ctx context.Context, e Edit[T]) error
}

// Tester is implemented by writers and actions that may not have been tried on
// the router's model and firmware.
type Tester interface{ Tested() bool }

// Ordered is implemented by editors of lists whose order matters, such as
// firewall rules. Save then also verifies the order.
type Ordered interface{ Ordered() }

// Spreader is implemented by editors of lists where a change may reach other
// items, such as a switch that is the same for several networks. Spread returns
// want, the list with only e applied, as it is if that happens. Save accepts
// both.
type Spreader[T any] interface {
	Spread(ctx context.Context, want []T, e Edit[T]) ([]T, error)
}

// Item is an element of an editable list.
type Item[T any] interface {
	comparable
	// WithoutID returns the item without the identifier the router gave it,
	// which may change when other items do.
	WithoutID() T
}

// Editable returns l as an Editor, or ErrReadOnly or ErrUnsupported. With
// ErrUntested it returns the Editor too, for users who accept the risk.
func Editable[T any](l Lister[T]) (Editor[T], error) { return writable[Editor[T]](l) }

// Changeable is like Editable for a Setting.
func Changeable[T any](r Reader[T]) (Setting[T], error) { return writable[Setting[T]](r) }

func writable[W any](feature any) (W, error) {
	w, ok := feature.(W)
	switch {
	case feature == nil:
		return w, ErrUnsupported
	case !ok:
		return w, ErrReadOnly
	case !tested(feature):
		return w, ErrUntested
	}
	return w, nil
}

func tested(feature any) bool {
	t, ok := feature.(Tester)
	return !ok || t.Tested()
}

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
	_, ordered := ed.(Ordered)
	want, err := expected(before, e, ordered)
	if err != nil {
		return err
	}
	spread := want
	if s, ok := ed.(Spreader[T]); ok {
		if spread, err = s.Spread(ctx, slices.Clone(want), e); err != nil {
			return err
		}
	}
	return write(ctx, ed, e, func(ctx context.Context) error { return ed.Apply(ctx, e) }, func(ctx context.Context) (bool, error) {
		list, err := ed.List(ctx)
		after := withoutIDs(list)
		return sameItems(want, after, ordered) || sameItems(spread, after, ordered), err
	})
}

// SaveSetting checks and applies e, then reads the setting back to confirm it.
// Once the write starts, cancelling ctx does not stop it.
func SaveSetting[T any](ctx context.Context, s Setting[T], e Edit[T]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	return write(ctx, s, e, func(ctx context.Context) error { return s.Apply(ctx, e) }, func(ctx context.Context) (bool, error) {
		after, err := s.Get(ctx)
		return err == nil && matches(*e.After, after), err
	})
}

// writeTimeout bounds a write, and then its verification.
const writeTimeout = 45 * time.Second

// verifyDelays are the waits before each attempt to verify a write, as routers
// may take a few seconds to apply one.
var verifyDelays = []time.Duration{0, time.Second, 2 * time.Second, 4 * time.Second}

// write sends a checked change once and waits until verify succeeds, logging in
// again if the change ends the session. w is the writer or action, and verify is
// nil if there is nothing to read back.
func write[C any](ctx context.Context, w any, change C, send func(context.Context) error, verify verifyFunc) error {
	impact, err := impactOf(ctx, w, change)
	if err != nil {
		return err
	}
	if _, ok := w.(Confirmer); impact.Reverts && !ok {
		return fmt.Errorf("driver bug: %T cannot confirm its changes", w)
	}
	limit := writeTimeout
	session, ok := w.(Reopener)
	if impact.Reconnect != nil {
		if !ok {
			return fmt.Errorf("driver bug: %T ends the session but cannot log in again", w)
		}
		limit = max(limit, impact.Reconnect.Timeout)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	sent := send(detached)
	if sent != nil && !errors.Is(sent, ErrInterrupted) {
		return sent
	}
	switch {
	case impact.Final:
		return nil
	case impact.Reconnect != nil:
		err = reconnect(ctx, session, *impact.Reconnect, verify)
	case verify == nil:
		err = sent
	default:
		if err = readBack(ctx, impact.Settle, verify); err != nil {
			err = errors.Join(err, sent)
		}
	}
	if c, ok := w.(Confirmer); ok && err == nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
		defer cancel()
		err = c.Confirm(ctx)
	}
	if err != nil && impact.Reverts {
		return fmt.Errorf("%w: %w", ErrReverting, err)
	}
	return err
}

// readBack runs verify until it succeeds. Cancelling ctx does not stop it. If
// settle is given, it goes on for that long.
func readBack(ctx context.Context, settle time.Duration, verify verifyFunc) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), max(writeTimeout, settle))
	defer cancel()
	var err error
	read := false
	end := time.Now().Add(settle)
	for i := 0; i < len(verifyDelays) || time.Now().Before(end); i++ {
		d := verifyDelays[min(i, len(verifyDelays)-1)]
		if err = wait.Sleep(ctx, d); err != nil {
			break
		}
		var ok bool
		if ok, err = verify(ctx); err == nil && ok {
			return nil
		}
		read = read || err == nil
	}
	if err != nil && !(read && ctx.Err() != nil) { // else only the last attempt ran out of time
		return fmt.Errorf("%w: could not read them back: %w", ErrUnverified, err)
	}
	return ErrUnverified
}

// expected returns the items that should exist once e is applied to list.
func expected[T Item[T]](list []T, e Edit[T], ordered bool) ([]T, error) {
	if e.At != nil && !ordered {
		return nil, errors.New("the order of this list cannot be changed")
	}
	want, at := withoutIDs(list), len(list)
	if e.Before != nil {
		if at = slices.Index(list, *e.Before); at < 0 {
			return nil, ErrStale
		}
		want = slices.Delete(want, at, at+1)
	}
	if e.After == nil {
		return want, nil
	}
	if e.At != nil {
		if at = *e.At; at < 0 || at > len(want) {
			return nil, fmt.Errorf("the list has no position %d", at)
		}
	}
	return slices.Insert(want, at, (*e.After).WithoutID()), nil
}

func withoutIDs[T Item[T]](list []T) []T {
	out := make([]T, len(list))
	for i, v := range list {
		out[i] = v.WithoutID()
	}
	return out
}

func sameItems[T comparable](want, got []T, ordered bool) bool {
	if len(want) != len(got) {
		return false
	}
	if ordered {
		return matches(want, got)
	}
	// Pair equal items first, so that a hidden secret, which matches any other,
	// does not take the place of an exact match.
	got = slices.Clone(got)
	for _, same := range []func(a, b T) bool{
		func(a, b T) bool { return a == b },
		func(a, b T) bool { return matches(a, b) },
	} {
		var left []T
		for _, w := range want {
			if i := slices.IndexFunc(got, func(g T) bool { return same(w, g) }); i >= 0 {
				got = slices.Delete(got, i, i+1)
			} else {
				left = append(left, w)
			}
		}
		want = left
	}
	return len(want) == 0
}

// unchanged reports whether e has no effect.
func (e Edit[T]) unchanged() bool {
	return e.Before != nil && e.After != nil && e.At == nil && reflect.DeepEqual(*e.Before, *e.After)
}
