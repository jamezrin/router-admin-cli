package mitrastar

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// page reads values from one HTML page. It keeps the first error, so a feature
// can read every field and check err once. A missing value is an error rather
// than a silent zero: it usually means the firmware changed the page.
type page struct {
	name string
	raw  string
	doc  *goquery.Document
	err  error
}

func parsePage(name, html string) (*page, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &page{name: name, raw: html, doc: doc}, nil
}

func (p *page) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf("%s: %s (the firmware may have changed)", p.name, fmt.Sprintf(format, args...))
	}
}

// byID returns the first match: some pages repeat an id.
func (p *page) byID(id string) *goquery.Selection { return p.doc.Find("#" + id).First() }

func (p *page) has(id string) bool { return p.byID(id).Length() > 0 }

func (p *page) optional(id string) string { return clean(p.byID(id).Text()) }

func (p *page) text(id string) string {
	if !p.has(id) {
		p.fail("%s not found", id)
	}
	return p.optional(id)
}

func (p *page) attr(id, name string) string {
	v, ok := p.byID(id).Attr(name)
	if !ok {
		p.fail("%s has no %s", id, name)
	}
	return v
}

// rows returns the text of the cells in each row that follows the table header
// containing an id.
func (p *page) rows(header string) [][]string {
	if !p.has(header) {
		p.fail("%s not found", header)
	}
	var out [][]string
	p.byID(header).Closest("tr").NextAll().Each(func(_ int, tr *goquery.Selection) {
		out = append(out, tr.ChildrenFiltered("td").Map(func(_ int, td *goquery.Selection) string { return clean(td.Text()) }))
	})
	return out
}

// input returns the value of a form field.
func (p *page) input(name string) string {
	v, ok := p.doc.Find(`input[name="` + name + `"]`).First().Attr("value")
	if !ok {
		p.fail("field %s not found", name)
	}
	return v
}

// selected returns the value of the option selected in a list.
func (p *page) selected(id string) string {
	v, ok := p.byID(id).Find("option[selected]").Attr("value")
	if !ok {
		p.fail("%s has no selected option", id)
	}
	return v
}

func (p *page) checked(id string) bool {
	if !p.has(id) {
		p.fail("%s not found", id)
	}
	_, ok := p.byID(id).Attr("checked")
	return ok
}

// radio reads a pair of buttons whose ids end in _Enable and _Disable.
func (p *page) radio(id string) bool { return p.radioPair(id+"_Enable", id+"_Disable") }

// radioPair reads a pair of radio buttons, of which exactly one is checked.
func (p *page) radioPair(on, off string) bool {
	v := p.checked(on)
	if v == p.checked(off) {
		p.fail("%s and %s are the same", on, off)
	}
	return v
}

func (p *page) int(id string) int64 {
	s := p.text(id)
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		p.fail("%s is not a number", id)
	}
	return n
}

func (p *page) uint(id string) uint64 {
	n, err := strconv.ParseUint(p.text(id), 10, 64)
	if err != nil {
		p.fail("%s is not a number", id)
	}
	return n
}

func (p *page) atoi(what, s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		p.fail("%s is not a number", what)
	}
	return n
}

func (p *page) port(s string) uint16 {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		p.fail("invalid port in rule")
	}
	return uint16(n)
}

func (p *page) addr(what, s string) netip.Addr {
	a, err := netip.ParseAddr(s)
	if err != nil {
		p.fail("%s is not an IP address", what)
	}
	return a
}

// percent reads values such as "08%", or nil if the page has none.
func (p *page) percent(id string) *int {
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(p.optional(id), "%")))
	if err != nil {
		return nil
	}
	return &n
}

// find returns the first group of re in the page source.
func (p *page) find(re *regexp.Regexp, what string) string {
	m := re.FindStringSubmatch(p.raw)
	if m == nil {
		p.fail("%s not found", what)
		return ""
	}
	return m[1]
}

// jsVar returns a string that the page assigns to a JavaScript variable.
func (p *page) jsVar(name string) string {
	re := regexp.MustCompile(`(?m)(?:^|[\s;])` + regexp.QuoteMeta(name) + `\s*=\s*(?:'([^'\n]*)'|"([^"\n]*)")`)
	for _, m := range re.FindAllStringSubmatchIndex(p.raw, -1) {
		// Some pages have an old value in a comment before the real one.
		line := p.raw[strings.LastIndexByte(p.raw[:m[1]-1], '\n')+1 : m[1]]
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		g := re.FindStringSubmatch(p.raw[m[0]:m[1]])
		return g[1] + g[2]
	}
	p.fail("%s not found", name)
	return ""
}

func (p *page) floatVar(name string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(p.jsVar(name)), 64)
	if err != nil {
		p.fail("%s is not a number", name)
	}
	return f
}

var deleteClickRe = regexp.MustCompile(`^\s*deleteClick\((\d+)\)`)

// tableRow is a row of a native table that can be edited.
type tableRow struct {
	// id is the argument of its delete button.
	id    string
	cells *goquery.Selection
}

func (r tableRow) text(cell int) string { return clean(r.cells.Eq(cell).Text()) }

// tableRows returns the rows in s below the header, which must have a number of
// cells.
func (p *page) tableRows(s *goquery.Selection, cells int) []tableRow {
	var out []tableRow
	s.Find("tr:not(:has(.top_font))").Each(func(i int, tr *goquery.Selection) {
		r := tableRow{cells: tr.ChildrenFiltered("td")}
		if n := r.cells.Length(); n != cells {
			p.fail("table row %d has %d cells instead of %d", i+1, n, cells)
			return
		}
		tr.Find("[onclick]").Each(func(_ int, b *goquery.Selection) {
			if m := deleteClickRe.FindStringSubmatch(b.AttrOr("onclick", "")); m != nil {
				r.id = m[1]
			}
		})
		if r.id == "" {
			p.fail("table row %d has no delete button", i+1)
			return
		}
		out = append(out, r)
	})
	return out
}

// activeIcon reports whether the icon in a cell shows an active item.
func (p *page) activeIcon(cell *goquery.Selection) bool {
	src, ok := cell.Find("img").Attr("src")
	if !ok {
		p.fail("status icon not found")
	}
	return iconOn(src)
}

// iconOn reports whether a status icon shows an active item.
func iconOn(src string) bool { return strings.Contains(src, "active_on") }

// clean collapses whitespace, including the non-breaking spaces of the pages.
func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

func mac(s string) string { return strings.ToLower(s) }

// optionalAddr returns the zero Addr for blanks and the unspecified address,
// which the router shows when an interface has none.
func optionalAddr(s string) netip.Addr {
	a, err := netip.ParseAddr(s)
	if err != nil || a.IsUnspecified() {
		return netip.Addr{}
	}
	return a
}

var uptimeRe = regexp.MustCompile(`(\d+)\s*(day|hour|minute|second)`)

// parseUptime reads "8 days: 13 hours: 27 minutes: 42 seconds".
func parseUptime(s string) int64 {
	unit := map[string]int64{"day": 86400, "hour": 3600, "minute": 60, "second": 1}
	var total int64
	for _, m := range uptimeRe.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		total += n * unit[m[2]]
	}
	return total
}
