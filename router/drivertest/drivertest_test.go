package drivertest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"slices"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// toy is a driver for a minimal router, which stores its leases as JSON. A bug
// makes it break one promise.
type toy struct{ bug string }

var (
	errToyExpired = errors.New("session expired")
	toyIdentity   = router.Identity{Driver: "toy", Model: "Toy"}
	first         = router.StaticLease{ID: "1", MAC: "02:00:00:00:00:01"}
	second        = router.StaticLease{ID: "2", MAC: "02:00:00:00:00:02"}
	invalid       = router.StaticLease{ID: "3"}
)

func (toy) Name() string { return "toy" }

func (d toy) Detect(ctx context.Context, baseURL string) (router.Identity, error) {
	c := toySession{d.bug, baseURL}
	if d.bug == "logs in to detect" {
		c.send(ctx, "POST", "/login", nil)
	}
	if b, err := c.send(ctx, "GET", "/", nil); d.bug != "detects anything" && (err != nil || string(b) != "Toy") {
		return router.Identity{}, router.ErrNotDetected
	}
	return toyIdentity, nil
}

func (d toy) Open(ctx context.Context, baseURL string, cr router.Credentials) (*router.Router, error) {
	c := toySession{d.bug, baseURL}
	_, err := c.send(ctx, "POST", "/login", []byte(cr.Password))
	if err != nil && d.bug == "retries the password" {
		_, err = c.send(ctx, "POST", "/login", []byte(cr.Password))
	}
	if err != nil {
		return nil, router.ErrBadPassword
	}
	return &router.Router{Network: router.Network{Leases: c}, Closer: c}, nil
}

type toySession struct{ bug, url string }

func (c toySession) send(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.url+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errToyExpired
	}
	return io.ReadAll(resp.Body)
}

func (c toySession) Close() error {
	if c.bug == "stays logged in" {
		return nil
	}
	if _, err := c.send(context.Background(), "POST", "/logout", nil); !errors.Is(err, errToyExpired) {
		return err
	}
	return nil
}

func (c toySession) List(ctx context.Context) ([]router.StaticLease, error) {
	if c.bug == "writes on read" {
		c.send(ctx, "POST", "/leases", []byte("[]"))
	}
	b, err := c.send(ctx, "GET", "/leases", nil)
	if err != nil {
		if c.bug == "hides expiry" {
			err = errors.New("oops")
		}
		return nil, err
	}
	var l []router.StaticLease
	if err := json.Unmarshal(b, &l); err != nil && c.bug != "accepts any page" {
		return nil, err
	}
	return l, nil
}

func (c toySession) Check(ctx context.Context, e router.Edit[router.StaticLease]) error {
	if e.After != nil && e.After.MAC == "" && c.bug != "accepts invalid edits" {
		return errors.New("no MAC address")
	}
	l, err := c.List(ctx)
	if err == nil && e.Before != nil && !slices.Contains(l, *e.Before) && c.bug != "ignores staleness" {
		return router.ErrStale
	}
	return err
}

func (c toySession) Apply(ctx context.Context, e router.Edit[router.StaticLease]) error {
	if c.bug != "applies stale edits" {
		if err := c.Check(ctx, e); err != nil {
			return err
		}
	}
	l, err := c.List(ctx)
	if err != nil {
		return err
	}
	if e.Before != nil {
		l = slices.DeleteFunc(l, func(x router.StaticLease) bool { return x == *e.Before })
	}
	if e.After != nil {
		l = append(l, *e.After)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = c.send(ctx, "POST", "/leases", b)
	switch {
	case c.bug == "writes twice", err != nil && c.bug == "retries writes":
		_, err = c.send(ctx, "POST", "/leases", b)
	case c.bug == "hides failed writes":
		return nil
	}
	return err
}

func newToyRouter(testing.TB) Fake {
	leases, _ := json.Marshal([]router.StaticLease{first})
	expired, ignore := false, false
	return Fake{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			switch {
			case r.URL.Path == "/":
				fmt.Fprint(w, "Toy")
			case expired, r.URL.Path == "/login" && string(body) != "s3cret":
				w.WriteHeader(http.StatusUnauthorized)
			case r.URL.Path == "/leases" && r.Method == "GET":
				w.Write(leases)
			case r.URL.Path == "/leases" && !ignore:
				leases = body
			}
		}),
		Kind: func(r *http.Request) Kind {
			switch {
			case r.Method == "GET":
				return Read
			case r.URL.Path == "/login":
				return Login
			case r.URL.Path == "/logout":
				return Logout
			}
			return Write
		},
		Expire:       func() { expired = true },
		IgnoreWrites: func() { ignore = true },
	}
}

func toySuite(bug string) Suite {
	return Suite{
		Driver:      toy{bug},
		New:         newToyRouter,
		Credentials: router.Credentials{Password: "s3cret"},
		Identity:    toyIdentity,
		Expired:     errToyExpired,
	}
}

func toyLeases(r *router.Router) router.Lister[router.StaticLease] { return r.Network.Leases }

func TestGoodDriverPasses(t *testing.T) {
	Run(t, toySuite(""))
	RunEditor(t, toySuite(""), toyLeases, Edits[router.StaticLease]{
		Valid:   map[string]router.Edit[router.StaticLease]{"add": {After: &second}, "remove": {Before: &first}},
		Stale:   router.Edit[router.StaticLease]{Before: &second},
		Refused: map[string]Refusal[router.StaticLease]{"no mac": {Edit: router.Edit[router.StaticLease]{After: &invalid}, Want: "no MAC"}},
	})
}

func TestBugsAreCaught(t *testing.T) {
	leases := editorOf(toyLeases)
	add := router.Edit[router.StaticLease]{After: &second}
	save := func(t testing.TB, s Suite) { checkSave(t, s, leases, add) }
	failedWrite := func(t testing.TB, s Suite) { checkFailedWrite(t, s, leases, add) }
	stale := func(t testing.TB, s Suite) {
		checkStale(t, s, leases, router.Edit[router.StaticLease]{Before: &second})
	}
	refused := func(t testing.TB, s Suite) {
		checkRefused(t, s, leases, Refusal[router.StaticLease]{Edit: router.Edit[router.StaticLease]{After: &invalid}, Want: "no MAC"})
	}
	for bug, check := range map[string]func(testing.TB, Suite){
		"logs in to detect":     checkDetect,
		"detects anything":      checkOtherRouters,
		"retries the password":  checkWrongPassword,
		"writes on read":        checkReads,
		"accepts any page":      checkUnrecognisedPages,
		"hides expiry":          checkExpired,
		"stays logged in":       checkClose,
		"writes twice":          save,
		"retries writes":        failedWrite,
		"hides failed writes":   failedWrite,
		"ignores staleness":     stale,
		"applies stale edits":   stale,
		"accepts invalid edits": refused,
	} {
		t.Run(bug, func(t *testing.T) {
			if !fails(t, check, toySuite(bug)) {
				t.Error("the check did not notice")
			}
		})
	}
}

// recorder notes failures instead of reporting them.
type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Errorf(string, ...any) { r.failed = true }
func (r *recorder) Error(...any)          { r.failed = true }
func (r *recorder) Fatal(...any)          { r.failed = true; runtime.Goexit() }

func fails(t *testing.T, check func(testing.TB, Suite), s Suite) bool {
	r := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		check(r, s)
	}()
	<-done
	return r.failed
}
