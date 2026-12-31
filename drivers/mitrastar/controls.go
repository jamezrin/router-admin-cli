package mitrastar

import (
	"net/netip"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

// Some pages are one large form that is always sent whole. These methods read
// the values that a browser would send, so that those that nobody changed are
// sent back as they were.

func (p *page) control(tag, name string) *goquery.Selection {
	s := p.doc.Find(tag + `[name="` + name + `"]`)
	if s.Length() == 0 {
		p.fail("field %s not found", name)
	}
	return s
}

// radioValue returns the value of the marked button of a group, or "" if none is.
func (p *page) radioValue(name string) string {
	return p.control("input", name).Filter("[checked]").First().AttrOr("value", "")
}

func (p *page) checkbox(name string) bool {
	_, ok := p.control("input", name).First().Attr("checked")
	return ok
}

// selectValue returns the chosen option of a list, which is the first by default.
func (p *page) selectValue(name string) string {
	options := p.control("select", name).First().Find("option")
	if options.Length() == 0 {
		p.fail("field %s has no options", name)
	}
	if s := options.Filter("[selected]"); s.Length() > 0 {
		return s.First().AttrOr("value", "")
	}
	return options.First().AttrOr("value", "")
}

func (p *page) isDisabled(name string) bool {
	_, ok := p.control("input", name).First().Attr("disabled")
	return ok
}

// jsFunc returns the source of a function of the page's scripts, for the values
// that the page only has there.
func (p *page) jsFunc(name string) string {
	_, s, ok := strings.Cut(p.raw, "function "+name+"(")
	if !ok {
		p.fail("script %s not found", name)
		return ""
	}
	if i := strings.Index(s, "\nfunction "); i >= 0 {
		s = s[:i]
	}
	return s
}

// matches returns the first group of each match of re in a script, which must
// be n.
func (p *page) matches(script string, re *regexp.Regexp, n int, what string) []string {
	out := make([]string, n)
	found := re.FindAllStringSubmatch(script, -1)
	if len(found) != n {
		p.fail("%s not found", what)
		return out
	}
	for i, m := range found {
		out[i] = m[1]
	}
	return out
}

// prefix joins an address and a netmask such as 255.255.255.0. It is not valid
// if either is not.
func prefix(addr, mask string) netip.Prefix {
	a, err := netip.ParseAddr(addr)
	if err != nil || !a.Is4() {
		return netip.Prefix{}
	}
	m, err := netip.ParseAddr(mask)
	if err != nil || !m.Is4() {
		return netip.Prefix{}
	}
	for bits := range 33 {
		if router.Netmask(bits) == m {
			return netip.PrefixFrom(a, bits)
		}
	}
	return netip.Prefix{}
}
