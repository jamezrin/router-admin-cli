package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

type fakeDriver struct {
	password string
	closed   int
	rules    []router.PortForward // nil makes port forwards unsupported
	saved    []router.Edit[router.PortForward]
	leases   *fakeLeases // nil makes leases read-only
	extra    []router.Extension
	// extend adds features to the router. Optional.
	extend   func(*router.Router)
	security router.Security
	wifi     router.WiFi
}

func (d *fakeDriver) List(context.Context) ([]router.PortForward, error) { return d.rules, nil }

func (d *fakeDriver) Check(context.Context, router.Edit[router.PortForward]) error { return nil }

func (d *fakeDriver) Apply(_ context.Context, e router.Edit[router.PortForward]) error {
	d.saved = append(d.saved, e)
	var out []router.PortForward
	for _, r := range d.rules {
		if e.Before == nil || r != *e.Before {
			out = append(out, r)
		}
	}
	if e.After != nil {
		out = append(out, *e.After)
	}
	d.rules = out
	return nil
}

func (*fakeDriver) Name() string { return "fake" }

func (*fakeDriver) Detect(context.Context, router.Endpoint) (router.Identity, error) {
	return router.Identity{Driver: "fake", Model: "F1"}, nil
}

func (d *fakeDriver) Open(_ context.Context, _ router.Endpoint, c router.Credentials) (*router.Router, error) {
	d.password = c.Password
	r := &router.Router{
		Network: router.Network{
			Clients: router.ListerFunc[router.Client](func(context.Context) ([]router.Client, error) {
				return []router.Client{{Name: "evil\x1b[31m", MAC: "02:00:00:00:00:01"}}, nil
			}),
			Leases: router.ListerFunc[router.StaticLease](func(context.Context) ([]router.StaticLease, error) { return nil, nil }),
			WAN:    router.ListerFunc[router.WAN](func(context.Context) ([]router.WAN, error) { return nil, errors.New("boom") }),
		},
		Extensions: d.extra,
		Closer:     d,
		Security:   d.security,
		WiFi:       d.wifi,
	}
	if d.rules != nil {
		r.NAT.Forwards = d
	}
	if d.leases != nil {
		r.Network.Leases, r.Network.StaticDHCP = d.leases, &d.leases.on
	}
	if d.extend != nil {
		d.extend(r)
	}
	return r, nil
}

func (d *fakeDriver) Close() error { d.closed++; return nil }

func run(t *testing.T, args ...string) (string, *fakeDriver, error) {
	t.Helper()
	d := &fakeDriver{}
	out, err := runOn(t, d, args...)
	return out, d, err
}

func runOn(t *testing.T, d router.Driver, args ...string) (string, error) {
	t.Helper()
	return runWith(t, d, args...)
}

func runWith(t *testing.T, d router.Driver, args ...string) (string, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(file, []byte("from file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := New([]router.Driver{d})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append(args, "--password-file", file))
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func TestTable(t *testing.T) {
	out, d, err := run(t, "clients")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("escape code reached the terminal: %q", out)
	}
	if want := "NAME      IP  MAC\nevil[31m  -   02:00:00:00:00:01\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if d.password != "from file" || d.closed != 1 {
		t.Errorf("password %q, closed %d times", d.password, d.closed)
	}
}

func TestEmptyListIsJSONArray(t *testing.T) {
	out, _, err := run(t, "leases", "--json")
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestUnsupportedFeature(t *testing.T) {
	_, d, err := run(t, "ports")
	if !errors.Is(err, router.ErrUnsupported) {
		t.Errorf("got %v, want ErrUnsupported", err)
	}
	if d.closed != 1 {
		t.Error("session left open")
	}
}

func TestFailedReadStillLogsOut(t *testing.T) {
	if _, d, err := run(t, "wan"); err == nil || d.closed != 1 {
		t.Errorf("err %v, closed %d times", err, d.closed)
	}
}

func TestBytes(t *testing.T) {
	for n, want := range map[uint64]string{0: "0 B", 999: "999 B", 1500: "1.5 kB", 5_000_000_000: "5.0 GB", 3_200_000_000_000_000: "3200.0 TB"} {
		if got := formatBytes(n); got != want {
			t.Errorf("%d: got %s, want %s", n, got, want)
		}
	}
}

func withRules() *fakeDriver {
	return &fakeDriver{rules: []router.PortForward{
		{ID: "0", Name: "web", Protocol: router.TCP, Target: netip.MustParseAddr("192.168.1.50"), External: router.PortRange{From: 443, To: 443}, Internal: router.PortRange{From: 443, To: 443}, Enabled: true},
		{ID: "1", Name: "dup", Protocol: router.UDP},
		{ID: "2", Name: "dup", Protocol: router.UDP},
		{ID: "3", Name: "0", Protocol: router.UDP},
	}}
}

func TestPortAdd(t *testing.T) {
	d := withRules()
	out, err := runOn(t, d, "ports", "add", "--name", "game", "--protocol", "both", "--target", "192.168.1.9",
		"--external", "7000-7010", "--internal", "8000", "--disabled", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if want := "+ game: TCP+UDP 7000-7010 -> 192.168.1.9 port 8000-8010, disabled\n"; !strings.Contains(out, want) {
		t.Errorf("got %q, want %q", out, want)
	}
	if len(d.saved) != 1 || d.saved[0].Before != nil || d.saved[0].After.Enabled {
		t.Errorf("saved %+v", d.saved)
	}
}

func TestPortEditKeepsOtherFields(t *testing.T) {
	d := withRules()
	want := d.rules[0]
	want.External = router.PortRange{From: 8443, To: 8443}
	want.Internal = want.External // it mirrored the external port before
	if _, err := runOn(t, d, "ports", "edit", "web", "--external", "8443", "-y"); err != nil {
		t.Fatal(err)
	}
	if got := *d.saved[0].After; got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestPortCommandsThatMustNotWrite(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		fail string
	}{
		"dry run":         {[]string{"rm", "web", "--dry-run"}, ""},
		"no confirmation": {[]string{"rm", "web"}, "--yes"},
		"no change":       {[]string{"enable", "web", "--yes"}, ""},
		"unknown rule":    {[]string{"rm", "nope", "--yes"}, "no rule matches"},
		"repeated name":   {[]string{"rm", "dup", "--yes"}, "several rules"},
		"name is also id": {[]string{"rm", "0", "--yes"}, "several rules"},
		"bad port":        {[]string{"edit", "web", "--external", "70000", "--yes"}, "--external"},
		"reversed range":  {[]string{"edit", "web", "--external", "20-10", "--yes"}, "--external"},
		"no fields":       {[]string{"edit", "web", "--yes"}, "at least one"},
	} {
		d := withRules()
		_, err := runOn(t, d, append([]string{"ports"}, tc.args...)...)
		if (err == nil) != (tc.fail == "") || (err != nil && !strings.Contains(err.Error(), tc.fail)) {
			t.Errorf("%s: got error %v, want %q", name, err, tc.fail)
		}
		if len(d.saved) != 0 {
			t.Errorf("%s: wrote %+v", name, d.saved)
		}
	}
}

func TestConfirm(t *testing.T) {
	for answer, ok := range map[string]bool{"y\n": true, "YES\n": true, "n\n": false, "\n": false, "": false} {
		if err := confirm(t.Context(), io.Discard, strings.NewReader(answer), ""); (err == nil) != ok {
			t.Errorf("%q: got %v", answer, err)
		}
	}
	// Ctrl-C at the prompt.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	in, _ := io.Pipe()
	if err := confirm(ctx, io.Discard, in, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}
