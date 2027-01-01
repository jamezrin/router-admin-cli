package mitrastar

import (
	"context"
	"net/url"
	"sync"
	"time"
)

// recentPages keeps the pages of WiFi networks for a moment. The router makes a
// new encryption key for each one, which takes it seconds, and checking and
// describing a change needs the same ones several times.
//
// Apply must not use it: it needs the current key, and has to notice if someone
// else changed the network.
type recentPages struct {
	mu    sync.Mutex
	pages map[string]recentPage
	off   bool
}

type recentPage struct {
	html string
	read time.Time
}

const recentAge = 30 * time.Second

func (r *recentPages) get(name string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.pages[name]
	return p.html, ok && !r.off && time.Since(p.read) < recentAge
}

func (r *recentPages) put(name, html string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pages == nil {
		r.pages = map[string]recentPage{}
	}
	r.pages[name] = recentPage{html, time.Now()}
}

// stop makes every page be read again from now on, as a write changes them.
func (r *recentPages) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.off = true
}

// remember makes d keep pages until it writes anything.
func (d device) remember() device {
	recent, post := &recentPages{}, d.post
	d.recent = recent
	d.post = func(ctx context.Context, path string, form url.Values) error {
		recent.stop()
		return post(ctx, path, form)
	}
	return d
}

// recentPage is page, but may return one read a moment ago.
func (d device) recentPage(ctx context.Context, name string) (*page, error) {
	if d.recent == nil {
		return d.page(ctx, name)
	}
	if html, ok := d.recent.get(name); ok {
		return parsePage(name, html)
	}
	p, err := d.page(ctx, name)
	if err == nil {
		d.recent.put(name, p.raw)
	}
	return p, err
}
