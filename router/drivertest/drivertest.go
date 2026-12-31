// Package drivertest checks that a driver keeps the promises that every driver
// makes, whatever its protocol. A driver's tests provide a Fake that imitates
// the router, and call Run, plus RunEditor, RunSetting or RunAction for each
// feature that changes something.
package drivertest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// Kind is what a request does to the router.
type Kind int

const (
	Write Kind = iota // the zero value, so that unknown requests are not taken for reads
	Read
	Login // an attempt to log in, not the pages that lead to it
	Logout
	Stage // prepares or confirms a write, without changing anything by itself
)

func (k Kind) String() string { return [...]string{"write", "read", "login", "logout", "stage"}[k] }

// Fake imitates a router over HTTP. Its functions are never called at the same
// time, so it needs no locks.
type Fake struct {
	http.Handler
	// Kind classifies a request. It must leave the body readable by Handler.
	Kind func(*http.Request) Kind
	// Expire ends the session for good.
	Expire func()
	// EndSession ends the session, but logging in again works, as after a
	// reboot. It may be nil if the driver has no router.Reopener.
	EndSession func()
	// IgnoreWrites makes the router accept writes without applying them. It may
	// be nil if the driver has no writes.
	IgnoreWrites func()
}

// Suite describes a driver to test.
type Suite struct {
	Driver router.Driver
	// New returns a router in its initial state, in which every feature of the
	// driver can be read.
	New         func(testing.TB) Fake
	Credentials router.Credentials
	// Identity is what the driver should detect.
	Identity router.Identity
	// Expired is the error of a feature when the session has ended.
	Expired error
}

// check is one promise. It takes a testing.TB so that it can be tested itself.
type check struct {
	name string
	run  func(testing.TB, Suite)
}

var checks = []check{
	{"detects without logging in", checkDetect},
	{"does not detect other routers", checkOtherRouters},
	{"tries a wrong password once", checkWrongPassword},
	{"reads only read", checkReads},
	{"unrecognised pages are errors", checkUnrecognisedPages},
	{"reports an expired session", checkExpired},
	{"close logs out", checkClose},
	{"logs in again", checkReopen},
	{"only talks to who it trusts", checkCertificate},
}

// Run checks the promises about sessions and reading.
func Run(t *testing.T, s Suite) {
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) { c.run(t, s) })
	}
}

func checkDetect(t testing.TB, s Suite) {
	srv := s.serve(t)
	id, err := s.Driver.Detect(t.Context(), srv.endpoint())
	if err != nil || id != s.Identity {
		t.Errorf("got %+v, %v, want %+v", id, err, s.Identity)
	}
	srv.wantOnly(t, Read)
}

func checkOtherRouters(t testing.TB, s Suite) {
	for name, h := range map[string]http.HandlerFunc{
		"other page": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<title>Another router</title>") },
		"redirect":   func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
		"forbidden":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
	} {
		srv := httptest.NewServer(h)
		_, err := s.Driver.Detect(t.Context(), router.Endpoint{URL: srv.URL})
		srv.Close()
		if !errors.Is(err, router.ErrNotDetected) {
			t.Errorf("%s: got %v, want ErrNotDetected", name, err)
		}
	}
}

func checkWrongPassword(t testing.TB, s Suite) {
	srv := s.serve(t)
	c := s.Credentials
	c.Password += "-wrong"
	if _, err := s.Driver.Open(t.Context(), srv.endpoint(), c); !errors.Is(err, router.ErrBadPassword) {
		t.Errorf("got %v, want ErrBadPassword", err)
	}
	if n := srv.count(Login); n != 1 {
		t.Errorf("tried to log in %d times, want 1", n)
	}
	srv.wantOnly(t, Read, Login)
}

func checkReads(t testing.TB, s Suite) {
	srv, r := s.open(t)
	for _, f := range features(t, r) {
		if err := f.read(t.Context()); err != nil {
			t.Errorf("%s: %v", f.name, err)
		}
	}
	srv.wantOnly(t, Read)
}

func checkUnrecognisedPages(t testing.TB, s Suite) {
	srv, r := s.open(t)
	for _, page := range []string{"", "<html></html>", "{}"} {
		srv.answer(Read, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, page) })
		for _, f := range features(t, r) {
			if err := f.read(t.Context()); err == nil {
				t.Errorf("%s: no error for the page %q", f.name, page)
			}
		}
	}
}

func checkExpired(t testing.TB, s Suite) {
	srv, r := s.open(t)
	srv.locked(srv.fake.Expire)
	for _, f := range features(t, r) {
		if err := f.read(t.Context()); err == nil || !errors.Is(err, s.Expired) {
			t.Errorf("%s: got %v, want %v", f.name, err, s.Expired)
		}
	}
	if err := r.Close(); err != nil {
		t.Errorf("closing an expired session: %v", err)
	}
}

func checkClose(t testing.TB, s Suite) {
	srv := s.serve(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := s.Driver.Open(ctx, srv.endpoint(), s.Credentials)
	if err != nil {
		t.Fatal(err)
	}
	if n := srv.count(Login); n != 1 {
		t.Errorf("logged in %d times, want 1", n)
	}
	cancel() // as when the user interrupts a command
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if seen := srv.requests(); seen[len(seen)-1] != Logout {
		t.Errorf("sent %v, want a logout at the end", seen)
	}
}

// checkReopen applies to drivers with changes that end the session.
func checkReopen(t testing.TB, s Suite) {
	srv, r := s.open(t)
	all := features(t, r)
	i := slices.IndexFunc(all, func(f feature) bool { return f.reopener != nil })
	if i < 0 {
		return
	}
	if srv.fake.EndSession == nil {
		t.Fatal("the driver can log in again, so Fake needs EndSession")
	}
	srv.locked(srv.fake.EndSession)
	if err := all[i].reopener.Reopen(t.Context(), netip.Addr{}); err != nil {
		t.Fatal(err)
	}
	if n := srv.count(Login); n != 1 {
		t.Errorf("logged in %d times, want 1", n)
	}
	for _, f := range all {
		if err := f.read(t.Context()); err != nil {
			t.Errorf("%s: %v", f.name, err)
		}
	}
	srv.wantWrites(t, 0)
}

func checkCertificate(t testing.TB, s Suite) {
	srv := s.serveWith(t, func(h http.Handler) *httptest.Server {
		srv := httptest.NewUnstartedServer(h)
		srv.Config.ErrorLog = log.New(io.Discard, "", 0) // refused certificates are expected
		srv.StartTLS()
		return srv
	})
	cert := router.FingerprintOf(srv.Certificate())
	for name, trusted := range map[string]router.Fingerprint{"unknown": {}, "changed": {1}} {
		e := router.Endpoint{URL: srv.URL, Certificate: trusted}
		_, derr := s.Driver.Detect(t.Context(), e)
		_, oerr := s.Driver.Open(t.Context(), e, s.Credentials)
		for _, err := range []error{derr, oerr} {
			var ce *router.CertificateError
			if !errors.As(err, &ce) || ce.Got != cert || ce.Want != trusted {
				t.Errorf("%s: got %v, want a CertificateError", name, err)
			}
		}
	}
	if seen := srv.requests(); len(seen) != 0 {
		t.Errorf("sent %v to a router that is not trusted", seen)
	}
	e := router.Endpoint{URL: srv.URL, Certificate: cert}
	if _, err := s.Driver.Detect(t.Context(), e); err != nil {
		t.Error(err)
	}
	r, err := s.Driver.Open(t.Context(), e, s.Credentials)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Error(err)
	}
}

// feature is something a router can read.
type feature struct {
	name     string
	read     func(context.Context) error
	reopener router.Reopener // nil if it cannot log in again
}

// features finds the readers and listers of r and its extensions, so that a new
// feature cannot be forgotten.
func features(t testing.TB, r *router.Router) []feature {
	t.Helper()
	var out []feature
	var walk func(name string, v reflect.Value)
	walk = func(name string, v reflect.Value) {
		switch {
		case v.Kind() == reflect.Struct:
			for f, field := range v.Fields() {
				if f.IsExported() {
					walk(name+"."+f.Name, field)
				}
			}
		case v.Kind() == reflect.Interface && !v.IsNil():
			// Look at the interface, as the value in it may have other methods.
			for _, method := range []string{"Get", "List"} {
				if _, ok := v.Type().MethodByName(method); ok {
					read := v.MethodByName(method)
					reopener, _ := v.Interface().(router.Reopener)
					out = append(out, feature{name[1:], func(ctx context.Context) error {
						err, _ := read.Call([]reflect.Value{reflect.ValueOf(ctx)})[1].Interface().(error)
						return err
					}, reopener})
				}
			}
		}
	}
	walk("", reflect.ValueOf(r).Elem())
	for _, x := range r.Extensions {
		if x.Shape != router.ShapeAction {
			reopener, _ := x.Unwrap().(router.Reopener)
			out = append(out, feature{"extra " + x.Name, func(ctx context.Context) error {
				_, err := x.Read(ctx)
				return err
			}, reopener})
		}
	}
	if len(out) == 0 {
		t.Fatal("the router has no features")
	}
	return out
}

// server runs a Fake and records the requests it gets.
type server struct {
	*httptest.Server
	fake Fake

	mu      sync.Mutex
	seen    []Kind
	answers map[Kind]http.HandlerFunc // used instead of the fake
}

func (s Suite) serve(t testing.TB) *server { return s.serveWith(t, httptest.NewServer) }

func (s Suite) serveWith(t testing.TB, start func(http.Handler) *httptest.Server) *server {
	srv := &server{fake: s.New(t), answers: map[Kind]http.HandlerFunc{}}
	srv.Server = start(srv)
	t.Cleanup(srv.Close)
	return srv
}

func (s *server) endpoint() router.Endpoint { return router.Endpoint{URL: s.URL} }

// open logs in to a new server and forgets the requests that took.
func (s Suite) open(t testing.TB) (*server, *router.Router) {
	t.Helper()
	srv := s.serve(t)
	r, err := s.Driver.Open(t.Context(), srv.endpoint(), s.Credentials)
	if err != nil {
		t.Fatal(err)
	}
	srv.locked(func() { srv.seen = nil })
	return srv, r
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.fake.Kind(r)
	s.seen = append(s.seen, k)
	if h := s.answers[k]; h != nil {
		h(w, r)
		return
	}
	s.fake.ServeHTTP(w, r)
}

func (s *server) locked(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *server) answer(k Kind, h http.HandlerFunc) { s.locked(func() { s.answers[k] = h }) }

func (s *server) requests() (seen []Kind) {
	s.locked(func() { seen = slices.Clone(s.seen) })
	return seen
}

func (s *server) count(k Kind) int {
	n := 0
	for _, seen := range s.requests() {
		if seen == k {
			n++
		}
	}
	return n
}

// wantOnly reports requests of other kinds, or no requests at all.
func (s *server) wantOnly(t testing.TB, kinds ...Kind) {
	t.Helper()
	seen := s.requests()
	if len(seen) == 0 || slices.ContainsFunc(seen, func(k Kind) bool { return !slices.Contains(kinds, k) }) {
		t.Errorf("sent %v, want only %v", seen, kinds)
	}
}

// wantWrites reports a number of writes other than n. Stages do not count.
func (s *server) wantWrites(t testing.TB, n int) {
	t.Helper()
	if got := s.count(Write); got != n {
		t.Errorf("wrote %d times, want %d", got, n)
	}
}
