package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func (a *app) firmwareCmd() *cobra.Command {
	cmd := getCmd(a, "firmware", "Show the firmware version and what an upgrade needs",
		func(r *router.Router) router.Reader[router.Firmware] { return r.System.Firmware }, firmwareTable)
	cmd.Long = `Show the firmware version and what an upgrade needs.

This tool does not upgrade the firmware: the router does not say whether a file
is for its model, and a wrong one could leave it useless.`
	cmd.AddCommand(a.firmwareCheckCmd())
	return cmd
}

func firmwareTable(f router.Firmware) [][]string {
	rows := [][]string{{"Model", f.Model}, {"Version", f.Version}}
	if f.MaxUpload > 0 {
		rows = append(rows, []string{"Largest file", formatBytes(uint64(f.MaxUpload))})
	}
	if f.Busy != "" {
		rows = append(rows, []string{"Busy", f.Busy})
	}
	return rows
}

func (a *app) firmwareCheckCmd() *cobra.Command {
	return &cobra.Command{
		Use: "check <file>", Short: "Tell if a file cannot be a firmware for the router, without sending it", Args: cobra.ExactArgs(1),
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
				return errors.New(args[0] + " is not a file")
			}
			return a.session(cmd, func(ctx context.Context, r *router.Router) error {
				w, err := router.Get(ctx, r.System.Firmware)
				if err != nil {
					return err
				}
				if err := w.CheckFile(router.File{Name: filepath.Base(args[0]), Size: info.Size(), ReadSeeker: f}); err != nil {
					return err
				}
				fmt.Fprintln(cmd.ErrOrStderr(), "Nothing says that the file is for another router. That does not prove that it is safe to install.")
				return nil
			})
		},
	}
}
