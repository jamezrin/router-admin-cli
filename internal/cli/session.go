package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jamezrin/router-admin-cli/router"
)

// session logs in, runs f and logs out. The context given to f has the
// command's timeout.
func (a *app) session(cmd *cobra.Command, f func(context.Context, *router.Router) error) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
	defer cancel()
	base := baseURL(a.host)
	d, _, err := router.Detect(ctx, a.drivers, base)
	if err != nil {
		return fmt.Errorf("%s: %w", a.host, err)
	}
	password, err := a.password(cmd.Context(), cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	a.sessionPassword = password
	// Time spent typing the password does not count.
	ctx, cancel = context.WithTimeout(cmd.Context(), a.timeout)
	defer cancel()
	r, err := d.Open(ctx, base, router.Credentials{Password: password})
	if err != nil {
		return err
	}
	err = f(ctx, r)
	if cerr := r.Close(); cerr != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning: could not log out:", cerr)
	}
	return err
}

func (a *app) password(ctx context.Context, prompt io.Writer) (string, error) {
	if a.passwordFile != "" {
		p, err := readSecretFile(a.passwordFile)
		if err != nil {
			return "", err
		}
		return nonEmpty(p)
	}
	if p := os.Getenv(envPassword); p != "" {
		return p, nil
	}
	if !interactive() {
		return "", fmt.Errorf("no password: use --password-file or %s", envPassword)
	}
	p, err := readHidden(ctx, prompt, "Router password: ")
	if err != nil {
		return "", err
	}
	return nonEmpty(p)
}

// readHidden asks for a line on the terminal without showing it.
func readHidden(ctx context.Context, w io.Writer, prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	fmt.Fprint(w, prompt)
	p, err := await(ctx, func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})
	fmt.Fprintln(w)
	if err != nil {
		_ = term.Restore(fd, state) // an interrupted read leaves echo off
	}
	return p, err
}

// await returns the result of read, or stops waiting for it when ctx is
// cancelled: reading from a terminal cannot be interrupted.
func await(ctx context.Context, read func() (string, error)) (string, error) {
	type result struct {
		s   string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		s, err := read()
		ch <- result{s, err}
	}()
	select {
	case r := <-ch:
		return r.s, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func nonEmpty(p string) (string, error) {
	if p == "" {
		return "", errors.New("the password is empty")
	}
	return p, nil
}

func baseURL(host string) string {
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}
	return strings.TrimRight(host, "/")
}
