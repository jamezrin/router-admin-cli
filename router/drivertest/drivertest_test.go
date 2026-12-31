package drivertest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"testing"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

func TestMain(m *testing.M) {
	wait.Sleep = wait.NoSleep
	os.Exit(m.Run())
}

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

func (d toy) Detect(ctx context.Context, e router.Endpoint) (router.Identity, error) {
	c := toySession{d.bug, e}
	if d.bug == "logs in to detect" {
		c.send(ctx, "POST", "/login", nil)
	}
	if b, err := c.send(ctx, "GET", "/", nil); isCertificateError(err) {
		return router.Identity{}, err
	} else if d.bug != "detects anything" && (err != nil || string(b) != "Toy") {
		return router.Identity{}, router.ErrNotDetected
	}
	return toyIdentity, nil
}

func (d toy) Open(ctx context.Context, e router.Endpoint, cr router.Credentials) (*router.Router, error) {
	c := toySession{d.bug, e}
	_, err := c.send(ctx, "POST", "/login", []byte(cr.Password))
	if err != nil && d.bug == "retries the password" {
		_, err = c.send(ctx, "POST", "/login", []byte(cr.Password))
	}
	if isCertificateError(err) {
		return nil, err
	}
	if err != nil {
		return nil, router.ErrBadPassword
	}
	return &router.Router{
		Network: router.Network{Leases: c},
		Extensions: []router.Extension{
			router.ExtendEditor("accounts", "Ordered, with secrets that are not sent back", toyAccounts{c}),
			router.ExtendAction("restart", "Ends the session", toyRestart{c}),
		},
		Closer: c,
	}, nil
}

func isCertificateError(err error) bool {
	var ce *router.CertificateError
	return errors.As(err, &ce)
}

type toySession struct {
	bug string
	at  router.Endpoint
}

func (c toySession) send(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.at.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	tr, err := c.at.Transport()
	if err != nil {
		return nil, err
	}
	tr.DisableKeepAlives = true
	if c.bug == "trusts anyone" {
		tr.TLSClientConfig.VerifyConnection = nil
	}
	resp, err := tr.RoundTrip(req)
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
	if c.bug == "stages on read" {
		c.send(ctx, "POST", "/confirm", nil)
	}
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

// Reopen implements router.Reopener.
func (c toySession) Reopen(ctx context.Context, _ netip.Addr) error {
	if c.bug == "does not log in again" {
		return nil
	}
	_, err := c.send(ctx, "POST", "/login", []byte("s3cret"))
	return err
}

type account struct {
	User string        `json:"user"`
	Key  router.Secret `json:"-"`
}

func (a account) WithoutID() account { return a }

// toyAccounts is a list whose order matters. The router does not tell the keys.
type toyAccounts struct{ toySession }

func (toyAccounts) Ordered() {}

func (c toyAccounts) List(ctx context.Context) ([]account, error) {
	b, err := c.send(ctx, "GET", "/accounts", nil)
	if err != nil {
		return nil, err
	}
	var l []account
	err = json.Unmarshal(b, &l)
	for i := range l {
		l[i].Key = router.HiddenSecret()
	}
	return l, err
}

func (c toyAccounts) Check(ctx context.Context, e router.Edit[account]) error {
	l, err := c.List(ctx)
	if err == nil && e.Before != nil && !slices.Contains(l, *e.Before) {
		return router.ErrStale
	}
	return err
}

func (c toyAccounts) Apply(ctx context.Context, e router.Edit[account]) error {
	if err := c.Check(ctx, e); err != nil {
		return err
	}
	l, err := c.List(ctx)
	if err != nil {
		return err
	}
	at := len(l)
	if e.Before != nil {
		at = slices.Index(l, *e.Before)
		l = slices.Delete(l, at, at+1)
	}
	if e.At != nil {
		at = *e.At
	}
	if c.bug == "ignores the order" {
		at = len(l)
	}
	if e.After != nil {
		l = slices.Insert(l, at, *e.After)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = c.send(ctx, "POST", "/accounts", b)
	return err
}

func (toyAccounts) Impact(context.Context, router.Edit[account]) (router.Impact, error) {
	return router.Impact{Reverts: true}, nil
}

func (c toyAccounts) Confirm(ctx context.Context) error {
	_, err := c.send(ctx, "POST", "/confirm", nil)
	return err
}

type toyRestart struct{ toySession }

func (toyRestart) Impact(context.Context, restart) (router.Impact, error) {
	return router.Impact{Warning: "it restarts", Reconnect: &router.Reconnect{}}, nil
}

type restart struct {
	Seconds int `json:"seconds"`
}

func (c toyRestart) Check(_ context.Context, in restart) error {
	if in.Seconds < 0 && c.bug != "accepts invalid input" {
		return errors.New("seconds must be positive")
	}
	return nil
}

func (c toyRestart) Run(ctx context.Context, _ restart, _ func(router.None)) error {
	_, err := c.send(ctx, "POST", "/restart", nil)
	if err != nil && c.bug == "runs again" {
		_, err = c.send(ctx, "POST", "/restart", nil)
	}
	return err
}

func newToyRouter(testing.TB) Fake {
	leases, _ := json.Marshal([]router.StaticLease{first})
	expired, ended, ignore := false, false, false
	accounts := map[string]string{"/accounts": `[{"user":"ann"},{"user":"bob"}]`}
	return Fake{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			switch {
			case r.URL.Path == "/":
				fmt.Fprint(w, "Toy")
			case r.URL.Path == "/login" && string(body) == "s3cret" && !expired:
				ended = false
			case expired, ended, r.URL.Path == "/login" && string(body) != "s3cret":
				w.WriteHeader(http.StatusUnauthorized)
			case r.URL.Path == "/leases" && r.Method == "GET":
				w.Write(leases)
			case r.URL.Path == "/leases" && !ignore:
				leases = body
			case r.URL.Path == "/accounts" && r.Method == "GET":
				fmt.Fprint(w, accounts[r.URL.Path])
			case r.URL.Path == "/accounts" && !ignore:
				accounts[r.URL.Path] = string(body)
			case r.URL.Path == "/restart":
				ended = true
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
			case r.URL.Path == "/confirm":
				return Stage
			}
			return Write
		},
		Expire:       func() { expired = true },
		EndSession:   func() { ended = true },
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

var (
	toyAccountList = Extension[router.Lister[account]]("accounts")
	toyRestarts    = Extension[router.Action[restart, router.None]]("restart")
	ann            = account{User: "ann", Key: router.HiddenSecret()}
	bob            = account{User: "bob", Key: router.HiddenSecret()}
	renamed        = account{User: "anne", Key: router.HiddenSecret()}
	newKey         = account{User: "ann", Key: router.NewSecret("k")}
	carl           = account{User: "carl", Key: router.NewSecret("c")}
	firstPlace     = 0
)

func TestExtensions(t *testing.T) {
	RunEditor(t, toySuite(""), toyAccountList, Edits[account]{
		Valid: map[string]router.Edit[account]{
			"add":        {After: &carl},
			"add first":  {After: &carl, At: &firstPlace},
			"move":       {Before: &bob, After: &bob, At: &firstPlace},
			"rename":     {Before: &ann, After: &renamed},
			"change key": {Before: &ann, After: &newKey},
			"remove":     {Before: &ann},
		},
		Unconfirmed: []string{"change key"},
		Stale:       router.Edit[account]{Before: &carl},
	})
	RunAction(t, toySuite(""), toyRestarts, Inputs[restart]{
		Valid:   map[string]restart{"now": {}},
		Refused: map[string]RefusedInput[restart]{"past": {restart{-1}, "positive"}},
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
	rename := func(t testing.TB, s Suite) {
		checkSave(t, s, editorOf(toyAccountList), router.Edit[account]{Before: &ann, After: &renamed})
	}
	for bug, check := range map[string]func(testing.TB, Suite){
		"logs in to detect":     checkDetect,
		"detects anything":      checkOtherRouters,
		"retries the password":  checkWrongPassword,
		"writes on read":        checkReads,
		"stages on read":        checkReads,
		"accepts any page":      checkUnrecognisedPages,
		"hides expiry":          checkExpired,
		"stays logged in":       checkClose,
		"writes twice":          save,
		"retries writes":        failedWrite,
		"hides failed writes":   failedWrite,
		"ignores staleness":     stale,
		"applies stale edits":   stale,
		"accepts invalid edits": refused,
		"ignores the order":     rename,
		"does not log in again": checkReopen,
		"trusts anyone":         checkCertificate,
		"runs again":            func(t testing.TB, s Suite) { checkFailedRun(t, s, toyRestarts, restart{}) },
		"accepts invalid input": func(t testing.TB, s Suite) {
			checkRefusedInput(t, s, toyRestarts, RefusedInput[restart]{restart{-1}, "positive"})
		},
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
