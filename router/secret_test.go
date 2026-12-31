package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

func TestSecretNeverPrints(t *testing.T) {
	type login struct {
		Key    Secret
		inside Secret
		list   []Secret
	}
	s := NewSecret("hunter2")
	v := login{s, s, []Secret{s}}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d", "%10s"} {
		for _, x := range []any{s, &s, v, &v, []Secret{s}, map[Secret]Secret{s: s}, errors.Join(fmt.Errorf(verb, s))} {
			if out := fmt.Sprintf(verb, x); strings.Contains(out, "hunter2") || strings.Contains(out, fmt.Sprintf("%x", "hunter2")) {
				t.Errorf("%s of %T prints %s", verb, x, out)
			}
		}
	}
	b, err := json.Marshal(map[string]any{"v": v, "p": &s})
	if err != nil || strings.Contains(string(b), "hunter2") {
		t.Errorf("JSON is %s, %v", b, err)
	}
	var log strings.Builder
	slog.New(slog.NewTextHandler(&log, nil)).Info("x", "s", s, "v", v)
	if strings.Contains(log.String(), "hunter2") {
		t.Errorf("log is %s", &log)
	}
	if c := (Credentials{Password: "hunter2"}); strings.Contains(fmt.Sprintf("%v %+v %#v", c, &c, c), "hunter2") {
		t.Error("credentials print their password")
	}
}

func TestSecret(t *testing.T) {
	for name, tc := range map[string]struct {
		s     Secret
		print string
		shown string
		text  string
		known bool
	}{
		"known":  {NewSecret("abc"), redacted, "abc", "abc", true},
		"empty":  {NewSecret(""), "", "", "", true},
		"hidden": {HiddenSecret(), redacted, redacted, "", false},
	} {
		text, known := tc.s.Reveal()
		if tc.s.String() != tc.print || tc.s.Shown().String() != tc.shown || text != tc.text || known != tc.known {
			t.Errorf("%s: got %q, %q, %q, %v", name, tc.s, tc.s.Shown(), text, known)
		}
	}
	if NewSecret("a") != NewSecret("a") || NewSecret("a") == NewSecret("b") || NewSecret("") != (Secret{}) {
		t.Error("secrets do not compare by their text")
	}
	if !reflect.DeepEqual(NewSecret("a"), NewSecret("a")) || reflect.DeepEqual(NewSecret("a"), NewSecret("b")) {
		t.Error("DeepEqual does not compare secrets by their text")
	}
}

func TestMatches(t *testing.T) {
	type item struct {
		Name  string
		Key   Secret
		Codes []Secret
	}
	a, b, hidden := NewSecret("a"), NewSecret("b"), HiddenSecret()
	for name, tc := range map[string]struct {
		want, got item
		ok        bool
	}{
		"same":            {item{"x", a, nil}, item{"x", a, []Secret{}}, true},
		"other text":      {item{"x", a, nil}, item{"x", b, nil}, false},
		"not sent back":   {item{"x", a, nil}, item{"x", hidden, nil}, true},
		"kept":            {item{"x", hidden, nil}, item{"x", b, nil}, true},
		"in a list":       {item{"x", a, []Secret{a}}, item{"x", a, []Secret{hidden}}, true},
		"other field":     {item{"x", a, nil}, item{"y", hidden, nil}, false},
		"shorter list":    {item{"x", a, []Secret{a}}, item{"x", a, nil}, false},
		"other list text": {item{"x", a, []Secret{a}}, item{"x", a, []Secret{b}}, false},
	} {
		if got := matches(tc.want, tc.got); got != tc.ok {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
