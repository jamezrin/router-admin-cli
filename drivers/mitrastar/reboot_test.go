package mitrastar

import (
	"net/url"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

func TestReboot(t *testing.T) {
	prepare := func(f *fakePanel) {
		f.pages["/cgi-bin/"+managementPage] = `restoreFlag: 1, submitSave: "restart"`
		f.onPost = func(string, url.Values) string { f.session = 0; return "" }
	}
	pick := func(r *router.Router) router.Action[router.None, router.None] { return r.System.Reboot }
	drivertest.RunAction(t, panelSuite(prepare), pick, drivertest.Inputs[router.None]{Valid: map[string]router.None{"reboot": {}}})

	f := newFakePanel(t)
	prepare(f)
	r := f.open(t)
	if err := router.Run(t.Context(), r.System.Reboot, router.None{}, nil); err != nil {
		t.Fatal(err)
	}
	wantPosts(t, f, "/cgi-bin/mhs_management.cgi?restoreFlag=1&submitSave=restart")
	if f.logins != 2 {
		t.Errorf("logged in %d times, want 2", f.logins)
	}

	// The same restoreFlag means a factory reset with another word.
	f.pages["/cgi-bin/"+managementPage] = `restoreFlag: 1, submitSave: "restoreToDefault"`
	if err := router.Run(t.Context(), r.System.Reboot, router.None{}, nil); err == nil || len(f.posts) != 1 {
		t.Errorf("got %v after %d writes", err, len(f.posts)-1)
	}
}
