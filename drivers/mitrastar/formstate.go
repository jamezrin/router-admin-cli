package mitrastar

import (
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

// formState holds the values that a browser shows in the form of a page. Dialogs
// submit all of them, so those that the user did not change must be sent back.
type formState struct {
	page   *page
	values map[string]string
}

// formState reads the page's fields by name. A select without a selected option
// shows its first one, and a radio without a checked button is empty.
func (p *page) formState() formState {
	f := formState{p, map[string]string{}}
	p.doc.Find("input[name], select[name]").Each(func(_ int, s *goquery.Selection) {
		name, _ := s.Attr("name")
		_, seen := f.values[name]
		if goquery.NodeName(s) == "select" {
			o := s.Find("option[selected]").First()
			if o.Length() == 0 {
				o = s.Find("option").First()
			}
			f.values[name], _ = o.Attr("value")
			return
		}
		value, ok := s.Attr("value")
		switch kind, _ := s.Attr("type"); strings.ToLower(kind) {
		case "radio", "checkbox":
			if !ok {
				value = "on"
			}
			if _, checked := s.Attr("checked"); checked {
				f.values[name] = value
			} else if !seen {
				f.values[name] = ""
			}
		default:
			f.values[name] = value
		}
	})
	return f
}

// get returns the value of a field, which must exist.
func (f formState) get(name string) string {
	v, ok := f.values[name]
	if !ok {
		f.page.fail("field %s not found", name)
	}
	return v
}

// checked reports whether a checkbox is.
func (f formState) checked(name string) bool { return f.get(name) != "" }

func (f formState) int(name string) int { return f.page.atoi(name, f.get(name)) }

// oneOf maps the value of a field, which must be a known one.
func oneOf[T any](f formState, name string, values map[string]T) T {
	v, ok := values[f.get(name)]
	if !ok {
		f.page.fail("%s has an unknown value", name)
	}
	return v
}

// keyFor is the inverse of oneOf.
func keyFor[T comparable](values map[string]T, want T) (string, bool) {
	for k, v := range values {
		if v == want {
			return k, true
		}
	}
	return "", false
}

// readSecret returns the text of a password field, or a hidden one if the router
// does not send it: that would be a mask, or nothing where there must be one.
func readSecret(s string, expected bool) router.Secret {
	if (s == "" && expected) || (s != "" && strings.Trim(s, "*") == "") {
		return router.HiddenSecret()
	}
	return router.NewSecret(s)
}
