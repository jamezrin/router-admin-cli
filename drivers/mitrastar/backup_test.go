package mitrastar

import (
	"bytes"
	"errors"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

const backupHTML = `<script>
	checknum: 4, restoreFlag: restoreFlag_value, RestartBtn: "RESTART"
	var uploadbyGUI = ""
</script>
<form ENCTYPE="multipart/form-data" METHOD="POST" name="uiPostUpdateForm">
<input type="HIDDEN" name="checknum" id="checknum" value="11">
<INPUT TYPE="FILE" id="tools_FW_UploadFile" NAME="tools_FW_UploadFile">
</form>
<INPUT ID='Reset_ID' TYPE="BUTTON" VALUE="Reset" onClick="restoreDefault(1)">`

func withBackupPage(f *fakePanel) { f.pages["/cgi-bin/"+backupPage] = backupHTML }

func TestBackup(t *testing.T) {
	const content = "\x01\x02binary\x00config<html>"
	f := newFakePanel(t)
	f.onPost = func(string, url.Values) string { f.files[backupFile] = content; return "" }
	var out bytes.Buffer
	if err := f.open(t).System.Backup.Download(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != content {
		t.Errorf("got %q, want the exact bytes", out.String())
	}
	wantPosts(t, f, "/cgi-bin/backupRestore.cgi?configFilter=1")
}

func TestBackupThatIsNotThere(t *testing.T) {
	for name, answer := range map[string]string{"missing": "", "empty": "", "page": "<!DOCTYPE html><html></html>"} {
		f := newFakePanel(t)
		if name != "missing" {
			f.files[backupFile] = answer
		}
		var out bytes.Buffer
		if err := f.open(t).System.Backup.Download(t.Context(), &out); !errors.Is(err, errNotReady) || out.Len() > 0 {
			t.Errorf("%s: got %v and %q", name, err, out.String())
		}
	}
}

func file(content string) router.File {
	return router.File{Name: `my "own".cfg`, Size: int64(len(content)), ReadSeeker: strings.NewReader(content)}
}

func TestRestore(t *testing.T) {
	f := newFakePanel(t)
	withBackupPage(f)
	f.onPost = func(string, url.Values) string { f.session = 0; return "" } // it restarts
	if err := router.Upload(t.Context(), f.open(t).System.Restore, file("config")); err != nil {
		t.Fatal(err)
	}
	if len(f.posts) != 1 || f.logins != 2 {
		t.Fatalf("wrote %d times and logged in %d times", len(f.posts), f.logins)
	}
	path, body, _ := strings.Cut(f.posts[0], "?")
	boundary, _, _ := strings.Cut(strings.TrimPrefix(body, "--"), "\r\n")
	var got []string
	for r := multipart.NewReader(strings.NewReader(body), boundary); ; {
		p, err := r.NextRawPart()
		if err != nil {
			break
		}
		var b bytes.Buffer
		b.ReadFrom(p)
		_, params, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
		got = append(got, params["name"]+"="+params["filename"]+b.String())
	}
	equal(t, append([]string{path}, got...), []string{
		"/cgi-bin/backupRestore.cgi",
		"postflag=1", "HTML_HEADER_TYPE=1", "restoreFlag=0", "uiStatus=Upgrade in progress, Please wait...",
		"UG_TYPE=1", "UG_REBOOT_TYPE=1", "checknum=11", "sessionKey=", "tools_FW_UploadFile=romfile.cfgconfig",
	})
}

func TestRestoreRefused(t *testing.T) {
	f := newFakePanel(t)
	withBackupPage(f)
	f.onPost = func(string, url.Values) string { return `var uploadbyGUI = "1"` }
	err := router.Upload(t.Context(), f.open(t).System.Restore, file("config"))
	if err == nil || !strings.Contains(err.Error(), "not a valid backup") || len(f.posts) != 1 {
		t.Errorf("got %v after %d writes", err, len(f.posts))
	}
}

func TestRestoreThatMustNotWrite(t *testing.T) {
	for name, content := range map[string]string{"empty": "", "web page": "\n<html><body>"} {
		f := newFakePanel(t)
		withBackupPage(f)
		if err := router.Upload(t.Context(), f.open(t).System.Restore, file(content)); err == nil || len(f.posts) > 0 {
			t.Errorf("%s: got %v after %d writes", name, err, len(f.posts))
		}
	}
	f := newFakePanel(t)
	f.pages["/cgi-bin/"+backupPage] = "<html>another firmware</html>"
	if err := router.Upload(t.Context(), f.open(t).System.Restore, file("config")); err == nil || len(f.posts) > 0 {
		t.Errorf("other page: got %v after %d writes", err, len(f.posts))
	}
}

func pickFactoryReset(r *router.Router) router.Action[router.None, router.None] {
	return r.System.FactoryReset
}

func TestFactoryReset(t *testing.T) {
	drivertest.RunAction(t, panelSuite(withBackupPage), pickFactoryReset, drivertest.Inputs[router.None]{Valid: map[string]router.None{"reset": {}}})

	f := newFakePanel(t)
	withBackupPage(f)
	r := f.open(t)
	if err := router.Run(t.Context(), r.System.FactoryReset, router.None{}, nil); err != nil {
		t.Fatal(err)
	}
	wantPosts(t, f, "/cgi-bin/backupRestore.cgi?RestartBtn=RESTART&checknum=4&restoreFlag=1")

	f.pages["/cgi-bin/"+backupPage] = "<html>another firmware</html>"
	if err := router.Run(t.Context(), r.System.FactoryReset, router.None{}, nil); err == nil || len(f.posts) != 1 {
		t.Errorf("other page: got %v after %d writes", err, len(f.posts)-1)
	}
}
