package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// downloadCmd builds a command that saves a file from the router. Its optional
// after runs in the same session once the file is saved.
func downloadCmd(a *app, use, short string, pick func(*router.Router) router.Downloader, after func(ctx context.Context, r *router.Router, name string, force bool) error) *cobra.Command {
	var (
		name  string
		force bool
	)
	cmd := &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkNew(name, force); err != nil {
				return err
			}
			var size int64
			err := a.session(cmd, func(ctx context.Context, r *router.Router) error {
				d := pick(r)
				if d == nil {
					return router.ErrUnsupported
				}
				var err error
				size, err = saveFile(name, force, func(w io.Writer) error { return d.Download(ctx, w) })
				if err != nil || after == nil {
					return err
				}
				return after(ctx, r, name, force)
			})
			if err != nil {
				return err
			}
			return a.print(cmd.OutOrStdout(), struct {
				File string `json:"file"`
				Size int64  `json:"size"`
			}{name, size}, [][]string{{"Saved", name, formatBytes(uint64(size))}})
		},
	}
	cmd.Flags().StringVarP(&name, "output", "o", "", "file to create")
	cmd.Flags().BoolVar(&force, "force", false, "replace the file if it exists")
	_ = cmd.MarkFlagRequired("output")
	return cmd
}

func checkNew(name string, force bool) error {
	info, err := os.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.IsDir():
		return fmt.Errorf("%s is a directory", name)
	case !force:
		return fmt.Errorf("%s already exists; use --force to replace it", name)
	}
	return nil
}

// saveFile creates a file that only the user can read, as it may contain
// passwords. It appears with its name only once it is complete.
func saveFile(name string, force bool, write func(io.Writer) error) (size int64, err error) {
	f, err := os.CreateTemp(filepath.Dir(name), ".router-admin-*") // its mode is 0600
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if err := write(f); err != nil {
		return 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	if err := checkNew(name, force); err != nil {
		return 0, err
	}
	return info.Size(), os.Rename(f.Name(), name)
}

// uploadCmd builds a command that sends a file to the router. The user has to
// type its name to confirm. Its check runs in the session, before that of the
// driver.
func uploadCmd(a *app, use, short string, pick func(*router.Router) router.Uploader, check func(ctx context.Context, r *router.Router, f *os.File) error) *cobra.Command {
	var w writeFlags
	return w.registerPhrase(&cobra.Command{
		Use: use + " <file>", Short: short, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%s is not a file", args[0])
			}
			return a.writeSession(cmd, w, func(ctx context.Context, r *router.Router) error {
				u, err := router.Uploadable(pick(r))
				if err := w.accept(cmd, err); err != nil {
					return err
				}
				if err := check(ctx, r, f); err != nil {
					return err
				}
				if _, err := f.Seek(0, io.SeekStart); err != nil {
					return err
				}
				c, err := router.PlanUpload(ctx, u, router.File{Name: info.Name(), Size: info.Size(), ReadSeeker: f})
				if err != nil {
					return err
				}
				return a.make(ctx, cmd, w, c, func(any) string {
					return fmt.Sprintf("%s: %s (%s)", use, args[0], formatBytes(uint64(info.Size())))
				})
			})
		},
	}, use)
}
