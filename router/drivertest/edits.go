package drivertest

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// Edits are examples of changes to a feature, starting from the state of a new
// Fake.
type Edits[T any] struct {
	// Valid edits succeed.
	Valid map[string]router.Edit[T]
	// Unconfirmed are the names of valid edits that the router cannot confirm,
	// such as one of only a secret that it does not send back.
	Unconfirmed []string
	// Stale is an edit of something the router does not have.
	Stale router.Edit[T]
	// Refused edits are invalid.
	Refused map[string]Refusal[T]
}

// Refusal is an invalid edit and a part of the error it should give.
type Refusal[T any] struct {
	Edit router.Edit[T]
	Want string
}

// RunEditor checks the promises about changing a list.
func RunEditor[T router.Item[T]](t *testing.T, s Suite, list func(*router.Router) router.Lister[T], e Edits[T]) {
	runEdits(t, s, editorOf(list), e)
}

// RunSetting checks the promises about changing a single value.
func RunSetting[T any](t *testing.T, s Suite, value func(*router.Router) router.Reader[T], e Edits[T]) {
	runEdits(t, s, settingOf(value), e)
}

// Extension finds what an extension wraps, for the other functions. F is a
// router.Lister, router.Reader or router.Action.
func Extension[F any](name string) func(*router.Router) F {
	return func(r *router.Router) F {
		for _, x := range r.Extensions {
			if x.Name == name {
				return x.Unwrap().(F)
			}
		}
		var none F
		return none
	}
}

// untestedIsFine lets a write be tested against fakes before it was tried on
// real hardware.
func untestedIsFine(err error) error {
	if errors.Is(err, router.ErrUntested) {
		return nil
	}
	return err
}

// target is a feature that can be changed.
type target[T any] struct {
	router.Writer[T]
	save func(context.Context, router.Edit[T]) error
}

// targetFunc finds the feature to change in a router.
type targetFunc[T any] func(*router.Router) (target[T], error)

func editorOf[T router.Item[T]](list func(*router.Router) router.Lister[T]) targetFunc[T] {
	return func(r *router.Router) (target[T], error) {
		ed, err := router.Editable(list(r))
		return target[T]{ed, func(ctx context.Context, e router.Edit[T]) error { return router.Save(ctx, ed, e) }}, untestedIsFine(err)
	}
}

func settingOf[T any](value func(*router.Router) router.Reader[T]) targetFunc[T] {
	return func(r *router.Router) (target[T], error) {
		set, err := router.Changeable(value(r))
		return target[T]{set, func(ctx context.Context, e router.Edit[T]) error { return router.SaveSetting(ctx, set, e) }}, untestedIsFine(err)
	}
}

func (find targetFunc[T]) open(t testing.TB, s Suite) (*server, target[T]) {
	t.Helper()
	srv, r := s.open(t)
	w, err := find(r)
	if err != nil {
		t.Fatal(err)
	}
	return srv, w
}

func runEdits[T any](t *testing.T, s Suite, find targetFunc[T], e Edits[T]) {
	if len(e.Valid) == 0 {
		t.Fatal("no valid edits to test")
	}
	for name, edit := range e.Valid {
		t.Run("saves/"+name, func(t *testing.T) { checkSave(t, s, find, edit) })
		t.Run("does not repeat a failed write/"+name, func(t *testing.T) { checkFailedWrite(t, s, find, edit) })
	}
	t.Run("refuses a stale edit", func(t *testing.T) { checkStale(t, s, find, e.Stale) })
	for name, r := range e.Refused {
		t.Run("refuses/"+name, func(t *testing.T) { checkRefused(t, s, find, r) })
	}
	t.Run("notices ignored writes", func(t *testing.T) {
		t.Parallel()
		noticed := maps.Clone(e.Valid)
		for _, name := range e.Unconfirmed {
			delete(noticed, name)
		}
		checkIgnoredWrites(t, s, find, noticed)
	})
}

func checkSave[T any](t testing.TB, s Suite, find targetFunc[T], e router.Edit[T]) {
	srv, w := find.open(t, s)
	if err := w.Check(t.Context(), e); err != nil {
		t.Errorf("check: %v", err)
	}
	srv.wantWrites(t, 0)
	if err := w.save(t.Context(), e); err != nil {
		t.Errorf("save: %v", err)
	}
	srv.wantWrites(t, 1)
}

// checkFailedWrite drops the connection during a write. The router may have
// applied it, so repeating it is not safe.
func checkFailedWrite[T any](t testing.TB, s Suite, find targetFunc[T], e router.Edit[T]) {
	srv, w := find.open(t, s)
	srv.answer(Write, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	if err := w.Apply(t.Context(), e); err == nil {
		t.Error("no error for a failed write")
	}
	srv.wantWrites(t, 1)
}

func checkStale[T any](t testing.TB, s Suite, find targetFunc[T], e router.Edit[T]) {
	srv, w := find.open(t, s)
	for name, try := range map[string]func(context.Context, router.Edit[T]) error{
		"check": w.Check, "apply": w.Apply,
	} {
		if err := try(t.Context(), e); !errors.Is(err, router.ErrStale) {
			t.Errorf("%s: got %v, want ErrStale", name, err)
		}
	}
	srv.wantWrites(t, 0)
}

func checkRefused[T any](t testing.TB, s Suite, find targetFunc[T], r Refusal[T]) {
	srv, w := find.open(t, s)
	if err := w.save(t.Context(), r.Edit); err == nil || !strings.Contains(err.Error(), r.Want) {
		t.Errorf("got %v, want %q", err, r.Want)
	}
	srv.wantWrites(t, 0)
}

// checkIgnoredWrites saves all edits at once because router.Save waits several
// seconds for each to take effect.
func checkIgnoredWrites[T any](t testing.TB, s Suite, find targetFunc[T], edits map[string]router.Edit[T]) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for name, e := range edits {
		srv, w := find.open(t, s)
		srv.locked(srv.fake.IgnoreWrites)
		wg.Go(func() {
			if err := w.save(t.Context(), e); !errors.Is(err, router.ErrUnverified) {
				t.Errorf("%s: got %v, want ErrUnverified", name, err)
			}
			srv.wantWrites(t, 1)
		})
	}
}
