package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

func TestMain(m *testing.M) {
	wait.Sleep = wait.NoSleep
	os.Exit(m.Run())
}

type fakeBackup struct {
	fail bool
	sent string
}

func (f *fakeBackup) Download(_ context.Context, w io.Writer) error {
	io.WriteString(w, "backup")
	if f.fail {
		return errors.New("cut off")
	}
	return nil
}

func (*fakeBackup) Check(_ context.Context, f router.File) error {
	header := make([]byte, 2)
	if _, err := io.ReadFull(f, header); err != nil || string(header) != "ok" {
		return errors.New("not a backup")
	}
	return nil
}

func (f *fakeBackup) Upload(_ context.Context, file router.File) error {
	b, err := io.ReadAll(file)
	f.sent += string(b)
	return err
}

// execute runs a command built by build, which is not one of the real ones.
func execute(t *testing.T, build func(*app) *cobra.Command, args ...string) error {
	t.Helper()
	t.Setenv(envPassword, "s3cret")
	a := &app{drivers: []router.Driver{&fakeDriver{}}, timeout: 1e9}
	cmd := build(a)
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	return cmd.ExecuteContext(t.Context())
}

func TestDownload(t *testing.T) {
	b := &fakeBackup{}
	download := func(a *app) *cobra.Command {
		return downloadCmd(a, "backup", "", func(*router.Router) router.Downloader { return b }, nil)
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "router.cfg")
	want := func(content string) {
		t.Helper()
		got, _ := os.ReadFile(name)
		files, _ := os.ReadDir(dir)
		if string(got) != content || len(files) > 1 {
			t.Errorf("the file has %q, among %d files", got, len(files))
		}
	}

	b.fail = true
	if err := execute(t, download, "-o", name); err == nil {
		t.Error("no error for a partial file")
	}
	want("")
	b.fail = false
	if err := execute(t, download, "-o", name); err != nil {
		t.Fatal(err)
	}
	want("backup")
	if info, err := os.Stat(name); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("mode is %v, %v", info.Mode(), err)
	}

	os.WriteFile(name, []byte("precious"), 0o644)
	if err := execute(t, download, "-o", name); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("got %v for an existing file", err)
	}
	b.fail = true
	if err := execute(t, download, "-o", name, "--force"); err == nil {
		t.Error("no error for a partial file")
	}
	want("precious")
	b.fail = false
	if err := execute(t, download, "-o", name, "--force"); err != nil {
		t.Error(err)
	}
	want("backup")
	if err := execute(t, download, "-o", dir, "--force"); err == nil {
		t.Error("replaced a directory")
	}
}

func TestUpload(t *testing.T) {
	b := &fakeBackup{}
	upload := func(a *app) *cobra.Command {
		return uploadCmd(a, "restore", "", func(*router.Router) router.Uploader { return b },
			func(context.Context, *router.Router, *os.File) error { return nil })
	}
	good, bad := secretFile(t, "ok and more"), secretFile(t, "bad")
	if err := execute(t, upload, bad, "--confirm", "restore"); err == nil || err.Error() != "not a backup" {
		t.Errorf("got %v", err)
	}
	if err := execute(t, upload, good); !errors.Is(err, errNoConfirmation) {
		t.Errorf("got %v", err)
	}
	if err := execute(t, upload, good, "--dry-run"); err != nil || b.sent != "" {
		t.Errorf("sent %q, %v", b.sent, err)
	}
	if err := execute(t, upload, good, "--confirm", "restore"); err != nil || b.sent != "ok and more\n" {
		t.Errorf("sent %q, %v", b.sent, err)
	}
	if err := execute(t, upload, good, "--confirm", "yes"); err == nil {
		t.Error("took another word as the confirmation")
	}
	if err := execute(t, upload, t.TempDir(), "--confirm", "restore"); err == nil {
		t.Error("sent a directory")
	}
}

func TestSecretFlag(t *testing.T) {
	var (
		got   router.Secret
		given bool
	)
	build := func(*app) *cobra.Command {
		var f secretFlag
		cmd := &cobra.Command{Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) (err error) {
			got, given, err = f.read(cmd)
			return err
		}}
		f.register(cmd, "key", "the key")
		return cmd
	}
	if err := execute(t, build); err != nil || given {
		t.Errorf("got %v, %v without flags", given, err)
	}
	if err := execute(t, build, "--key-file", secretFile(t, "abc")); err != nil || !given || got != router.NewSecret("abc") {
		t.Errorf("got %v, %v, %v from a file", got, given, err)
	}
	if err := execute(t, build, "--key", "abc"); err == nil {
		t.Error("took a secret from the command line")
	}
	if err := execute(t, build, "--key"); err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Errorf("got %v without a terminal", err)
	}
}

// Every feature of the seam has a command with its name.
func TestFeaturesHaveCommands(t *testing.T) {
	root := New(nil)
	for _, s := range router.Features(&router.Router{}) {
		cmd, rest, err := root.Find(strings.Fields(s.Name))
		if err != nil || len(rest) > 0 || !cmd.Runnable() {
			t.Errorf("no command for the feature %q", s.Name)
		}
	}
}

func TestRunAction(t *testing.T) {
	p := &fakePing{}
	build := func(a *app) *cobra.Command {
		var w writeFlags
		cmd := &cobra.Command{Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			return runAction(a, cmd, w, action[target, reply]{
				pick:     func(*router.Router) router.Action[target, reply] { return p },
				describe: func(in target) string { return "ping " + in.Host },
				show:     func(r reply) string { return "reply" },
			}, target{args[0]})
		}}
		w.registerUntested(cmd)
		return cmd
	}
	if err := execute(t, build, "example.com"); err != nil || p.runs != 1 {
		t.Errorf("got %v after %d runs", err, p.runs)
	}
}
