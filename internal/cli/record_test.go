package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

type fakePages struct {
	names []string
	read  func(name string) (string, error)
}

func (p fakePages) Names() []string { return p.names }

func (p fakePages) Read(_ context.Context, name string) (string, error) { return p.read(name) }

// recordDriver is a fakeDriver that also has pages.
type recordDriver struct {
	fakeDriver
	pages router.Pages
}

func (d *recordDriver) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	r, err := d.fakeDriver.Open(ctx, e, c)
	if d.pages != nil {
		r.Pages = d.pages
	}
	return r, err
}

func record(t *testing.T, d *recordDriver, dir string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(file, []byte("status internet"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	cmd := New([]router.Driver{d})
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"record", dir, "--password-file", file}, args...))
	err = cmd.ExecuteContext(t.Context())
	return out.String(), errOut.String(), err
}

func testPages() fakePages {
	return fakePages{[]string{"a.cgi", "b.cgi?x=1&y=2,3", "c.cgi"}, func(name string) (string, error) {
		if name == "c.cgi" {
			return "", errors.New("403 Forbidden")
		}
		return "<td>Zorbanek</td><td>a4:3e:51:9c:0b:d7</td><p>status internet</p>", nil
	}}
}

func TestRecord(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "pages")
	d := &recordDriver{pages: testPages()}
	out, notes, err := record(t, d, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.cgi.html", "b.cgi_x=1_y=2,3.html"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if want := "<td>sample2</td><td>02:00:00:00:00:01</td><p>sample1</p>"; string(b) != want {
			t.Errorf("%s: got %s, want %s", name, b, want)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("%d files", len(entries))
	}
	for _, want := range []string{"Pages saved", "Replaced MAC addresses", "Replaced passwords and keys", "Failed c.cgi", "403 Forbidden"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing from:\n%s", want, out)
		}
	}
	if !strings.Contains(notes, "Review the files") {
		t.Errorf("no warning in %q", notes)
	}
	if strings.Contains(out+notes, "Zorbanek") || strings.Contains(out+notes, "a4:3e") {
		t.Errorf("values printed:\n%s%s", out, notes)
	}
	if d.closed != 1 {
		t.Errorf("closed %d times", d.closed)
	}
}

func TestRecordJSON(t *testing.T) {
	out, _, err := record(t, &recordDriver{pages: testPages()}, t.TempDir(), "--json")
	var got recording
	if err != nil || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got.Saved != 2 || len(got.Failed) != 1 || len(got.Replaced) != 3 {
		t.Errorf("got %+v", got)
	}
}

func TestRecordRefusesUsedDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mine"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := &recordDriver{pages: testPages()}
	if _, _, err := record(t, d, dir); err == nil || d.password != "" {
		t.Errorf("got %v, logged in: %v", err, d.password != "")
	}
}

func TestRecordFailures(t *testing.T) {
	if _, _, err := record(t, &recordDriver{}, t.TempDir()); !errors.Is(err, router.ErrUnsupported) {
		t.Errorf("got %v, want ErrUnsupported", err)
	}
	none := fakePages{[]string{"a.cgi"}, func(string) (string, error) { return "", errors.New("boom") }}
	if out, _, err := record(t, &recordDriver{pages: none}, t.TempDir()); err == nil || !strings.Contains(out, "boom") {
		t.Errorf("got %v, %s", err, out)
	}
	dir := t.TempDir()
	if _, _, err := record(t, &recordDriver{pages: testPages()}, dir, "--timeout", "1ns"); err == nil {
		t.Error("no error after the timeout")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("files written after the timeout")
	}
}
