package cli

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/jamezrin/router-admin-cli/router"
)

// tlsDriver sends its password over a real connection.
type tlsDriver struct{ fakeDriver }

func (d *tlsDriver) post(ctx context.Context, e router.Endpoint, body string) error {
	tr, err := e.Transport()
	if err != nil {
		return err
	}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "POST", e.URL, strings.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (d *tlsDriver) Detect(ctx context.Context, e router.Endpoint) (router.Identity, error) {
	if err := d.post(ctx, e, "hello"); err != nil {
		return router.Identity{}, err
	}
	return d.fakeDriver.Detect(ctx, e)
}

func (d *tlsDriver) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	if err := d.post(ctx, e, c.Password); err != nil {
		return nil, err
	}
	return d.fakeDriver.Open(ctx, e, c)
}

// tlsHome is a fresh config and keyring, and a router with its own certificate.
type tlsHome struct {
	*home
	url, cert string
	got       []string // by the router
}

func newTLSHome(t *testing.T) *tlsHome {
	h := &tlsHome{home: newHome(t)}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.got = append(h.got, string(b))
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0) // refused certificates are expected
	s.StartTLS()
	t.Cleanup(s.Close)
	h.url, h.cert = s.URL, router.FingerprintOf(s.Certificate()).String()
	return h
}

// run answers the question about the certificate, or has no terminal if answer
// is empty. It returns the output and what the router got.
func (h *tlsHome) run(answer string, args ...string) (out, got string, err error) {
	h.t.Helper()
	old := interactive
	interactive = func() bool { return answer != "" }
	defer func() { interactive = old }()
	h.got = nil
	cmd := New([]router.Driver{&tlsDriver{}})
	var b bytes.Buffer
	cmd.SetIn(strings.NewReader(answer + "\n"))
	cmd.SetOut(&b)
	cmd.SetErr(&b)
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(h.t.Context())
	return b.String(), strings.Join(h.got, " "), err
}

func (h *tlsHome) config() string {
	b, err := os.ReadFile(h.path)
	if err != nil && !os.IsNotExist(err) {
		h.t.Fatal(err)
	}
	return string(b)
}

func TestLoginAsksToTrust(t *testing.T) {
	h := newTLSHome(t)
	file := passwordFile(t, "good")
	login := []string{"login", "--password-file", file, "--host", h.url}

	out, got, err := h.run("n", login...)
	wantError(t, err, "not trusted")
	if !strings.Contains(out, h.cert) || got != "" || h.config() != "" {
		t.Errorf("refused: showed %q, sent %q, saved %q", out, got, h.config())
	}
	if _, got, err = h.run("y", login...); err != nil || got != "hello good" {
		t.Fatalf("sent %q, %v", got, err)
	}
	if !strings.Contains(h.config(), `"certificate": "`+h.cert+`"`) {
		t.Errorf("saved %s", h.config())
	}
	if _, got, err = h.run("", "clients"); err != nil || got != "hello good" {
		t.Errorf("sent %q, %v", got, err)
	}
}

func TestLoginWithoutTerminal(t *testing.T) {
	h := newTLSHome(t)
	login := []string{"login", "--password-file", passwordFile(t, "good"), "--host", h.url}
	other := strings.Repeat("ab", 32)
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no fingerprint": {login, "give it with --fingerprint"},
		"another":        {append(login, "--fingerprint", other), "another certificate"},
		"not one":        {append(login, "--fingerprint", "abc"), "64 hexadecimal digits"},
		"without TLS":    {[]string{"login", "--host", "192.0.2.1", "--fingerprint", other}, "https://"},
		"no profile":     {[]string{"clients", "--host", h.url}, "login --router <name> --host " + h.url},
		"detect":         {[]string{"detect", "--host", h.url}, "login --router <name> --host " + h.url},
	} {
		_, got, err := h.run("", c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) || got != "" || h.config() != "" {
			t.Errorf("%s: sent %q, saved %q, got %v, want %q", name, got, h.config(), err, c.want)
		}
	}
	plain := strings.ToLower(strings.ReplaceAll(h.cert, ":", ""))
	if _, got, err := h.run("", append(login, "--fingerprint", plain)...); err != nil || got != "hello good" {
		t.Errorf("sent %q, %v", got, err)
	}
}

func TestChangedCertificate(t *testing.T) {
	h := newTLSHome(t)
	old := strings.TrimSuffix(strings.Repeat("AB:", 32), ":")
	h.write(`{"routers": {"default": {"address": "` + h.url + `", "driver": "fake", "certificate": "` + old + `"}}}`)
	_ = keyring.Set(keyringService, defaultProfile, `{"address": "`+h.url+`", "driver": "fake", "model": "F1", "password": "good"}`)

	for _, command := range []string{"clients", "detect"} {
		_, got, err := h.run("y", command) // nor does a terminal help
		wantError(t, err, "not "+old)
		wantError(t, err, "router-admin login --router default")
		if got != "" {
			t.Errorf("%s sent %q", command, got)
		}
	}
	out, got, err := h.run("n", "login", "--password-file", passwordFile(t, "good"))
	wantError(t, err, "not trusted")
	if got != "" || !strings.Contains(out, "Warning") || !strings.Contains(out, old) || !strings.Contains(out, h.cert) {
		t.Errorf("sent %q, showed %q", got, out)
	}
	if _, _, err := h.run("y", "login", "--password-file", passwordFile(t, "good")); err != nil {
		t.Fatal(err)
	}
	if _, got, err := h.run("", "clients"); err != nil || got != "hello good" {
		t.Errorf("sent %q, %v", got, err)
	}
}
