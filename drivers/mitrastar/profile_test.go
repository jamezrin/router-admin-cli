package mitrastar

import (
	"errors"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// Each writer must ask for the profile by the name of its feature, and each
// name in a profile must be of a feature that writes.
func TestTestedNames(t *testing.T) {
	writable := func(p profile) (all, tested []string) {
		p.extensions = nil
		for _, x := range (device{}).extensions() {
			p.extensions = append(p.extensions, x.Name)
		}
		for _, s := range router.Features(newRouter(device{profile: p, firmware: "f"}, nil)) {
			if s.Access == router.AccessReadWrite || s.Access == router.AccessRun || s.Access == router.AccessUpload {
				all = append(all, s.Name)
				if !s.Untested {
					tested = append(tested, s.Name)
				}
			}
		}
		return all, tested
	}
	all, tested := writable(profile{})
	if len(tested) != 0 || len(all) == 0 {
		t.Errorf("without a profile, %v can be changed; want none of %v", tested, all)
	}
	for _, name := range all {
		if _, tested := writable(profile{tested: map[string][]string{"f": {name}}}); !slices.Equal(tested, []string{name}) {
			t.Errorf("%s in the profile enables %v", name, tested)
		}
	}
	for model, p := range profiles {
		for firmware, names := range p.tested {
			for _, name := range names {
				if !slices.Contains(all, name) {
					t.Errorf("%s %s: nothing called %q can be changed", model, firmware, name)
				}
			}
			if !slices.IsSorted(names) {
				t.Errorf("%s %s: %v is not sorted", model, firmware, names)
			}
		}
	}
}

// Writes are tested per firmware, and reads work on any.
func TestUnknownFirmwareIsUntested(t *testing.T) {
	for name, change := range map[string]func(*fakeRouter){
		"other firmware": func(f *fakeRouter) {
			f.replace = strings.NewReplacer("GL_g2.5_100XNT0b23", "GL_other")
		},
		"unreadable": func(f *fakeRouter) { f.replace = strings.NewReplacer(firmwareID, "renamed") },
		"other model": func(f *fakeRouter) {
			f.replace = strings.NewReplacer("GPT2742GX4X5v6", "GPT9999X")
		},
	} {
		f := newFakeRouter(t)
		change(f)
		r := open(t, f)
		if _, err := router.Editable(r.NAT.Forwards); !errors.Is(err, router.ErrUntested) {
			t.Errorf("%s: got %v, want ErrUntested", name, err)
		}
		if got := list(t, r.NAT.Forwards); len(got) != 2 {
			t.Errorf("%s: read %v", name, got)
		}
	}
	if ed, err := router.Editable(open(t, newFakeRouter(t)).NAT.Forwards); ed == nil || err != nil {
		t.Errorf("tested firmware: got %v", err)
	}
}

func TestMissingPartsFail(t *testing.T) {
	status := fixture(t, "statusview.cgi.html")
	r := saved(t, map[string]string{"statusview.cgi": strings.ReplaceAll(status, "MLG_Home_LAN4", "renamed")})
	if _, err := r.System.Status.Get(t.Context()); err == nil || !strings.Contains(err.Error(), "3 Ethernet ports") {
		t.Errorf("got %v for a page without a port", err)
	}
	more := fixture(t, "wlan_moreAP.cgi.html")
	r = saved(t, map[string]string{"wlan_moreAP.cgi": strings.ReplaceAll(more, "SSID_MoreAP_2", "renamed")})
	if _, err := r.WiFi.Networks.List(t.Context()); err == nil || !strings.Contains(err.Error(), "2 networks") {
		t.Errorf("got %v for a page without a network", err)
	}
}

func TestReopen(t *testing.T) {
	f := newFakeRouter(t)
	s := httptest.NewServer(f)
	defer s.Close()
	// Opened by name, and then "moved" to the address.
	r, err := Driver{}.Open(t.Context(), router.Endpoint{URL: strings.Replace(s.URL, "127.0.0.1", "localhost", 1)}, router.Credentials{Password: password})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Closer.(*client)
	f.session = 0
	if err := c.Reopen(t.Context(), netip.MustParseAddr("127.0.0.1")); err != nil {
		t.Fatal(err)
	}
	if c.base.String() != s.URL {
		t.Errorf("moved to %s, want %s", c.base, s.URL)
	}
	list(t, r.NAT.Forwards)

	f.password = "changed"
	before := f.attempts
	if err := c.Reopen(t.Context(), netip.Addr{}); !errors.Is(err, router.ErrBadPassword) || f.attempts != before+1 {
		t.Errorf("got %v after %d attempts, want ErrBadPassword after one", err, f.attempts-before)
	}
}

// Only a write that may have arrived is interrupted.
func TestInterruptedWrites(t *testing.T) {
	c, err := newClient(router.Endpoint{URL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.post(t.Context(), "/", nil); err == nil || errors.Is(err, router.ErrInterrupted) {
		t.Errorf("got %v for a refused connection", err)
	}
	if err := interrupted("POST", &router.CertificateError{}); errors.Is(err, router.ErrInterrupted) {
		t.Errorf("got %v for a refused certificate", err)
	}
	if err := interrupted("POST", errors.New("EOF")); !errors.Is(err, router.ErrInterrupted) {
		t.Errorf("got %v for a lost answer", err)
	}
}
