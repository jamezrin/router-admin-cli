package mitrastar

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

const logHTML = `<select name="view_log_category"><option value="all">ALL</option><option value="NAT" selected>NAT</option></select>
<select name="view_log_level"><option value="all" selected>ALL</option></select>
<script>syslog_clear: 1, EmailLogNow: EmailLogNow.value</script>`

func withLogPage(f *fakePanel) { f.pages["/cgi-bin/"+logPage] = logHTML }

func TestLogExport(t *testing.T) {
	f := newFakePanel(t)
	f.onPost = func(string, url.Values) string { f.files[logFile] = "line\n"; return "" }
	var out bytes.Buffer
	if err := f.open(t).System.LogExport.Download(t.Context(), &out); err != nil || out.String() != "line\n" {
		t.Errorf("got %q, %v", out.String(), err)
	}
	wantPosts(t, f, "/cgi-bin/viewlog.cgi?Export=1")
}

func TestLogClear(t *testing.T) {
	pick := func(r *router.Router) router.Action[router.None, router.None] { return r.System.LogClear }
	drivertest.RunAction(t, panelSuite(withLogPage), pick, drivertest.Inputs[router.None]{Valid: map[string]router.None{"clear": {}}})

	f := newFakePanel(t)
	withLogPage(f)
	if err := router.Run(t.Context(), f.open(t).System.LogClear, router.None{}, nil); err != nil {
		t.Fatal(err)
	}
	wantPosts(t, f, "/cgi-bin/viewlog.cgi?ViewLog_Submit=1&syslog_clear=1&view_log_category=NAT&view_log_level=all")
}

func TestLogEmail(t *testing.T) {
	f := newFakePanel(t)
	withLogPage(f)
	r := f.open(t)
	if err := router.Run(t.Context(), r.System.LogEmail, router.None{}, nil); err == nil || !strings.Contains(err.Error(), "no mail server") || len(f.posts) != 0 {
		t.Errorf("got %v after %d writes", err, len(f.posts))
	}
	f.pages["/cgi-bin/"+logSettingsPage] = fill(t, fixture(t, logSettingsPage+".html"), map[string]string{"LogSettings_mailServer": "smtp.example.com"})
	if err := router.Run(t.Context(), r.System.LogEmail, router.None{}, nil); err != nil {
		t.Fatal(err)
	}
	wantPosts(t, f, "/cgi-bin/viewlog.cgi?EmailLogNow=1&ViewLog_Submit=1&syslog_clear=0&view_log_category=NAT&view_log_level=all")
}
