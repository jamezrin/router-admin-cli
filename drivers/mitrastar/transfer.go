package mitrastar

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

// errNotReady means that a file to download is not there, or not yet.
var errNotReady = errors.New("the router did not prepare the file")

// field is part of a form whose order matters.
type field struct{ name, value string }

// download writes a file to w, or nothing if there is no file.
func (c *client) download(ctx context.Context, path string, w io.Writer) error {
	resp, err := c.send(ctx, http.MethodGet, path, "", nil)
	if errors.Is(err, errStatus) {
		return fmt.Errorf("%w: %w", errNotReady, err)
	}
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body := bufio.NewReader(resp.Body)
	start, err := body.Peek(512) // as much as DetectContentType uses
	if len(start) == 0 && errors.Is(err, io.EOF) {
		return errNotReady
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", path, err)
	}
	if isHTML(start) {
		return fmt.Errorf("%w: it answered with a page instead", errNotReady)
	}
	if _, err := io.Copy(w, body); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// lines gives each line of a page as it arrives. Only ctx limits how long that
// takes.
func (c *client) lines(ctx context.Context, path string, add func(line string) error) error {
	patient := *c
	h := *c.http
	h.Timeout = 0
	patient.http = &h
	resp, err := patient.send(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	s := bufio.NewScanner(io.LimitReader(resp.Body, maxPageSize))
	for s.Scan() {
		if err := add(toUTF8(s.Bytes())); err != nil {
			return err
		}
	}
	if err := s.Err(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func isHTML(start []byte) bool {
	return strings.HasPrefix(http.DetectContentType(start), "text/html")
}

// Attempts to download a file that the router may still be writing, which takes
// it some 9 seconds according to its own page.
const (
	exportAttempts = 10
	exportInterval = 2 * time.Second
)

// export downloads a file that the router was asked to prepare.
func (d device) export(ctx context.Context, path string, w io.Writer) (err error) {
	for range exportAttempts {
		if err = d.session.download(ctx, path, w); !errors.Is(err, errNotReady) {
			return err
		}
		if serr := wait.Sleep(ctx, exportInterval); serr != nil {
			return serr
		}
	}
	return err
}

// upload sends a form as the panel does: its fields in order, with the file in
// the one without a value.
func (c *client) upload(ctx context.Context, path string, fields []field, file router.File) (string, error) {
	var body bytes.Buffer // in memory, so that the request tells its length
	m := multipart.NewWriter(&body)
	for _, f := range fields {
		if f.value != fileValue {
			if err := m.WriteField(f.name, f.value); err != nil {
				return "", err
			}
			continue
		}
		part, err := m.CreateFormFile(f.name, file.Name)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(part, file); err != nil {
			return "", err
		}
	}
	if err := m.Close(); err != nil {
		return "", err
	}
	return c.doBody(ctx, http.MethodPost, path, m.FormDataContentType(), &body)
}

// fileValue marks the field with the file.
const fileValue = "\x00file"

// changePassword logs in once with another password.
func (c *client) changePassword(ctx context.Context, password router.Secret) error {
	c.password = password
	return c.Reopen(ctx, netip.Addr{})
}

// pageWith returns a page after checking that it still has some parts of its
// script. Actions send forms that nothing in the page's data confirms, so this
// is how they notice that the firmware is another one.
func (d device) pageWith(ctx context.Context, name string, parts ...string) (*page, error) {
	p, err := d.page(ctx, name)
	if err != nil {
		return nil, err
	}
	for _, s := range parts {
		if !strings.Contains(p.raw, s) {
			p.fail("%q not found", s)
		}
	}
	return p, p.err
}
