package router

import (
	"fmt"
	"unique"
)

const redacted = "••••"

// Secret is a password or key. It prints as dots everywhere, including JSON
// and errors, so that it cannot leak by accident. Secrets are comparable, and
// the zero Secret is empty.
//
// Data types must hold secrets in exported fields.
type Secret struct {
	// A handle keeps fmt from printing the text even inside an unexported
	// field, where it cannot call Format.
	text   unique.Handle[string]
	hidden bool
	shown  bool
}

// NewSecret returns a secret with a known text.
func NewSecret(text string) Secret {
	if text == "" {
		return Secret{}
	}
	return Secret{text: unique.Make(text)}
}

// HiddenSecret is one that the router does not send back. Read with a setting
// or item, it means that there may be one; written, that it must be kept.
func HiddenSecret() Secret { return Secret{hidden: true} }

// Reveal returns the text, or false for a HiddenSecret. A driver that writes
// must then tell the router to keep the secret it has, not write "".
func (s Secret) Reveal() (text string, known bool) {
	if s.hidden || s.text == (unique.Handle[string]{}) {
		return "", !s.hidden
	}
	return s.text.Value(), true
}

// Shown returns a copy that prints its text, for users who ask to see it.
func (s Secret) Shown() Secret {
	s.shown = true
	return s
}

func (s Secret) String() string {
	text, known := s.Reveal()
	if known && (s.shown || text == "") {
		return text
	}
	return redacted
}

// Format redacts the secret for every verb, including %#v.
func (s Secret) Format(f fmt.State, _ rune) { fmt.Fprint(f, s.String()) }

// MarshalText redacts the secret in JSON.
func (s Secret) MarshalText() ([]byte, error) { return []byte(s.String()), nil }
