package mitrastar

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

var logEntries = []router.LogEntry{
	{Time: "Jan 1 10:00:00", Level: "info", Message: "DHCP client connect,IP:192.168.1.54, mac:02:00:00:00:00:18"},
	{Time: "Jan 1 10:00:05", Level: "debug", Message: "sample message"},
	{Time: "Jan 1 10:00:09", Level: "error", Message: "another message"},
}

func TestLog(t *testing.T) {
	equal(t, list(t, saved(t, nil).System.Log), logEntries)

	view, entries := fixture(t, "viewlog.cgi.html"), fixture(t, "ViewSyslog.cgi.html")
	for name, tc := range map[string]struct{ view, entries, want string }{
		"filtered in the panel": {selectOption(view, "all", "PPP"), entries, "show only"},
		"other view page":       {"<html></html>", entries, "no selected option"},
		"other log page":        {view, "<html></html>", "not found"},
		"cut":                   {view, entries[:len(entries)-20], "incomplete"},
		"unknown level":         {view, strings.Replace(entries, "DEBUG", "LOUD", 1), "level"},
		"missing cell":          {view, strings.Replace(entries, `<td width="20%" class="table_font" id="ViewSyslog_Level_2">DEBUG</td>`, "", 1), "fields"},
	} {
		got, err := saved(t, map[string]string{logPage: tc.view, logListPage: tc.entries}).System.Log.List(t.Context())
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, %v, want %q", name, got, err, tc.want)
		}
	}
}

// selectOption moves the selection of the first list that has both options.
func selectOption(page, from, to string) string {
	page = strings.Replace(page, `value="`+from+`" selected`, `value="`+from+`" `, 1)
	return strings.Replace(page, `value="`+to+`" `, `value="`+to+`" selected`, 1)
}

// fakeLog remembers the category like the router.
type fakeLog struct {
	t        *testing.T
	category string
	ignore   bool // accept writes without applying them
	broken   bool // fail to return the log
	forms    []string
	read     []string // the category shown when the log was read
}

func (f *fakeLog) fetch(_ context.Context, path string) (string, error) {
	name := strings.TrimPrefix(path, "/cgi-bin/")
	if name == logPage {
		return selectOption(fixture(f.t, name+".html"), "all", f.category), nil
	}
	f.read = append(f.read, f.category)
	if f.broken {
		return "", errStatus
	}
	return fixture(f.t, name+".html"), nil
}

func (f *fakeLog) post(_ context.Context, path string, form url.Values) error {
	f.forms = append(f.forms, path+"?"+form.Encode())
	if !f.ignore {
		f.category = form.Get("view_log_category")
	}
	return nil
}

func TestLogCategory(t *testing.T) {
	show := func(category string) string {
		return "/cgi-bin/viewlog.cgi?ViewLog_Submit=1&syslog_clear=0&view_log_category=" + category + "&view_log_level=all"
	}
	for name, tc := range map[string]struct {
		fake        fakeLog
		category    string
		want        string // error
		forms, read []string
	}{
		"by value":           {fakeLog{category: "all"}, "ppp", "", []string{show("PPP"), show("all")}, []string{"PPP"}},
		"by label":           {fakeLog{category: "all"}, "system maintenance", "", []string{show("SystemMainten"), show("all")}, []string{"SystemMainten"}},
		"already shown":      {fakeLog{category: "PPP"}, "PPP", "", nil, []string{"PPP"}},
		"all, when filtered": {fakeLog{category: "PPP"}, "all", "", []string{show("all"), show("PPP")}, []string{"all"}},
		"unknown":            {fakeLog{category: "all"}, "nope", "the router has all, WAN-DHCP, PPP", nil, nil},
		"ignored":            {fakeLog{category: "all", ignore: true}, "PPP", "did not switch", []string{show("PPP"), show("all")}, nil},
		"failed read":        {fakeLog{category: "all", broken: true}, "PPP", errStatus.Error(), []string{show("PPP"), show("all")}, []string{"PPP"}},
	} {
		f := tc.fake
		f.t = t
		got, err := categoryLog{writer{device: device{fetch: f.fetch, post: f.post}}}.ListCategory(t.Context(), tc.category)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			equal(t, got, logEntries)
		} else if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
		equal(t, f.forms, tc.forms)
		equal(t, f.read, tc.read)
	}
}

func TestLogViewIsPutBackWhenCancelled(t *testing.T) {
	f := &fakeLog{t: t, category: "all"}
	ctx, cancel := context.WithCancel(t.Context())
	l := categoryLog{writer{device: device{fetch: func(ctx context.Context, path string) (string, error) {
		if strings.HasSuffix(path, logListPage) {
			cancel()
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return f.fetch(ctx, path)
	}, post: func(ctx context.Context, path string, form url.Values) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return f.post(ctx, path, form)
	}}}}
	if _, err := l.ListCategory(ctx, "PPP"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
	if f.category != "all" {
		t.Errorf("the panel was left showing %q", f.category)
	}
}
