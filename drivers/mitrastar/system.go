package mitrastar

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	systemPage = "system.cgi"
	// maxTimeout is the largest number that fits in the field of the page.
	maxTimeout = 999999
	// A shorter session could end while a command runs, and 0 may mean anything.
	minSession = time.Minute
)

// systemSettings implements router.Setting.
type systemSettings struct{ writer }

func (s systemSettings) Get(ctx context.Context) (router.SystemSettings, error) {
	v, _, err := s.read(ctx)
	return v, err
}

// read also returns the unit of the page.
func (s systemSettings) read(ctx context.Context) (router.SystemSettings, time.Duration, error) {
	p, err := s.page(ctx, systemPage)
	if err != nil {
		return router.SystemSettings{}, 0, err
	}
	unit := p.timeUnit("StdioTimeout_unit")
	n := p.atoi("StdioTimeout", p.input("StdioTimeout"))
	return router.SystemSettings{SessionTimeout: router.Duration(time.Duration(n) * unit)}, unit, p.err
}

// timeUnit reads the unit written next to a field, in English or Spanish.
func (p *page) timeUnit(id string) time.Duration {
	s := strings.ToLower(p.text(id))
	seconds := strings.Contains(s, "sec") || strings.Contains(s, "seg")
	minutes := strings.Contains(s, "min")
	switch {
	case seconds && !minutes:
		return time.Second
	case minutes && !seconds:
		return time.Minute
	}
	p.fail("%s is not a known unit", id)
	return 0
}

func (s systemSettings) Check(ctx context.Context, e router.Edit[router.SystemSettings]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s systemSettings) Apply(ctx context.Context, e router.Edit[router.SystemSettings]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+systemPage, form)
}

func (s systemSettings) prepare(ctx context.Context, e router.Edit[router.SystemSettings]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	now, unit, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	if now != *e.Before {
		return nil, router.ErrStale
	}
	timeout := time.Duration(e.After.SessionTimeout)
	switch {
	case timeout < minSession || timeout > maxTimeout*unit:
		return nil, fmt.Errorf("the session timeout must be from %s to %s", minSession, maxTimeout*unit)
	case timeout%unit != 0:
		return nil, fmt.Errorf("the router counts the session timeout in units of %s", unit)
	}
	return url.Values{"adminFlag": {"1"}, "StdioTimeout": {strconv.FormatInt(int64(timeout/unit), 10)}}, nil
}
