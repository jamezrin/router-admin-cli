package mitrastar

import (
	"net/url"

	"github.com/PuerkitoBio/goquery"
)

// form returns the current values of the fields, as the page's own script would
// send them, so that a write keeps those that it does not change.
func (p *page) form(names []string) url.Values {
	form := url.Values{}
	for _, name := range names {
		if p.doc.Find(`select[name="`+name+`"]`).Length() > 0 {
			form.Set(name, p.option(name))
		} else {
			form.Set(name, p.input(name))
		}
	}
	return form
}

// option returns the value of the chosen option of a list.
func (p *page) option(name string) string {
	v, ok := p.doc.Find(`select[name="` + name + `"] option[selected]`).First().Attr("value")
	if !ok {
		p.fail("%s has no option selected", name)
	}
	return v
}

// offers reports whether a list has an option.
func (p *page) offers(name, value string) bool {
	return p.doc.Find(`select[name="`+name+`"] option[value="`+value+`"]`).Length() > 0
}

// chosen returns the value of the chosen one of some radio buttons.
func (p *page) chosen(name string) string {
	v, ok := p.doc.Find(`input[name="` + name + `"]`).FilterFunction(func(_ int, s *goquery.Selection) bool {
		_, on := s.Attr("checked")
		return on
	}).First().Attr("value")
	if !ok {
		p.fail("%s has no option selected", name)
	}
	return v
}

// disabled reports whether the page does not let a field change.
func (p *page) disabled(name string) bool {
	_, ok := p.doc.Find(`input[name="` + name + `"]`).First().Attr("disabled")
	return ok
}
