package mitrastar

import (
	"context"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

// setting implements router.Setting for a value with a page of its own.
type setting[T comparable] struct {
	writer
	name string // of the page
	read router.ReaderFunc[T]
	// form checks that before can become after and returns the form for it.
	form func(ctx context.Context, before, after T) (url.Values, error)
	// warning describes the impact of setting a value. Optional.
	warning func(after T) string
}

func (s setting[T]) Get(ctx context.Context) (T, error) { return s.read(ctx) }

func (s setting[T]) Check(ctx context.Context, e router.Edit[T]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s setting[T]) Apply(ctx context.Context, e router.Edit[T]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+s.name, form)
}

var _ router.Impacter[router.Edit[router.DMZ]] = setting[router.DMZ]{}

func (s setting[T]) Impact(_ context.Context, e router.Edit[T]) (router.Impact, error) {
	if s.warning == nil {
		return router.Impact{}, nil
	}
	return router.Impact{Warning: s.warning(*e.After)}, nil
}

func (s setting[T]) prepare(ctx context.Context, e router.Edit[T]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	now, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	if now != *e.Before {
		return nil, router.ErrStale
	}
	return s.form(ctx, now, *e.After)
}
