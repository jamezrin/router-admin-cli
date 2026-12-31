package mitrastar

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	loginPath     = "/"
	logoutPath    = "/cgi-bin/Logout.cgi"
	sessionCookie = "COOKIE_SESSION_KEY"
	maxPageSize   = 4 << 20
)

var (
	sidRe = regexp.MustCompile(`var sid = '([^']+)'`)

	errStatus  = errors.New("unexpected answer from the router")
	errExpired = errors.New("the router ended the session; is someone else logged in?")
)

// client speaks the router's HTTP protocol.
type client struct {
	base     *url.URL
	http     *http.Client
	password router.Secret // to log in again
}

func newClient(e router.Endpoint) (*client, error) {
	u, err := url.Parse(e.URL)
	if err != nil {
		return nil, err
	}
	t, err := newTransport(e)
	if err != nil {
		return nil, err
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &client{
		base: u,
		http: &http.Client{
			Transport: t,
			Jar:       jar,
			Timeout:   20 * time.Second,
			// A redirect means the session is gone, so report it instead.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *client) do(ctx context.Context, method, path string, form url.Values) (string, error) {
	var (
		body        io.Reader
		contentType string
	)
	if form != nil {
		body, contentType = strings.NewReader(form.Encode()), "application/x-www-form-urlencoded"
	}
	return c.doBody(ctx, method, path, contentType, body)
}

// doBody is do for any type of body.
func (c *client) doBody(ctx context.Context, method, path, contentType string, body io.Reader) (string, error) {
	resp, err := c.send(ctx, method, path, contentType, body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPageSize))
	if err != nil {
		return "", interrupted(method, fmt.Errorf("%s: %w", path, err))
	}
	return toUTF8(b), nil
}

// send returns a successful response, whose body the caller must close.
func (c *client) send(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	ref, err := url.Parse(path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base.ResolveReference(ref).String(), body)
	if err != nil {
		return nil, err
	}
	// The router answers 403 to requests without a local referer.
	req.Header.Set("Referer", c.base.ResolveReference(&url.URL{Path: "/"}).String())
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, interrupted(method, err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, errExpired
	}
	return nil, fmt.Errorf("%w: %s: %s", errStatus, path, resp.Status)
}

// interrupted marks an error after which the router may have applied a write,
// which is any except failing to connect, or not trusting who answers.
func interrupted(method string, err error) error {
	var op *net.OpError
	var cert *router.CertificateError
	if method == http.MethodGet || (errors.As(err, &op) && op.Op == "dial") || errors.As(err, &cert) {
		return err
	}
	return fmt.Errorf("%w: %w", router.ErrInterrupted, err)
}

func (c *client) get(ctx context.Context, path string) (string, error) {
	return c.do(ctx, http.MethodGet, path, nil)
}

func (c *client) post(ctx context.Context, path string, form url.Values) error {
	_, err := c.do(ctx, http.MethodPost, path, form)
	return err
}

// login never retries, so a wrong password costs exactly one attempt. It
// returns the login page, which identifies the model.
func (c *client) login(ctx context.Context, password string) (string, error) {
	c.password = router.NewSecret(password)
	loginPage, err := c.get(ctx, loginPath)
	if err != nil {
		return "", err
	}
	m := sidRe.FindStringSubmatch(loginPage)
	if m == nil {
		return "", errors.New("login page has no session id; the firmware may have changed")
	}
	sum := md5.Sum([]byte(password + ":" + m[1])) // the scheme the router uses
	page, err := c.do(ctx, http.MethodPost, loginPath, url.Values{
		"sessionKey":     {""},
		"submitValue":    {"1"},
		"fake_syspasswd": {""},
		"syspasswd_1":    {""},
		"syspasswd":      {hex.EncodeToString(sum[:])},
		"leaveBlur":      {"0"},
		"Submit":         {"Entrar"},
	})
	if err != nil {
		return "", err
	}
	if strings.Contains(page, "logIn_mhs_pw_error.cgi") {
		return "", router.ErrBadPassword
	}
	for _, ck := range c.http.Jar.Cookies(c.base) {
		if ck.Name == sessionCookie && ck.Value != "" {
			return loginPage, nil
		}
	}
	return "", errors.New("the router did not start a session; is someone else logged in?")
}

// Reopen logs in again, at addr if it is valid. Every feature shares the
// client, so they all work again.
func (c *client) Reopen(ctx context.Context, addr netip.Addr) error {
	if addr.IsValid() {
		moved := *c.base
		moved.Host = addr.String()
		if addr.Is6() {
			moved.Host = "[" + moved.Host + "]"
		}
		if port := c.base.Port(); port != "" {
			moved.Host += ":" + port
		}
		c.base = &moved
	} else {
		// The router allows few sessions, and the last one may still be open.
		_ = c.logout(ctx)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	c.http.Jar = jar
	password, _ := c.password.Reveal()
	_, err = c.login(ctx, password)
	return err
}

// Close logs out. It has its own deadline so that it still runs when the
// command's context was cancelled, instead of leaving the session open.
func (c *client) Close() error { return c.logout(context.Background()) }

func (c *client) logout(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := c.get(ctx, logoutPath)
	if errors.Is(err, errExpired) {
		return nil
	}
	return err
}

// toUTF8 decodes pages that are not valid UTF-8 as Latin-1, which some pages
// declare.
func toUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}
