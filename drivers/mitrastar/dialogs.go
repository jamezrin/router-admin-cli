package mitrastar

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

// dialogList is a list of the native interface: a table with a row per item, and
// a dialog that adds or edits one. Items are read from their dialogs, whose
// fields have names, and the table only tells which there are.
type dialogList[T router.Item[T]] struct {
	noun string
	max  int

	table  string // page
	header string // id of a cell in the header of the table
	// edit and remove are the JavaScript functions that the buttons of each row
	// call with the index of the item.
	edit, remove string

	dialog string // page that edits the item whose index is appended
	blank  string // page that adds an item
	target string // page that forms are sent to
	// delete is the form that removes an item. The index is added to indexField.
	delete     url.Values
	indexField string

	// idPrefix tells apart the ids of lists that are shown as one.
	idPrefix string

	// parse reads an item, without its id, from its dialog.
	parse func(p *page) T
	// position returns the place of an item, from 1. Nil if order is irrelevant.
	position func(p *page) int
	setID    func(v *T, id string)
	// form checks a change and returns what the dialog would send.
	form func(c dialogChange[T]) (url.Values, error)
	// checkRemove may refuse to remove an item. Optional.
	checkRemove func(table *page, x dialogItem[T]) error
}

// dialogItem is an item and the dialog it was read from.
type dialogItem[T any] struct {
	value  T
	index  int
	dialog *page
}

// dialogChange is an item to add or replace.
type dialogChange[T any] struct {
	before *dialogItem[T] // nil to add
	after  T
	others []T
	dialog *page
	place  int // in lists with an order, from 1
}

// dialogEditor implements router.Editor.
type dialogEditor[T router.Item[T]] struct {
	writer
	list dialogList[T]
}

func (d dialogEditor[T]) Limits(context.Context) (any, error) {
	return router.ListLimits{MaxItems: d.list.max}, nil
}

func (d dialogEditor[T]) List(ctx context.Context) ([]T, error) {
	items, _, err := d.items(ctx)
	if err != nil {
		return nil, err
	}
	var out []T
	for _, x := range items {
		out = append(out, x.value)
	}
	return out, nil
}

func (d dialogEditor[T]) Check(ctx context.Context, e router.Edit[T]) error {
	_, err := d.prepare(ctx, e)
	return err
}

func (d dialogEditor[T]) Apply(ctx context.Context, e router.Edit[T]) error {
	form, err := d.prepare(ctx, e)
	if err != nil {
		return err
	}
	return d.post(ctx, "/cgi-bin/"+d.list.target, form)
}

// items also returns the page with the table.
func (d dialogEditor[T]) items(ctx context.Context) ([]dialogItem[T], *page, error) {
	l := d.list
	table, err := d.page(ctx, l.table)
	if err != nil {
		return nil, nil, err
	}
	indexes := table.indexes(l.header, l.edit, l.remove)
	if table.err != nil {
		return nil, nil, table.err
	}
	var out []dialogItem[T]
	for _, i := range indexes {
		p, err := d.page(ctx, l.dialog+strconv.Itoa(i))
		if err != nil {
			return nil, nil, err
		}
		v := l.parse(p)
		if p.err != nil {
			return nil, nil, p.err
		}
		l.setID(&v, l.idPrefix+strconv.Itoa(i))
		out = append(out, dialogItem[T]{v, i, p})
	}
	if l.position == nil {
		return out, table, nil
	}
	slices.SortStableFunc(out, func(a, b dialogItem[T]) int { return cmp.Compare(l.position(a.dialog), l.position(b.dialog)) })
	for i, x := range out {
		if n := l.position(x.dialog); x.dialog.err == nil && n != i+1 {
			x.dialog.fail("%s number %d says it is number %d", l.noun, i+1, n)
		}
		if x.dialog.err != nil {
			return nil, nil, x.dialog.err
		}
	}
	return out, table, nil
}

// prepare reads the current items, checks e against them and returns the form
// that writes it.
func (d dialogEditor[T]) prepare(ctx context.Context, e router.Edit[T]) (url.Values, error) {
	l := d.list
	if e.Before == nil && e.After == nil {
		return nil, errEmptyEdit
	}
	items, table, err := d.items(ctx)
	if err != nil {
		return nil, err
	}
	c := dialogChange[T]{place: len(items) + 1}
	for i, x := range items {
		if e.Before != nil && x.value == *e.Before {
			c.before, c.dialog, c.place = &x, x.dialog, i+1
			continue
		}
		c.others = append(c.others, x.value)
	}
	if e.Before != nil && c.before == nil {
		return nil, router.ErrStale
	}
	if e.After == nil {
		if l.checkRemove != nil {
			if err := l.checkRemove(table, *c.before); err != nil {
				return nil, err
			}
		}
		form := url.Values{l.indexField: {strconv.Itoa(c.before.index)}}
		for k, v := range l.delete {
			form[k] = v
		}
		return form, nil
	}

	c.after = *e.After
	if e.At != nil {
		if *e.At < 0 || *e.At > len(c.others) {
			return nil, fmt.Errorf("position %d is not between 1 and %d", *e.At+1, len(c.others)+1)
		}
		c.place = *e.At + 1
	}
	if c.before == nil {
		if len(items) >= l.max {
			return nil, fmt.Errorf("the router already has %d %ss, its maximum", l.max, l.noun)
		}
		if c.dialog, err = d.page(ctx, l.blank); err != nil {
			return nil, err
		}
	}
	form, err := l.form(c)
	if c.dialog.err != nil {
		return nil, c.dialog.err
	}
	return form, err
}

// indexes returns the index of the item in each row of a table, which is what
// its buttons call the functions edit and remove with.
func (p *page) indexes(header, edit, remove string) []int {
	if !p.has(header) {
		p.fail("%s not found", header)
	}
	var out []int
	h := p.byID(header)
	h.Closest("table").Find("tr").NotSelection(h.Closest("tr")).Each(func(i int, tr *goquery.Selection) {
		a, okA := callIndex(tr, edit)
		b, okB := callIndex(tr, remove)
		if !okA || !okB || a != b || slices.Contains(out, a) {
			p.fail("row %d of the table cannot be recognised", i+1)
		}
		out = append(out, a)
	})
	return out
}

var callRe = regexp.MustCompile(`(\w+)\s*\(\s*['"]?(\d+)['"]?\s*[,)]`)

// callIndex returns the first argument of the only call to fn from a button or
// link in s.
func callIndex(s *goquery.Selection, fn string) (index int, ok bool) {
	calls := 0
	s.Find("[onclick], [href]").Each(func(_ int, el *goquery.Selection) {
		for _, m := range callRe.FindAllStringSubmatch(el.AttrOr("onclick", "")+" "+el.AttrOr("href", ""), -1) {
			if m[1] == fn {
				index, _ = strconv.Atoi(m[2])
				calls++
			}
		}
	})
	return index, calls == 1
}

// option is a choice in a list, with the name we give it.
type option struct {
	name, value string
	selected    bool
}

type options struct {
	what string
	page *page
	list []option
}

// options reads a list of choices. Name returns the name for the value and text
// of each. Without it, the names are the values.
func (p *page) options(id string, name func(value, text string) string) options {
	if !p.has(id) {
		p.fail("%s not found", id)
	}
	o := options{what: id, page: p}
	p.byID(id).Find("option").Each(func(_ int, s *goquery.Selection) {
		_, selected := s.Attr("selected")
		o.add(s.AttrOr("value", ""), clean(s.Text()), name, selected)
	})
	return o
}

func (o *options) add(value, text string, name func(value, text string) string, selected bool) {
	n := value
	if name != nil {
		n = name(value, text)
	}
	if n == "" || slices.ContainsFunc(o.list, func(x option) bool { return x.name == n || x.value == value }) {
		o.page.fail("%s has unclear options", o.what)
	}
	o.list = append(o.list, option{n, value, selected})
}

// selected returns the option that a browser would show. The router marks some
// defaults along with the real value, which comes later, and may not mark an
// only option.
func (o options) selected() option {
	for _, x := range slices.Backward(o.list) {
		if x.selected || len(o.list) == 1 {
			return x
		}
	}
	o.page.fail("%s has no option selected", o.what)
	return option{}
}

func (o options) names() string {
	names := make([]string, len(o.list))
	for i, x := range o.list {
		names[i] = x.name
	}
	return strings.Join(names, ", ")
}

// value returns the value of the option with a name.
func (o options) value(noun, name string) (string, error) {
	for _, x := range o.list {
		if x.name == name {
			return x.value, nil
		}
	}
	if len(o.list) == 0 {
		return "", fmt.Errorf("the router has no %s to choose", noun)
	}
	if name == "" {
		return "", fmt.Errorf("choose the %s: %s", noun, o.names())
	}
	return "", fmt.Errorf("the router has no %s %q: choose one of %s", noun, name, o.names())
}

var (
	// numberedRe matches the interfaces that are named by their number. The
	// text of WiFi ones is the SSID, which several may share.
	numberedRe = regexp.MustCompile(`\.(LANEthernetInterfaceConfig|WLANConfiguration)\.(\d+)$`)
	detailRe   = regexp.MustCompile(`\s*\([^()]*\)$`)
)

// textName names an option by its text.
func textName(_, text string) string { return text }

// interfaceName names an interface in the same way on all pages, which write
// them as "Internet", "Internet(ppp0)" and "Internet (GPON WAN)".
func interfaceName(value, text string) string {
	if m := numberedRe.FindStringSubmatch(value); m != nil {
		if m[1] == "WLANConfiguration" {
			return "WLAN" + m[2]
		}
		return "LAN" + m[2]
	}
	switch value {
	case "WAN", "LAN", "Local":
		return value
	case "AllWAN", "AllLAN", "AllWLAN":
		return strings.TrimPrefix(value, "All")
	}
	return detailRe.ReplaceAllString(text, "")
}

// kbps reads a speed whose unit is shown next to it. None means 0.
func (p *page) kbps(field, unit string) int {
	if !strings.Contains(strings.ToLower(p.text(unit)), "kbps") {
		p.fail("%s is not in kbps", field)
	}
	s := p.input(field)
	if s == "" {
		return 0
	}
	return p.atoi(field, s)
}

// formatKbps is the opposite of kbps.
func formatKbps(n int) (string, error) {
	switch {
	case n < 0:
		return "", fmt.Errorf("%d kbps is not a valid speed", n)
	case n == 0:
		return "", nil
	}
	return strconv.Itoa(n), nil
}
