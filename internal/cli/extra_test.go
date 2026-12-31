package cli

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// login is an extension with a secret.
type login struct {
	User string        `json:"user" help:"who logs in"`
	Key  router.Secret `json:"key"`
	Mode string        `json:"mode" enum:"one,many"`
}

type fakeLogin struct {
	login
	untested bool
	impact   router.Impact
	writes   int
}

func (f *fakeLogin) Get(context.Context) (login, error) { return f.login, nil }

func (f *fakeLogin) Check(_ context.Context, e router.Edit[login]) error {
	if e.After.User == "" {
		return errors.New("no user")
	}
	return nil
}

func (f *fakeLogin) Apply(_ context.Context, e router.Edit[login]) error {
	f.login = *e.After
	f.writes++
	return nil
}

func (f *fakeLogin) Tested() bool { return !f.untested }

func (f *fakeLogin) Reopen(context.Context, netip.Addr) error { return nil }

func (f *fakeLogin) Confirm(context.Context) error { return nil }

func (f *fakeLogin) Impact(context.Context, router.Edit[login]) (router.Impact, error) {
	return f.impact, nil
}

type pool struct {
	ID    string `json:"id"`
	Start string `json:"start"`
	Count int    `json:"count"`
}

func (p pool) WithoutID() pool { p.ID = ""; return p }

type fakePools struct{ items []pool }

func (f *fakePools) List(context.Context) ([]pool, error) { return f.items, nil }

func (*fakePools) Check(context.Context, router.Edit[pool]) error { return nil }

func (f *fakePools) Apply(_ context.Context, e router.Edit[pool]) error {
	f.items = slices.DeleteFunc(slices.Clone(f.items), func(p pool) bool { return e.Before != nil && p == *e.Before })
	if e.After != nil {
		f.items = append(f.items, *e.After)
	}
	return nil
}

type targetInput struct {
	Host string `json:"host"`
}

type reply struct {
	Seq int `json:"seq"`
}

// fakePing is harmless, and fakeReset is not.
type fakePing struct{ runs int }

func (*fakePing) Harmless() {}

func (*fakePing) Check(_ context.Context, in targetInput) error {
	if in.Host == "" {
		return errors.New("no host")
	}
	return nil
}

func (f *fakePing) Run(_ context.Context, _ targetInput, emit func(reply)) error {
	f.runs++
	emit(reply{1})
	emit(reply{2})
	return nil
}

type fakeReset struct{ runs int }

func (*fakeReset) Check(context.Context, router.None) error { return nil }

func (*fakeReset) Impact(context.Context, router.None) (router.Impact, error) {
	return router.Impact{Warning: "all settings are lost", Final: true}, nil
}

func (f *fakeReset) Run(context.Context, router.None, func(router.None)) error {
	f.runs++
	return nil
}

type extras struct {
	*fakeDriver
	login *fakeLogin
	pools *fakePools
	ping  *fakePing
	reset *fakeReset
}

func withExtras() extras {
	e := extras{
		login: &fakeLogin{login: login{User: "me", Key: router.NewSecret("hunter2"), Mode: "one"}},
		pools: &fakePools{items: []pool{{"1", "10.0.0.1", 5}, {"2", "10.0.0.9", 5}}},
		ping:  &fakePing{}, reset: &fakeReset{},
	}
	e.fakeDriver = &fakeDriver{extra: []router.Extension{
		router.ExtendSetting("login", "Who may log in", e.login),
		router.ExtendEditor("pools", "Address pools", e.pools),
		router.ExtendAction("ping", "Ping a host", e.ping),
		router.ExtendAction("reset", "Forget everything", e.reset),
	}}
	return e
}

func secretFile(t *testing.T, text string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func oneSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestExtraReads(t *testing.T) {
	for args, want := range map[string]string{
		"extra":                                  "login  setting  Who may log in",
		"extra --json":                           `"help": "who logs in"`,
		"extra fields login":                     "mode   text: one, many",
		"extra show login":                       "key   ••••",
		"extra show login --json":                `"key": "••••"`,
		"extra show login --show-secrets":        "key   hunter2",
		"extra show login --json --show-secrets": `"key": "hunter2"`,
		"extra show pools":                       "ID  START     COUNT\n1   10.0.0.1  5\n",
		"extra show pools --json":                `"start": "10.0.0.9"`,
		"features":                               "run            Forget everything",
		"features --json":                        `"name": "extra pools",`,
	} {
		out, err := runOn(t, withExtras().fakeDriver, strings.Fields(args)...)
		// The width of the columns depends on every feature.
		if err != nil || !strings.Contains(oneSpace(out), oneSpace(want)) {
			t.Errorf("%s: got %s, %v, want %q", args, out, err, want)
		}
		if !strings.Contains(args, "--show-secrets") && strings.Contains(out, "hunter2") {
			t.Errorf("%s: shows the secret", args)
		}
	}
}

func TestExtraSet(t *testing.T) {
	e := withExtras()
	out, err := runOn(t, e.fakeDriver, "extra", "set", "login", "mode=many", "key=@"+secretFile(t, "new key"), "--yes", "--json", "--show-secrets")
	if err != nil {
		t.Fatal(err)
	}
	if want := (login{"me", router.NewSecret("new key"), "many"}); e.login.login != want {
		t.Errorf("saved %+v", e.login)
	}
	if strings.Contains(out, "hunter2") || strings.Contains(out, "new key") || !strings.Contains(out, "* key changed") || !strings.Contains(out, `"applied": true`) {
		t.Errorf("got %s", out)
	}
}

func TestExtraList(t *testing.T) {
	e := withExtras()
	for _, args := range []string{"add pools start=10.0.0.20 count=3", "edit pools 2 count=7", "rm pools 10.0.0.1"} {
		if out, err := runOn(t, e.fakeDriver, append([]string{"extra"}, strings.Fields(args+" --yes")...)...); err != nil {
			t.Fatalf("%s: %s, %v", args, out, err)
		}
	}
	if want := []pool{{"", "10.0.0.20", 3}, {"2", "10.0.0.9", 7}}; !slices.Equal(e.pools.items, want) {
		t.Errorf("got %+v, want %+v", e.pools.items, want)
	}
}

func TestExtraRun(t *testing.T) {
	e := withExtras()
	out, err := runOn(t, e.fakeDriver, "extra", "run", "ping", "host=example.com") // asks nothing
	if err != nil || out != "seq=1\nseq=2\n" {
		t.Errorf("got %q, %v", out, err)
	}
	if out, err = runOn(t, e.fakeDriver, "extra", "run", "reset", "--dry-run"); err != nil || !strings.Contains(out, "+ reset\nWarning: all settings are lost.\nDry run") {
		t.Errorf("got %q, %v", out, err)
	}
	if _, err = runOn(t, e.fakeDriver, "extra", "run", "reset"); !errors.Is(err, errNoConfirmation) || e.reset.runs != 0 {
		t.Errorf("got %v after %d runs", err, e.reset.runs)
	}
	if out, err = runOn(t, e.fakeDriver, "extra", "run", "reset", "--yes"); err != nil || e.reset.runs != 1 || !strings.HasSuffix(out, "Done.\n") {
		t.Errorf("got %q, %v after %d runs", out, err, e.reset.runs)
	}
}

func TestExtraMistakes(t *testing.T) {
	for args, want := range map[string]string{
		"show nope":                       "no extension",
		"show ping":                       "different type",
		"set pools start=1 --yes":         "different type",
		"set login nope=1 --yes":          `no field "nope"`,
		"set login mode=few --yes":        "not one of: one, many",
		"set login key=hunter3 --yes":     "is a secret",
		"set login key --yes":             "no terminal",
		"set login user= --yes":           "no user",
		"set login user=a user=b --yes":   "given twice",
		"set login user=a":                "--yes",
		"add pools id=4 --yes":            "chosen by the router",
		"edit pools 5 count=7 --yes":      "several items",
		"edit pools 9 count=7 --yes":      "no item",
		"run ping --yes":                  "no host",
		"set login key=@/nope/nope --yes": "no such file",
	} {
		e := withExtras()
		_, err := runOn(t, e.fakeDriver, append([]string{"extra"}, strings.Fields(args)...)...)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter3") {
			t.Errorf("%s: got %v, want %q", args, err, want)
		}
		if e.login.writes != 0 || len(e.pools.items) != 2 || e.ping.runs != 0 {
			t.Errorf("%s: wrote something", args)
		}
	}
}

func TestRisks(t *testing.T) {
	moved := &router.Reconnect{Address: netip.MustParseAddr("192.168.2.1")}
	for name, tc := range map[string]struct {
		untested bool
		impact   router.Impact
		flags    string
		fail     string
		want     string
	}{
		"untested":          {true, router.Impact{}, "--yes", "--allow-untested", ""},
		"untested, dry run": {true, router.Impact{}, "--dry-run", "", "Warning: this was never tried"},
		"untested, allowed": {true, router.Impact{}, "--yes --allow-untested", "", "Warning: this was never tried"},
		"warning":           {false, router.Impact{Warning: "phone is cut"}, "--yes", "", "Warning: phone is cut."},
		"warning in JSON":   {false, router.Impact{Warning: "phone is cut"}, "--dry-run --json", "", `"warning": "phone is cut"`},
		"lockout":           {false, router.Impact{Lockout: true}, "--yes", "--allow-disconnect", ""},
		"lockout, allowed":  {false, router.Impact{Lockout: true}, "--yes --allow-disconnect", "", "may lock you out"},
		"lockout, reverts":  {false, router.Impact{Lockout: true, Reverts: true}, "--yes", "", "undo it by itself"},
		"moves":             {false, router.Impact{Reconnect: moved}, "--yes", "", "use --host 192.168.2.1"},
	} {
		e := withExtras()
		e.login.untested, e.login.impact = tc.untested, tc.impact
		out, err := runOn(t, e.fakeDriver, append([]string{"extra", "set", "login", "user=you"}, strings.Fields(tc.flags)...)...)
		if (err == nil) != (tc.fail == "") || (err != nil && !strings.Contains(err.Error(), tc.fail)) || !strings.Contains(out, tc.want) {
			t.Errorf("%s: got %q, %v", name, out, err)
		}
		if wrote := err == nil && strings.Contains(tc.flags, "--yes"); (e.login.writes == 1) != wrote {
			t.Errorf("%s: wrote %d times", name, e.login.writes)
		}
	}
}
