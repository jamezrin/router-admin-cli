package mitrastar

import (
	"context"
	"errors"
	"io"
	"net/url"
	"regexp"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	backupPage = "backupRestore.cgi"
	backupFile = "/romfile.cfg"
)

// backup implements router.Downloader.
type backup struct{ device }

func (b backup) Download(ctx context.Context, w io.Writer) error {
	// This only makes the router write the file.
	if err := b.post(ctx, "/cgi-bin/"+backupPage, url.Values{"configFilter": {"1"}}); err != nil {
		return err
	}
	return b.export(ctx, backupFile, w)
}

// restore implements router.Uploader.
type restore struct{ writer }

var _ router.Impacter[router.File] = restore{}

func (r restore) Impact(context.Context, router.File) (router.Impact, error) {
	return router.Impact{
		Warning:   "All settings go back to those of the file and the router restarts. If the file has another password or router address, this tool cannot log in again",
		Lockout:   true,
		Reconnect: &router.Reconnect{Delay: time.Minute, Timeout: 5 * time.Minute},
	}, nil
}

func (r restore) Check(ctx context.Context, f router.File) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	start := make([]byte, 512)
	n, err := io.ReadFull(f, start)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return err
	}
	if n == 0 {
		return errors.New("the file is empty")
	}
	if isHTML(start[:n]) {
		return errors.New("the file is a web page, not a backup")
	}
	_, err = r.pageWith(ctx, backupPage, `name="uiPostUpdateForm"`, `NAME="tools_FW_UploadFile"`, `id="checknum" value="11"`)
	return err
}

var wrongBackupRe = regexp.MustCompile(`uploadbyGUI\s*=\s*"?1\b`)

func (r restore) Upload(ctx context.Context, f router.File) error {
	f.Name = "romfile.cfg" // the router needs no name chosen by the user
	page, err := r.session.upload(ctx, "/cgi-bin/"+backupPage, []field{
		{"postflag", "1"},
		{"HTML_HEADER_TYPE", "1"},
		{"restoreFlag", "0"},
		{"uiStatus", "Upgrade in progress, Please wait..."},
		{"UG_TYPE", "1"},
		{"UG_REBOOT_TYPE", "1"},
		{"checknum", "11"},
		{"sessionKey", ""},
		{"tools_FW_UploadFile", fileValue},
	}, f)
	if err == nil && wrongBackupRe.MatchString(page) {
		return errors.New("the router says that the file is not a valid backup")
	}
	return err
}

// factoryReset implements router.Action.
type factoryReset struct{ writer }

var _ router.Impacter[router.None] = factoryReset{}

func (r factoryReset) Impact(context.Context, router.None) (router.Impact, error) {
	return router.Impact{
		Warning: "All settings are erased, maybe also those that the operator needs for internet, phone and TV. The password and the WiFi go back to those on the label",
		Lockout: true,
		Final:   true,
	}, nil
}

func (r factoryReset) Check(ctx context.Context, _ router.None) error {
	_, err := r.pageWith(ctx, backupPage, "checknum: 4", "restoreFlag: restoreFlag_value", `RestartBtn: "RESTART"`, "restoreDefault(1)")
	return err
}

func (r factoryReset) Run(ctx context.Context, _ router.None, _ func(router.None)) error {
	return r.post(ctx, "/cgi-bin/"+backupPage, url.Values{
		"checknum":    {"4"},
		"restoreFlag": {"1"},
		"RestartBtn":  {"RESTART"},
	})
}
