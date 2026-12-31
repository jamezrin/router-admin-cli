package mitrastar

import (
	"context"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	natPage        = "NAT_General.cgi"
	natLoopback    = "natLoopback"
	natFullFeature = "FullNat"
)

// natForm returns the form of the general NAT settings with their current
// values, as the page always submits them all.
func (d device) natForm(ctx context.Context) (url.Values, error) {
	p, err := d.page(ctx, natPage)
	if err != nil {
		return nil, err
	}
	return url.Values{
		"ApplyFlag":     {"1"},
		"natPvcFlag":    {p.input("natPvcFlag")},
		"natActiveFlag": {p.input("natActiveFlag")},
		natFullFeature:  {onOff(p.checked(natFullFeature))},
		natLoopback:     {onOff(p.checked(natLoopback))},
	}, p.err
}

// saveNAT changes one field of the general NAT settings. It returns
// router.ErrStale if the field no longer has the value before, and only checks
// that if post is nil.
func (d device) saveNAT(ctx context.Context, post postFunc, field string, before, after bool) error {
	form, err := d.natForm(ctx)
	if err != nil {
		return err
	}
	if form.Get(field) != onOff(before) {
		return router.ErrStale
	}
	if post == nil {
		return nil
	}
	form.Set(field, onOff(after))
	return post(ctx, "/cgi-bin/"+natPage, form)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (d device) natSettings(ctx context.Context) (router.NATSettings, error) {
	form, err := d.natForm(ctx)
	return router.NATSettings{Loopback: form.Get(natLoopback) == "on"}, err
}

// natSetting implements router.Setting.
type natSetting struct{ writer }

func (s natSetting) Get(ctx context.Context) (router.NATSettings, error) { return s.natSettings(ctx) }

func (s natSetting) Check(ctx context.Context, e router.Edit[router.NATSettings]) error {
	return s.save(ctx, nil, e)
}

func (s natSetting) Apply(ctx context.Context, e router.Edit[router.NATSettings]) error {
	return s.save(ctx, s.post, e)
}

func (s natSetting) save(ctx context.Context, post postFunc, e router.Edit[router.NATSettings]) error {
	if e.Before == nil || e.After == nil {
		return errEmptyEdit
	}
	return s.saveNAT(ctx, post, natLoopback, e.Before.Loopback, e.After.Loopback)
}

// fullFeatureNAT allows a connection to use the "Full Feature" mode, in which
// it follows a set of address mappings. It is not full-cone NAT, which is the
// NAT type of each connection. Turning it on changes no connection by itself.
type fullFeatureNAT struct {
	Enabled bool `json:"enabled" help:"let connections use address mappings"`
}

func (d device) fullFeatureNAT(ctx context.Context) (fullFeatureNAT, error) {
	form, err := d.natForm(ctx)
	return fullFeatureNAT{form.Get(natFullFeature) == "on"}, err
}

// fullFeatureSetting implements router.Setting.
type fullFeatureSetting struct{ writer }

func (s fullFeatureSetting) Get(ctx context.Context) (fullFeatureNAT, error) {
	return s.fullFeatureNAT(ctx)
}

func (s fullFeatureSetting) Check(ctx context.Context, e router.Edit[fullFeatureNAT]) error {
	return s.save(ctx, nil, e)
}

func (s fullFeatureSetting) Apply(ctx context.Context, e router.Edit[fullFeatureNAT]) error {
	return s.save(ctx, s.post, e)
}

var _ router.Impacter[router.Edit[fullFeatureNAT]] = fullFeatureSetting{}

func (s fullFeatureSetting) Impact(_ context.Context, e router.Edit[fullFeatureNAT]) (router.Impact, error) {
	if e.After.Enabled {
		return router.Impact{}, nil
	}
	return router.Impact{Warning: "a connection in this NAT mode may stop working"}, nil
}

func (s fullFeatureSetting) save(ctx context.Context, post postFunc, e router.Edit[fullFeatureNAT]) error {
	if e.Before == nil || e.After == nil {
		return errEmptyEdit
	}
	return s.saveNAT(ctx, post, natFullFeature, e.Before.Enabled, e.After.Enabled)
}
