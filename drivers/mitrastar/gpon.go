package mitrastar

import (
	"context"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	gponPage = "gponPassword.cgi"
	gponSize = 10 // bytes
)

// gpon identifies the router on the fibre network.
type gpon struct {
	Password router.Secret `json:"password" help:"up to 10 characters, or 14 or 20 hexadecimal digits"`
}

var errGPONPassword = errors.New("the password must have 1 to 10 plain characters, or 14 or 20 hexadecimal digits")

// gponSetting implements router.Setting.
type gponSetting struct {
	writer
	// typed is the last password written, as the user gave it.
	typed *string
}

func newGPONSetting(w writer) gponSetting { return gponSetting{w, new(string)} }

// Get returns the password as text if it is readable, or else as hexadecimal.
// The router only keeps the bytes, so one just written comes back as typed.
func (s gponSetting) Get(ctx context.Context) (gpon, error) {
	p, err := s.page(ctx, gponPage)
	if err != nil {
		return gpon{}, err
	}
	// Newer models have another format.
	if p.jsVar("xgponProduct") != "0" {
		p.fail("unknown type of password")
	}
	now := p.jsVar("gponPasswd")
	if p.err != nil || now == "" {
		return gpon{}, p.err
	}
	key, err := encodeGPON(now)
	if err != nil {
		p.fail("invalid password")
		return gpon{}, p.err
	}
	if typed, err := encodeGPON(*s.typed); err == nil && typed == key {
		return gpon{router.NewSecret(*s.typed)}, nil
	}
	return gpon{router.NewSecret(decodeGPON(key))}, nil
}

func (s gponSetting) Check(ctx context.Context, e router.Edit[gpon]) error {
	if err := checkSetting(ctx, s, e); err != nil {
		return err
	}
	text, known := e.After.Password.Reveal()
	if !known {
		return errGPONPassword
	}
	_, err := encodeGPON(text)
	return err
}

func (s gponSetting) Apply(ctx context.Context, e router.Edit[gpon]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	text, _ := e.After.Password.Reveal()
	key, err := encodeGPON(text)
	if err != nil {
		return err
	}
	*s.typed = text
	return s.post(ctx, "/cgi-bin/"+gponPage, url.Values{
		"sessionKey":   {""}, // this firmware leaves it empty
		"editFlag":     {"1"},
		"GPONPassword": {key},
	})
}

var _ router.Impacter[router.Edit[gpon]] = gponSetting{}

// Impact implements router.Impacter. The panel stays reachable from the LAN,
// but not from the Internet.
func (s gponSetting) Impact(context.Context, router.Edit[gpon]) (router.Impact, error) {
	return router.Impact{
		Warning:   "a wrong password cuts the fibre connection, with the Internet, TV and phone, until you set the old one again. Keep a copy of it",
		Lockout:   true,
		Reconnect: &router.Reconnect{}, // it is not known whether the session survives
	}, nil
}

// encodeGPON returns the hexadecimal digits that the router stores. Like the
// panel, it takes up to 10 characters as text and more as hexadecimal.
func encodeGPON(password string) (string, error) {
	switch n := len(password); {
	case n >= 1 && n <= gponSize:
		if !plain(password) {
			return "", errGPONPassword
		}
		password = hex.EncodeToString([]byte(password))
	case n == 14, n == 2*gponSize:
		if _, err := hex.DecodeString(password); err != nil {
			return "", errGPONPassword
		}
	default:
		return "", errGPONPassword
	}
	password += strings.Repeat("0", 2*gponSize-len(password))
	return strings.ToUpper(password), nil
}

// decodeGPON is the opposite of encodeGPON.
func decodeGPON(key string) string {
	b, _ := hex.DecodeString(key)
	if text := strings.TrimRight(string(b), "\x00"); text != "" && plain(text) {
		return text
	}
	return key
}

// plain reports whether s only has printable ASCII characters.
func plain(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' })
}
