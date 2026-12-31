package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/internal/anonymize"
	"github.com/jamezrin/router-admin-cli/router"
)

// recordTimeout replaces the default timeout, which is meant for one page.
const recordTimeout = 10 * time.Minute

// recording is the result of the record command.
type recording struct {
	Dir      string            `json:"dir"`
	Saved    int               `json:"saved"`
	Failed   []failedPage      `json:"failed"`
	Replaced []anonymize.Count `json:"replaced"`
}

type failedPage struct {
	Page  string `json:"page"`
	Error string `json:"error"`
}

func (a *app) recordCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "record <dir>",
		Short: "Save the panel's pages without personal data, to add support for a router",
		Long: "Save the panel's pages in a new or empty directory, to add support for a router.\n\n" +
			"Names, addresses, serial numbers, passwords and anything else that is not known to be\n" +
			"harmless are replaced with made-up values before writing. It only reads from the router.\n\n" +
			"No automatic replacement is perfect: review the files before sharing them.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("timeout") {
				a.timeout = recordTimeout
			}
			return a.record(cmd, args[0])
		},
	}
}

func (a *app) record(cmd *cobra.Command, dir string) error {
	// Fail before logging in if there is nowhere to write.
	if err := emptyDir(dir); err != nil {
		return err
	}
	var pages map[string]string
	res := recording{Dir: dir, Failed: []failedPage{}}
	err := a.session(cmd, func(ctx context.Context, r *router.Router) (err error) {
		pages, res.Failed, err = readPages(ctx, r.Pages, cmd.ErrOrStderr())
		return err
	})
	if err != nil {
		return err
	}
	anon := anonymize.New(a.sessionPassword)
	clean, withheld := anon.Pages(pages)
	for _, name := range withheld {
		res.Failed = append(res.Failed, failedPage{name, "not saved: personal data could not be removed"})
	}
	res.Replaced = anon.Summary()
	if err := writePages(dir, clean); err != nil {
		return err
	}
	res.Saved = len(clean)
	if err := a.print(cmd.OutOrStdout(), res, recordTable(res)); err != nil {
		return err
	}
	if res.Saved == 0 {
		return errors.New("no page could be saved")
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "\nReview the files in %s before sharing them: some personal data may remain.\n", dir)
	return nil
}

// emptyDir creates dir, or checks that it is empty.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.MkdirAll(dir, 0o700)
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("%s is not empty", dir)
	}
	return nil
}

// readPages reads as many pages as it can. They are kept in memory only.
func readPages(ctx context.Context, p router.Pages, progress io.Writer) (map[string]string, []failedPage, error) {
	if p == nil {
		return nil, nil, router.ErrUnsupported
	}
	names := p.Names()
	fmt.Fprintf(progress, "Reading %d pages...\n", len(names))
	pages := map[string]string{}
	failed := []failedPage{}
	for _, name := range names {
		s, err := p.Read(ctx, name)
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("stopped after %d of %d pages, nothing was saved: %w", len(pages), len(names), ctx.Err())
		}
		if err != nil {
			failed = append(failed, failedPage{name, err.Error()})
			continue
		}
		pages[name] = s
	}
	return pages, failed, nil
}

var unsafeFileRe = regexp.MustCompile(`[^\w.=,-]+`)

// writePages saves each page under its name, without the characters that some
// systems do not allow in files.
func writePages(dir string, pages map[string]string) error {
	for name, s := range pages {
		file := strings.TrimLeft(unsafeFileRe.ReplaceAllString(name, "_"), ".") + ".html"
		f, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(s)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
}

func recordTable(r recording) [][]string {
	rows := [][]string{{"Pages saved", strconv.Itoa(r.Saved)}}
	for _, c := range r.Replaced {
		rows = append(rows, []string{"Replaced " + string(c.Kind), strconv.Itoa(c.Values)})
	}
	for _, f := range r.Failed {
		rows = append(rows, []string{"Failed " + f.Page, f.Error})
	}
	return rows
}
