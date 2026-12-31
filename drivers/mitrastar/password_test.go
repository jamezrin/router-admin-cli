package mitrastar

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

const newPassword = "Better-pass_1"

// withPasswordPage has the hash of the password "OldPassword1".
func withPasswordPage(f *fakePanel) {
	f.pages["/cgi-bin/"+managementPage] = `var admin_pwd = '30d73776befa2f1492485ba9c23dfcc1';
	currentAccess: 1, submitSave: "updatePassword", password: str`
	f.onPost = func(_ string, form url.Values) string { f.password = form.Get("password"); return "" }
}

func change(s string) router.PasswordChange { return router.PasswordChange{New: router.NewSecret(s)} }

func TestPassword(t *testing.T) {
	refused := map[string]drivertest.RefusedInput[router.PasswordChange]{
		"current":   {In: change("OldPassword1"), Want: "current one"},
		"short":     {In: change("Abc123."), Want: "8 to 32"},
		"long":      {In: change(strings.Repeat("Ab1", 11)), Want: "8 to 32"},
		"simple":    {In: change("abcdefgh1"), Want: "at least two"},
		"space":     {In: change("Abcdef 123"), Want: "can only have"},
		"accent":    {In: change("Contraseña1"), Want: "can only have"},
		"symbol":    {In: change("Abcdef123&"), Want: "can only have"},
		"empty":     {In: change(""), Want: "8 to 32"},
		"not given": {In: router.PasswordChange{New: router.HiddenSecret()}, Want: "not known"},
	}
	drivertest.RunAction(t, panelSuite(withPasswordPage), func(r *router.Router) router.Action[router.PasswordChange, router.None] { return r.System.Password },
		drivertest.Inputs[router.PasswordChange]{Valid: map[string]router.PasswordChange{"new": change(newPassword)}, Refused: refused})

	f := newFakePanel(t)
	withPasswordPage(f)
	r := f.open(t)
	if err := router.Run(t.Context(), r.System.Password, change(newPassword), nil); err != nil {
		t.Fatal(err)
	}
	wantPosts(t, f, "/cgi-bin/mhs_management.cgi?currentAccess=1&password="+newPassword+"&submitSave=updatePassword")
	if f.attempts != 2 {
		t.Errorf("logged in %d times, want 2", f.attempts)
	}
	get(t, r.System.Status) // the session goes on
}

func TestPasswordNotApplied(t *testing.T) {
	f := newFakePanel(t)
	withPasswordPage(f)
	r := f.open(t)
	f.ignore = true
	err := router.Run(t.Context(), r.System.Password, change(newPassword), nil)
	if !errors.Is(err, router.ErrBadPassword) || !strings.Contains(err.Error(), "the old one may still work") || strings.Contains(err.Error(), newPassword) {
		t.Errorf("got %v", err)
	}
	if f.attempts != 2 {
		t.Errorf("tried %d passwords, want 2", f.attempts)
	}
}
