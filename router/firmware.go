package router

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// Firmware is what a router tells about its firmware and about upgrading it.
type Firmware struct {
	Model   string `json:"model"`
	Version string `json:"version"`
	// MaxUpload is the size of the largest file that the router takes, or 0.
	MaxUpload int64 `json:"max_upload_bytes,omitempty"`
	// Busy tells why it cannot be upgraded now, such as a phone call.
	Busy string `json:"busy,omitempty"`
}

// CheckFile reports why f cannot be a firmware for this router. No error does
// not mean that it is one: only the router knows the format.
func (w Firmware) CheckFile(f File) error {
	switch {
	case f.Size == 0:
		return errors.New("the file is empty")
	case w.MaxUpload > 0 && f.Size > w.MaxUpload:
		return fmt.Errorf("the file has %d bytes, and the router takes up to %d", f.Size, w.MaxUpload)
	case !strings.EqualFold(filepath.Ext(f.Name), ".bin"):
		return errors.New("the router only takes files whose name ends in .bin")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	data = bytes.ToLower(data)
	model := strings.ToLower(w.Model)
	for _, name := range []string{model, strings.ReplaceAll(model, "-", "")} {
		if name != "" && bytes.Contains(data, []byte(name)) {
			return nil
		}
	}
	return fmt.Errorf("the file does not mention %s, so it may be for another router", w.Model)
}
