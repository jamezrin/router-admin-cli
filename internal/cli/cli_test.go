package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

type fakeDriver struct {
	password string
	closed   int
}

func (*fakeDriver) Name() string { return "fake" }

func (*fakeDriver) Detect(context.Context, string) (router.Identity, error) {
	return router.Identity{Driver: "fake", Model: "F1"}, nil
}

func (d *fakeDriver) Open(_ context.Context, _ string, c router.Credentials) (*router.Router, error) {
	d.password = c.Password
	return &router.Router{
		Network: router.Network{
			Clients: router.ListerFunc[router.Client](func(context.Context) ([]router.Client, error) {
				return []router.Client{{Name: "evil\x1b[31m", MAC: "02:00:00:00:00:01"}}, nil
			}),
			Leases: router.ListerFunc[router.StaticLease](func(context.Context) ([]router.StaticLease, error) { return nil, nil }),
			WAN:    router.ListerFunc[router.WAN](func(context.Context) ([]router.WAN, error) { return nil, errors.New("boom") }),
		},
		Closer: d,
	}, nil
}

func (d *fakeDriver) Close() error { d.closed++; return nil }

func run(t *testing.T, args ...string) (string, *fakeDriver, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(file, []byte("from file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := &fakeDriver{}
	cmd := New([]router.Driver{d})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append(args, "--password-file", file))
	err := cmd.ExecuteContext(t.Context())
	return out.String(), d, err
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
