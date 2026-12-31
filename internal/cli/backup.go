package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// origin says which router a backup came from, as the backup itself is in a
// format that only the router knows. It is saved next to it.
type origin struct {
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
	SHA256   string `json:"sha256"`
}

func originFile(backup string) string { return backup + ".json" }

func (a *app) backupCmd() *cobra.Command {
	cmd := downloadCmd(a, "backup", "Save the settings of the router to a file",
		func(r *router.Router) router.Downloader { return r.System.Backup }, saveOrigin)
	cmd.Long = `Save the settings of the router to a file.

The file has passwords, so only you can read it. A second one, with .json added
to its name, says which model and firmware it came from: restore needs it.`
	cmd.Example = "  router-admin backup -o router.cfg"
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		name, _ := cmd.Flags().GetString("output")
		force, _ := cmd.Flags().GetBool("force")
		return checkNew(originFile(name), force)
	}
	return cmd
}

func saveOrigin(ctx context.Context, r *router.Router, name string, force bool) error {
	err := func() error {
		o, err := originOf(ctx, r, name)
		if err != nil {
			return err
		}
		_, err = saveFile(originFile(name), force, func(w io.Writer) error { return json.NewEncoder(w).Encode(o) })
		return err
	}()
	if err != nil {
		return fmt.Errorf("the backup was saved, but not the file that restore needs: %w", err)
	}
	return nil
}

// originOf returns the origin of a backup that has just been saved.
func originOf(ctx context.Context, r *router.Router, name string) (origin, error) {
	s, err := router.Get(ctx, r.System.Status)
	if err != nil {
		return origin{}, err
	}
	if s.Model == "" || s.Firmware == "" {
		return origin{}, errors.New("the router does not tell its model and firmware")
	}
	f, err := os.Open(name)
	if err != nil {
		return origin{}, err
	}
	defer f.Close()
	sum, err := checksum(f)
	return origin{s.Model, s.Firmware, sum}, err
}

func checksum(f io.ReadSeeker) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	h := sha256.New()
	_, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

func (a *app) restoreCmd() *cobra.Command {
	cmd := uploadCmd(a, "restore", "Go back to the settings of a backup",
		func(r *router.Router) router.Uploader { return r.System.Restore }, checkOrigin)
	cmd.Long = `Go back to the settings of a backup, and restart the router.

It only takes files saved by the backup command, from the same model and
firmware, together with their .json file.`
	return cmd
}

// checkOrigin refuses a file that is not an intact backup of the same model and
// firmware as r.
func checkOrigin(ctx context.Context, r *router.Router, f *os.File) error {
	b, err := os.ReadFile(originFile(f.Name()))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is missing, so there is no way to know which router the backup came from", originFile(f.Name()))
	}
	if err != nil {
		return err
	}
	var o origin
	if err := json.Unmarshal(b, &o); err != nil {
		return fmt.Errorf("%s: %w", originFile(f.Name()), err)
	}
	sum, err := checksum(f)
	if err != nil {
		return err
	}
	if sum != o.SHA256 {
		return errors.New("the file is not the one that the backup command saved")
	}
	s, err := router.Get(ctx, r.System.Status)
	if err != nil {
		return err
	}
	if s.Model == "" || s.Model != o.Model || s.Firmware == "" || s.Firmware != o.Firmware {
		return fmt.Errorf("the backup is of a %s with firmware %s, and the router is a %s with %s", o.Model, o.Firmware, s.Model, s.Firmware)
	}
	return nil
}

func (a *app) factoryResetCmd() *cobra.Command {
	const name = "factory-reset"
	var w writeFlags
	return w.registerPhrase(&cobra.Command{
		Use: name, Short: "Erase all settings of the router", Args: cobra.NoArgs,
		Long: `Erase all settings of the router, as if it were new.

This may also erase the settings of the operator, without which there is no
internet, phone or TV. Make a backup first.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAction(a, cmd, w, action[router.None, router.None]{
				pick:     func(r *router.Router) router.Action[router.None, router.None] { return r.System.FactoryReset },
				describe: func(router.None) string { return "erase all settings and restart" },
			}, router.None{})
		},
	}, name)
}
