package mitrastar

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	minPassword = 8
	maxPassword = 32
	// Characters that no page encodes. The panel accepts more, but its two
	// pages encode them in different ways before hashing, so the router could
	// end up with a password that is not the one typed.
	passwordSymbols = "-_.~"
)

var passwordHashRe = regexp.MustCompile(`var admin_pwd = '([0-9a-fA-F]{32})'`)

// passwordChanger implements router.Action.
type passwordChanger struct{ writer }

func (w passwordChanger) Check(ctx context.Context, in router.PasswordChange) error {
	_, err := w.prepare(ctx, in)
	return err
}

func (w passwordChanger) prepare(ctx context.Context, in router.PasswordChange) (url.Values, error) {
	after, known := in.New.Reveal()
	if !known {
		return nil, errors.New("the new password is not known")
	}
	if err := checkPassword(after); err != nil {
		return nil, err
	}
	p, err := w.pageWith(ctx, managementPage, `submitSave: "updatePassword"`)
	if err != nil {
		return nil, err
	}
	hash := p.find(passwordHashRe, "password hash")
	if p.err != nil {
		return nil, p.err
	}
	sum := md5.Sum([]byte(after))
	if strings.EqualFold(hash, hex.EncodeToString(sum[:])) {
		return nil, errors.New("the new password is the current one")
	}
	return url.Values{"currentAccess": {"1"}, "submitSave": {"updatePassword"}, "password": {after}}, nil
}

// checkPassword applies the rules of both pages. Its errors do not tell the
// password.
func checkPassword(s string) error {
	if len(s) < minPassword || len(s) > maxPassword {
		return fmt.Errorf("the password must have from %d to %d characters", minPassword, maxPassword)
	}
	var upper, digit, symbol int
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
			upper = 1
		case c >= '0' && c <= '9':
			digit = 1
		case strings.ContainsRune(passwordSymbols, c):
			symbol = 1
		default:
			return fmt.Errorf("the password can only have unaccented letters, digits and %s", passwordSymbols)
		}
	}
	if upper+digit+symbol < 2 {
		return errors.New("the password must have at least two of these: capital letters, digits, symbols")
	}
	return nil
}

// Run changes the password and logs in with the new one, once.
func (w passwordChanger) Run(ctx context.Context, in router.PasswordChange, _ func(router.None)) error {
	form, err := w.prepare(ctx, in)
	if err != nil {
		return err
	}
	sent := w.post(ctx, "/cgi-bin/"+managementPage, form)
	if sent != nil && !errors.Is(sent, router.ErrInterrupted) {
		return sent
	}
	switch err := w.session.changePassword(ctx, in.New); {
	case errors.Is(err, router.ErrBadPassword):
		return errors.Join(fmt.Errorf("the change was sent, but %w; the old one may still work. Nothing else was tried", err), sent)
	case err != nil:
		return errors.Join(fmt.Errorf("the change was sent, but it could not be verified by logging in: %w. Nothing else was tried", err), sent)
	}
	return nil
}
