package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	logPage     = "viewlog.cgi"
	logListPage = "ViewSyslog.cgi"
	allLogs     = "all"
)

// logView is what the panel's log page shows. The router remembers it, and the
// log it returns has nothing else.
type logView struct{ category, level string }

func (v logView) String() string {
	return fmt.Sprintf("category %q and level %q", v.category, v.level)
}

// logOption is a category, which the panel shows with a longer label.
type logOption struct{ value, label string }

func (d device) logView(ctx context.Context) (logView, []logOption, error) {
	p, err := d.page(ctx, logPage)
	if err != nil {
		return logView{}, nil, err
	}
	v := logView{p.selected("view_log_category"), p.selected("view_log_level")}
	var categories []logOption
	p.byID("view_log_category").Find("option").Each(func(_ int, o *goquery.Selection) {
		categories = append(categories, logOption{o.AttrOr("value", ""), clean(o.Text())})
	})
	return v, categories, p.err
}

// log returns the whole log. It does not change the view, so it fails if the
// panel is hiding part of the log.
func (d device) log(ctx context.Context) ([]router.LogEntry, error) {
	v, _, err := d.logView(ctx)
	if err != nil {
		return nil, err
	}
	if v != (logView{allLogs, allLogs}) {
		return nil, fmt.Errorf("the router's log page is set to show only %s; set both to ALL there to read the whole log", v)
	}
	return d.logEntries(ctx)
}

func (d device) logEntries(ctx context.Context) ([]router.LogEntry, error) {
	p, err := d.page(ctx, logListPage)
	if err != nil {
		return nil, err
	}
	// Logs are long, so notice if the page was cut.
	if !strings.Contains(p.raw, "</html>") {
		p.fail("the log is incomplete")
	}
	var out []router.LogEntry
	rows := p.rows("Message")
	for i, c := range rows {
		if len(c) != 4 {
			p.fail("log entry has %d fields instead of 4", len(c))
			break
		}
		if i == len(rows)-1 && strings.Join(c, "") == "" {
			break // the table ends with a blank row
		}
		level, err := router.ParseLogLevel(c[2])
		if err != nil {
			p.fail("%v", err)
		}
		out = append(out, router.LogEntry{Time: c[1], Level: level, Message: c[3]})
	}
	return out, p.err
}

// categoryLog implements router.CategoryLog.
type categoryLog struct{ writer }

func (l categoryLog) List(ctx context.Context) ([]router.LogEntry, error) { return l.log(ctx) }

// ListCategory changes the panel's view while it reads the log, as there is no
// other way to filter by category.
func (l categoryLog) ListCategory(ctx context.Context, category string) (out []router.LogEntry, err error) {
	old, categories, err := l.logView(ctx)
	if err != nil {
		return nil, err
	}
	want, err := findCategory(categories, category)
	if err != nil {
		return nil, err
	}
	view := logView{want, allLogs}
	if view == old {
		return l.logEntries(ctx)
	}
	defer func() {
		// Put the view back even if ctx was cancelled.
		if rerr := l.setView(context.WithoutCancel(ctx), old); rerr != nil {
			err = errors.Join(err, fmt.Errorf("could not set the router's log page back to %s: %w", old, rerr))
		}
	}()
	if err := l.setView(ctx, view); err != nil {
		return nil, err
	}
	now, _, err := l.logView(ctx)
	if err != nil {
		return nil, err
	}
	if now != view {
		return nil, fmt.Errorf("the router did not switch its log page to %s", view)
	}
	return l.logEntries(ctx)
}

func (l categoryLog) setView(ctx context.Context, v logView) error {
	return l.post(ctx, "/cgi-bin/"+logPage, url.Values{
		"ViewLog_Submit":    {"1"},
		"syslog_clear":      {"0"},
		"view_log_category": {v.category},
		"view_log_level":    {v.level},
	})
}

func findCategory(categories []logOption, name string) (string, error) {
	var valid []string
	for _, c := range categories {
		if strings.EqualFold(name, c.value) || strings.EqualFold(name, c.label) {
			return c.value, nil
		}
		valid = append(valid, c.value)
	}
	return "", fmt.Errorf("no log category %q; the router has %s", name, strings.Join(valid, ", "))
}
