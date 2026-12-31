package mitrastar

import (
	"context"
	"errors"
	"io"
	"net/url"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	logFile = "/System.log"
)

// logExport implements router.Downloader.
type logExport struct{ device }

func (l logExport) Download(ctx context.Context, w io.Writer) error {
	if err := l.post(ctx, "/cgi-bin/"+logPage, url.Values{"Export": {"1"}}); err != nil {
		return err
	}
	return l.export(ctx, logFile, w)
}

// logForm returns the form of the log page, which keeps the filter that the
// panel is using.
func (d device) logForm(ctx context.Context, script string) (url.Values, error) {
	p, err := d.pageWith(ctx, logPage, script)
	if err != nil {
		return nil, err
	}
	return url.Values{
		"ViewLog_Submit":    {"1"},
		"syslog_clear":      {"0"},
		"view_log_category": {p.optionOrFirst("view_log_category")},
		"view_log_level":    {p.optionOrFirst("view_log_level")},
	}, p.err
}

// logClear implements router.Action.
type logClear struct{ writer }

func (l logClear) Check(ctx context.Context, _ router.None) error {
	_, err := l.logForm(ctx, "syslog_clear: 1")
	return err
}

func (l logClear) Run(ctx context.Context, _ router.None, _ func(router.None)) error {
	form, err := l.logForm(ctx, "syslog_clear: 1")
	if err != nil {
		return err
	}
	form.Set("syslog_clear", "1")
	return l.post(ctx, "/cgi-bin/"+logPage, form)
}

// logEmail implements router.Action.
type logEmail struct{ writer }

func (l logEmail) Check(ctx context.Context, _ router.None) error {
	s, err := logSettings{l.writer}.Get(ctx)
	if err != nil {
		return err
	}
	if s.Mail.Server == "" {
		return errors.New("the router has no mail server to send the log")
	}
	_, err = l.logForm(ctx, "EmailLogNow")
	return err
}

func (l logEmail) Run(ctx context.Context, _ router.None, _ func(router.None)) error {
	form, err := l.logForm(ctx, "EmailLogNow")
	if err != nil {
		return err
	}
	form.Set("EmailLogNow", "1")
	return l.post(ctx, "/cgi-bin/"+logPage, form)
}
