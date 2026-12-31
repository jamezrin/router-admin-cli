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

// systemDriver is a router whose system features are fakes.
type systemDriver struct {
	*fakeDriver
	system router.System
}

func (d systemDriver) Open(ctx context.Context, e router.Endpoint, c router.Credentials) (*router.Router, error) {
	r, err := d.fakeDriver.Open(ctx, e, c)
	r.System = d.system
	return r, err
}

func runSystem(t *testing.T, s router.System, args ...string) (string, error) {
	t.Helper()
	t.Setenv(envPassword, "s3cret")
	var out bytes.Buffer
	cmd := New([]router.Driver{systemDriver{&fakeDriver{}, s}})
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func status(model, firmware string) router.Reader[router.Status] {
	return router.ReaderFunc[router.Status](func(context.Context) (router.Status, error) {
		return router.Status{Model: model, Firmware: firmware}, nil
	})
}

// okBackup is a backup that fakeBackup takes back.
type okBackup struct{ *fakeBackup }

func (okBackup) Download(_ context.Context, w io.Writer) error {
	_, err := io.WriteString(w, "ok backup")
	return err
}

func TestBackupAndRestore(t *testing.T) {
	b := okBackup{&fakeBackup{}}
	s := router.System{Status: status("M1", "1.0"), Backup: b, Restore: b}
	name := filepath.Join(t.TempDir(), "router.cfg")
	out, err := runSystem(t, s, "backup", "-o", name)
	if err != nil || strings.Contains(out, "ok backup") {
		t.Fatalf("got %q, %v", out, err)
	}
	if _, err := runSystem(t, s, "restore", name, "--yes"); err == nil {
		t.Error("restored without typing the word")
	}
	if _, err := runSystem(t, s, "restore", name); !errors.Is(err, errNoConfirmation) {
		t.Errorf("got %v without confirmation", err)
	}

	refuse := func(s router.System, want string) {
		t.Helper()
		if _, err := runSystem(t, s, "restore", name, "--confirm", "restore"); err == nil || !strings.Contains(err.Error(), want) || b.sent != "" {
			t.Errorf("sent %q and got %v, want %q", b.sent, err, want)
		}
	}
	refuse(router.System{Status: status("M2", "1.0"), Restore: b}, "backup is of a M1")
	refuse(router.System{Status: status("M1", "2.0"), Restore: b}, "backup is of a M1")

	if _, err := runSystem(t, s, "restore", name, "--confirm", "restore"); err != nil || b.sent != "ok backup" {
		t.Errorf("sent %q, %v", b.sent, err)
	}
	b.sent = ""
	os.WriteFile(name, []byte("ok but damaged"), 0o600)
	refuse(s, "not the one")
	os.Remove(name + ".json")
	refuse(s, "is missing")

	// The second file is not replaced either.
	other := filepath.Join(t.TempDir(), "other.cfg")
	os.WriteFile(other+".json", nil, 0o600)
	if _, err := runSystem(t, s, "backup", "-o", other); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("saved a backup without its second file")
	}
}

type fakeFactoryReset struct{ runs int }

func (*fakeFactoryReset) Check(context.Context, router.None) error { return nil }

func (*fakeFactoryReset) Impact(context.Context, router.None) (router.Impact, error) {
	return router.Impact{Lockout: true, Final: true}, nil
}

func (f *fakeFactoryReset) Run(context.Context, router.None, func(router.None)) error {
	f.runs++
	return nil
}

func TestFactoryReset(t *testing.T) {
	f := &fakeFactoryReset{}
	s := router.System{FactoryReset: f}
	for _, args := range [][]string{{}, {"--yes"}, {"--confirm", "yes"}, {"--dry-run"}} {
		if _, err := runSystem(t, s, append([]string{"factory-reset"}, args...)...); f.runs != 0 || (err == nil) != (len(args) > 0 && args[0] == "--dry-run") {
			t.Errorf("%v: ran %d times, %v", args, f.runs, err)
		}
	}
	if _, err := runSystem(t, s, "factory-reset", "--confirm", "factory-reset"); err != nil || f.runs != 1 {
		t.Errorf("ran %d times, %v", f.runs, err)
	}
}

func TestConfirmPhrase(t *testing.T) {
	for answer, ok := range map[string]bool{"restore\n": true, "y\n": false, "yes\n": false, "\n": false} {
		if err := confirm(t.Context(), io.Discard, strings.NewReader(answer), "restore"); (err == nil) != ok {
			t.Errorf("%q: got %v", answer, err)
		}
	}
}

type fakePasswords struct{ got router.Secret }

func (*fakePasswords) Check(context.Context, router.PasswordChange) error { return nil }

func (f *fakePasswords) Run(_ context.Context, in router.PasswordChange, _ func(router.None)) error {
	f.got = in.New
	return nil
}

func TestChangePassword(t *testing.T) {
	f := &fakePasswords{}
	s := router.System{Password: f}
	if _, err := runSystem(t, s, "password", "--yes"); err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Errorf("got %v without a terminal", err)
	}
	out, err := runSystem(t, s, "password", "--new-password-file", secretFile(t, "Better-pass_1"), "--yes", "--json")
	if err != nil || f.got != router.NewSecret("Better-pass_1") {
		t.Errorf("changed it to %v, %v", f.got.Shown(), err)
	}
	if strings.Contains(out, "Better") {
		t.Errorf("printed the password: %s", out)
	}
}

func TestPingRefusesBadHostsWithoutLoggingIn(t *testing.T) {
	d := &fakeDriver{}
	if _, err := runOn(t, d, "ping", "192.0.2.1;reboot"); err == nil || !strings.Contains(err.Error(), "host name") || d.password != "" {
		t.Errorf("got %v, logged in with %q", err, d.password)
	}
}

type fakeLogSettings struct{ router.LogSettings }

func (f *fakeLogSettings) Get(context.Context) (router.LogSettings, error) { return f.LogSettings, nil }

func (*fakeLogSettings) Check(context.Context, router.Edit[router.LogSettings]) error { return nil }

func (f *fakeLogSettings) Apply(_ context.Context, e router.Edit[router.LogSettings]) error {
	f.LogSettings = *e.After
	return nil
}

func TestLogSet(t *testing.T) {
	f := &fakeLogSettings{router.LogSettings{
		Enabled:    true,
		Categories: []router.LogCategory{{Name: "nat", Enabled: true, Level: "all"}, {Name: "wlan", Enabled: true, Level: "info"}},
		Mail:       router.LogMail{Schedule: "weekly", Day: "monday", Time: "08:30"},
	}}
	s := router.System{LogSettings: f}
	set := func(args ...string) error {
		t.Helper()
		out, err := runSystem(t, s, append([]string{"logs", "set", "--yes"}, args...)...)
		if strings.Contains(out, "s3cr3t") {
			t.Errorf("printed the password: %s", out)
		}
		return err
	}
	for _, args := range [][]string{{}, {"--port", "515"}, {"--server", "nas"}, {"--level", "nat"}, {"--level", "x=all"}, {"--server", "192.168.1.10", "--local"}} {
		if err := set(args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}

	if err := set("--server", "192.168.1.10", "--level", "nat=off", "--level", "wlan=warning"); err != nil {
		t.Fatal(err)
	}
	if f.Server != netip.MustParseAddrPort("192.168.1.10:514") || f.Categories[0].Enabled || f.Categories[1].Level != "warning" {
		t.Errorf("got %+v", f.LogSettings)
	}
	if err := set("--port", "515", "--mail-schedule", "hourly", "--mail-user", "me", "--mail-password-file", secretFile(t, "s3cr3t")); err != nil {
		t.Fatal(err)
	}
	want := router.LogMail{Schedule: "hourly", Login: true, User: "me", Password: router.NewSecret("s3cr3t")}
	if f.Server.Port() != 515 || f.Mail != want {
		t.Errorf("got %+v", f.LogSettings)
	}
	if err := set("--local", "--mail-no-login"); err != nil || f.Server.IsValid() || f.Mail != (router.LogMail{Schedule: "hourly"}) {
		t.Errorf("got %+v, %v", f.LogSettings, err)
	}
}
