package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

// TestMain keeps every test away from the developer's config and keyring.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "router-admin")
	if err != nil {
		panic(err)
	}
	wait.Sleep = wait.NoSleep
	os.Setenv("XDG_CONFIG_HOME", dir)
	os.Unsetenv(envHost)
	os.Unsetenv(envPassword)
	keyring.MockInit()
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// namedDriver finds one model, and records where passwords are sent.
type namedDriver struct {
	fakeDriver
	name, model, accepts string
	sent                 []string
	detected             int
}

func (d *namedDriver) Name() string { return d.name }

func (d *namedDriver) Detect(context.Context, router.Endpoint) (router.Identity, error) {
	d.detected++
	if d.model == "" {
		return router.Identity{}, router.ErrNotDetected
	}
	return router.Identity{Driver: d.name, Model: d.model}, nil
}

func (d *namedDriver) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	d.sent = append(d.sent, strings.TrimSpace(c.Username+" "+c.Password)+" to "+e.URL)
	if c.Password != d.accepts {
		return nil, router.ErrBadPassword
	}
	return d.fakeDriver.Open(ctx, e, c)
}

// home is a fresh config and keyring, and two drivers of which b finds a router.
type home struct {
	t    *testing.T
	path string
	a, b *namedDriver
}

func newHome(t *testing.T) *home {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	return &home{t, filepath.Join(dir, "router-admin", "config.json"),
		&namedDriver{name: "a"}, &namedDriver{name: "b", model: "B1", accepts: "good"}}
}

func (h *home) run(args ...string) (string, error) {
	h.t.Helper()
	h.a.sent, h.b.sent, h.a.detected, h.b.detected = nil, nil, 0, 0
	cmd := New([]router.Driver{h.a, h.b})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(h.t.Context())
	return out.String(), err
}

// login runs login with a password file.
func (h *home) login(password string, args ...string) error {
	h.t.Helper()
	_, err := h.run(append([]string{"login", "--password-file", passwordFile(h.t, password)}, args...)...)
	return err
}

func (h *home) mustLogin(args ...string) {
	h.t.Helper()
	if err := h.login("good", args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) write(config string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(h.path, []byte(config), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// wantSent checks the passwords sent by the last command.
func (h *home) wantSent(want ...string) {
	h.t.Helper()
	if got := strings.Join(h.b.sent, ", "); got != strings.Join(want, ", ") || len(h.a.sent) != 0 {
		h.t.Errorf("sent %q and %q, want %q", got, h.a.sent, want)
	}
}

func passwordFile(t *testing.T, password string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(file, []byte(password), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func wantError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Errorf("got error %v, want %q", err, text)
	}
}

func TestLogin(t *testing.T) {
	h := newHome(t)
	h.mustLogin("--host", "Router.LAN/", "--username", "admin")
	h.wantSent("admin good to http://router.lan")
	b, err := os.ReadFile(h.path)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "routers": {
    "default": {
      "address": "http://router.lan",
      "driver": "b",
      "username": "admin"
    }
  }
}
`
	if string(b) != want {
		t.Errorf("config is %s, want %s", b, want)
	}

	if _, err := h.run("clients"); err != nil {
		t.Fatal(err)
	}
	h.wantSent("admin good to http://router.lan")
	if h.a.detected != 0 || h.b.closed != 2 {
		t.Errorf("tried driver a %d times, closed %d sessions", h.a.detected, h.b.closed)
	}

	if _, err := h.run("logout"); err != nil {
		t.Fatal(err)
	}
	_, err = h.run("clients")
	wantError(t, err, "no password")
	if out, err := h.run("logout"); err != nil || !strings.Contains(out, "No password") {
		t.Errorf("second logout: %q, %v", out, err)
	}
}

func TestLoginAgainKeepsAddress(t *testing.T) {
	h := newHome(t)
	h.mustLogin("--router", "attic", "--host", "10.0.0.1", "--username", "admin")
	h.b.model = "B2" // replaced
	h.mustLogin("--router", "attic")
	h.wantSent("admin good to http://10.0.0.1")
	if _, err := h.run("clients", "--router", "attic"); err != nil {
		t.Fatal(err)
	}
}

func TestRejectedLoginSavesNothing(t *testing.T) {
	h := newHome(t)
	if err := h.login("wrong"); !errors.Is(err, router.ErrBadPassword) {
		t.Errorf("got %v, want ErrBadPassword", err)
	}
	h.wantSent("wrong to http://192.168.1.1")
	if _, err := os.Stat(h.path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("config: %v", err)
	}
	if _, err := keyring.Get(keyringService, defaultProfile); !errors.Is(err, keyring.ErrNotFound) {
		t.Errorf("keyring: %v", err)
	}
}

func TestRouterPrecedence(t *testing.T) {
	h := newHome(t)
	h.mustLogin("--host", "10.0.0.1")
	h.mustLogin("--router", "attic", "--host", "10.0.0.2")
	file := passwordFile(t, "good")
	for _, tc := range []struct {
		env  string
		args []string
		want string
	}{
		{"10.0.0.4", []string{"--router", "attic"}, "10.0.0.2"},
		{"10.0.0.4", []string{"--host", "10.0.0.3"}, "10.0.0.3"},
		{"10.0.0.4", nil, "10.0.0.4"},
		{"", nil, "10.0.0.1"},
	} {
		t.Setenv(envHost, tc.env)
		if _, err := h.run(append([]string{"clients", "--password-file", file}, tc.args...)...); err != nil {
			t.Errorf("%v: %v", tc, err)
		}
		h.wantSent("good to http://" + tc.want)
	}
	_, err := h.run("clients", "--router", "attic", "--host", "10.0.0.3")
	wantError(t, err, "either --router or --host")
	_, err = h.run("clients", "--router", "nope")
	wantError(t, err, "attic, default")
}

func TestPasswordPrecedence(t *testing.T) {
	h := newHome(t)
	h.mustLogin()
	for _, tc := range []struct {
		env  string
		args []string
		want string
	}{
		{"env", []string{"--password-file", passwordFile(t, "file")}, "file"},
		{"env", nil, "env"},
		{"", nil, "good"},
	} {
		t.Setenv(envPassword, tc.env)
		h.b.accepts = tc.want
		if _, err := h.run(append([]string{"clients"}, tc.args...)...); err != nil {
			t.Errorf("%v: %v", tc, err)
		}
		h.wantSent(tc.want + " to http://192.168.1.1")
	}
}

// The saved password must only reach the router it was saved for.
func TestSavedPasswordIsBound(t *testing.T) {
	const config = `{"routers": {"default": {"address": "%", "driver": "b"}}}`
	for name, tc := range map[string]struct {
		change func(*home)
		args   []string
		fail   string
	}{
		"other model":   {func(h *home) { h.b.model = "B2" }, nil, "B1 (b) at http://192.168.1.1, not B2"},
		"other driver":  {func(h *home) { h.a.model, h.b.model = "A1", "" }, nil, "not the b router"},
		"any driver":    {func(h *home) { h.a.model = "A1"; h.write(`{"routers": {"default": {"address": "192.168.1.1"}}}`) }, nil, "not sent"},
		"other address": {func(h *home) { h.write(strings.Replace(config, "%", "10.0.0.1", 1)) }, nil, "not sent"},
		"other scheme":  {func(h *home) { h.write(strings.Replace(config, "%", "https://192.168.1.1", 1)) }, nil, "not sent"},
		"other user": {func(h *home) {
			h.write(`{"routers": {"default": {"address": "192.168.1.1", "driver": "b", "username": "x"}}}`)
		}, nil, "not sent"},
		"same host, no profile": {func(*home) {}, []string{"--host", "192.168.1.1"}, "no password"},
		"unknown driver": {func(h *home) {
			h.write(`{"routers": {"default": {"address": "192.168.1.1", "driver": "z"}}}`)
		}, nil, "unknown driver"},
		"unreadable": {func(*home) { _ = keyring.Set(keyringService, defaultProfile, "good") }, nil, "not readable"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			h.mustLogin()
			tc.change(h)
			_, err := h.run(append([]string{"clients"}, tc.args...)...)
			wantError(t, err, tc.fail)
			h.wantSent()
		})
	}
}

func TestRejectedSavedPasswordIsForgotten(t *testing.T) {
	h := newHome(t)
	h.mustLogin()
	h.b.accepts = "changed"
	_, err := h.run("clients")
	if !errors.Is(err, router.ErrBadPassword) {
		t.Errorf("got %v, want ErrBadPassword", err)
	}
	h.wantSent("good to http://192.168.1.1")
	_, err = h.run("clients")
	wantError(t, err, "no password")
	h.wantSent()

	// One given by hand says nothing about the saved one.
	h.b.accepts = "good"
	h.mustLogin()
	if _, err := h.run("clients", "--password-file", passwordFile(t, "wrong")); !errors.Is(err, router.ErrBadPassword) {
		t.Errorf("got %v, want ErrBadPassword", err)
	}
	if _, err := h.run("clients"); err != nil {
		t.Error(err)
	}
}

func TestNoKeyring(t *testing.T) {
	h := newHome(t)
	keyring.MockInitWithError(errors.New("no keyring here"))
	wantError(t, h.login("good"), "no keyring here")
	b, err := os.ReadFile(h.path)
	if err != nil || strings.Contains(string(b), "good") {
		t.Errorf("config is %s, %v", b, err)
	}
	out, err := h.run("clients")
	wantError(t, err, "no password")
	if !strings.Contains(out, "warning: could not use the system keyring: no keyring here") {
		t.Errorf("got %q", out)
	}
	if out, err := h.run("clients", "--password-file", passwordFile(t, "good")); err != nil || strings.Contains(out, "warning") {
		t.Errorf("got %q, %v", out, err)
	}
	_, err = h.run("logout")
	wantError(t, err, "no keyring here")
}

func TestBadConfig(t *testing.T) {
	for name, tc := range map[string]struct{ config, fail string }{
		"password":            {`{"routers": {"default": {"address": "10.0.0.1", "password": "hunter2"}}}`, `unknown field "password"`},
		"password in address": {`{"routers": {"default": {"address": "http://admin:hunter2@10.0.0.1"}}}`, "must not have a user"},
		"no address":          {`{"routers": {"default": {}}}`, "not valid"},
		"bad scheme":          {`{"routers": {"default": {"address": "file:///etc"}}}`, "not valid"},
		"bad name":            {`{"routers": {"Attic": {"address": "10.0.0.1"}}}`, "invalid router name"},
		"not JSON":            {`routers`, "config.json"},
	} {
		h := newHome(t)
		h.write(tc.config)
		_, err := h.run("clients")
		wantError(t, err, tc.fail)
		if err != nil && strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: password in error %v", name, err)
		}
		wantError(t, h.login("good"), tc.fail) // rather than overwriting the file
		// The file does not matter with an explicit address.
		if _, err := h.run("clients", "--host", "10.0.0.1", "--password-file", passwordFile(t, "good")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSaveKeepsSymlink(t *testing.T) {
	h := newHome(t)
	h.write("")
	dotfile := filepath.Join(t.TempDir(), "dotfile.json")
	if err := os.WriteFile(dotfile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(h.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfile, h.path); err != nil {
		t.Skip(err)
	}
	h.mustLogin()
	if b, err := os.ReadFile(dotfile); err != nil || !strings.Contains(string(b), "192.168.1.1") {
		t.Errorf("got %s, %v", b, err)
	}
}

func TestDetectIgnoresSavedDriver(t *testing.T) {
	h := newHome(t)
	h.mustLogin()
	h.a.model, h.b.model = "A1", ""
	if out, err := h.run("detect"); err != nil || !strings.Contains(out, "A1") {
		t.Errorf("got %q, %v", out, err)
	}
}
