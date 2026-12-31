package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	macFiltersPage    = "IP_MAC_Filter.cgi"
	macFilterListPage = "ipMacFilterList.cgi"
	lanInterface      = "br0"
)

var (
	filterModes = map[string]router.FilterMode{
		"0": router.FilterOff,
		"1": router.FilterDeny,
		"2": router.FilterAllow,
	}
	filterDirections = map[string]router.FilterDirection{
		"Incoming": router.FilterIn,
		"Outgoing": router.FilterOut,
		"All":      router.FilterBoth,
	}
)

// macFilterTable is the state needed to read and check MAC filters.
type macFilterTable struct {
	mode    router.FilterMode
	filters []router.MACFilter
	// own is the address of the computer that is asking.
	own        string
	slots      []string // the ids a filter may have
	interfaces []filterInterface
}

// filterInterface is an interface as the router calls it, and as it shows it.
type filterInterface struct{ value, name string }

// macFilterTable reads the MAC filters. The page also has code to filter by IP
// address, but this firmware leaves that part out.
func (d device) macFilterTable(ctx context.Context) (t macFilterTable, err error) {
	p, err := d.page(ctx, macFiltersPage)
	if err != nil {
		return t, err
	}
	mode, _ := p.doc.Find("#Rule_Type_selection option[selected]").Attr("value")
	var ok bool
	if t.mode, ok = filterModes[mode]; !ok {
		p.fail("filter mode not found")
	}
	t.own = mac(p.jsVar("login_HostMac"))
	p.doc.Find("#Ipv4Filter_RuleIndexSEL option").Each(func(_ int, o *goquery.Selection) {
		t.slots = append(t.slots, o.AttrOr("value", ""))
	})
	if len(t.slots) == 0 {
		p.fail("filter positions not found")
	}
	values, names := strings.Split(p.jsVar("wanIntf_value"), ","), strings.Split(p.jsVar("wanIntf_text"), ",")
	if len(values) != len(names) {
		p.fail("interfaces without a name")
	}
	if p.err != nil {
		return t, p.err
	}
	t.interfaces = []filterInterface{{lanInterface, "LAN"}}
	for i, v := range values {
		if v != "" {
			t.interfaces = append(t.interfaces, filterInterface{v, names[i]})
		}
	}

	if p, err = d.page(ctx, macFilterListPage); err != nil {
		return t, err
	}
	if !p.has("Ipv4Filter_MAC_Addr_Text") {
		p.fail("list of MAC filters not found")
	}
	p.doc.Find("#filter_table tr").Slice(1, goquery.ToEnd).Each(func(_ int, row *goquery.Selection) {
		cells := row.Find("td").Map(func(_ int, c *goquery.Selection) string { return clean(c.Text()) })
		if len(cells) != 5 {
			p.fail("MAC filter has %d fields instead of 5", len(cells))
			return
		}
		direction, ok := filterDirections[cells[3]]
		if !ok || t.interfaceName(cells[2]) == "" || (cells[1] != "Yes" && cells[1] != "No") || !slices.Contains(t.slots, cells[0]) {
			p.fail("unreadable MAC filter %q", cells)
		}
		t.filters = append(t.filters, router.MACFilter{
			ID:        cells[0],
			Enabled:   cells[1] == "Yes",
			Interface: t.interfaceName(cells[2]),
			Direction: direction,
			MAC:       mac(cells[4]),
		})
	})
	return t, p.err
}

// interfaceName returns the name of an interface, which the list may show in
// either way, or nothing if it is unknown.
func (t macFilterTable) interfaceName(s string) string {
	for _, i := range t.interfaces {
		if s == i.value || s == i.name {
			return i.name
		}
	}
	return ""
}

// blocksOwn reports whether the computer that is asking would lose access.
func (t macFilterTable) blocksOwn() bool {
	listed := func(directions ...router.FilterDirection) bool {
		return slices.ContainsFunc(t.filters, func(f router.MACFilter) bool {
			return f.Enabled && f.MAC == t.own && f.Interface == t.interfaceName(lanInterface) && slices.Contains(directions, f.Direction)
		})
	}
	switch t.mode {
	case router.FilterDeny:
		return listed(router.FilterIn, router.FilterOut, router.FilterBoth)
	case router.FilterAllow:
		return !listed(router.FilterIn, router.FilterBoth)
	}
	return false
}

// check refuses a table that shuts out its own user. The router's page also
// does so for allow lists. Blocking oneself explicitly is a lockout instead.
func (t macFilterTable) check() error {
	if t.mode == router.FilterAllow && t.blocksOwn() {
		return fmt.Errorf("only the devices listed are allowed, so there must be an enabled filter for this computer, %s, on %s and incoming or both directions",
			t.own, t.interfaceName(lanInterface))
	}
	return nil
}

func (t macFilterTable) impact() router.Impact {
	if !t.blocksOwn() {
		return router.Impact{}
	}
	return router.Impact{Warning: fmt.Sprintf("the router will block this computer, %s", t.own), Lockout: true}
}

// form writes a filter, and with it the mode: there is no other way to set it.
func (t macFilterTable) form(f router.MACFilter) url.Values {
	form := t.position(f)
	form.Set("RuleTypeChange", "1")
	form.Set("RuleActiveRDO_H", yesOrNo(f.Enabled))
	form.Set("DirectionSEL", keyOf(filterDirections, f.Direction))
	for _, i := range t.interfaces {
		if i.name == f.Interface {
			form.Set("InterfaceSEL", i.value)
		}
	}
	return form
}

// position has the fields that writing and removing a filter share.
func (t macFilterTable) position(f router.MACFilter) url.Values {
	return url.Values{
		"HiddenRuleTypeIndex": {f.ID},
		"RuleIndexSEL":        {f.ID},
		"RuleTypeSEL":         {keyOf(filterModes, t.mode)},
		"MacAddrTXT":          {strings.ToUpper(f.MAC)},
	}
}

func keyOf[V comparable](m map[string]V, v V) string {
	for k, x := range m {
		if x == v {
			return k
		}
	}
	return ""
}

// macFilterEditor implements router.Editor.
type macFilterEditor struct{ writer }

var _ router.Impacter[router.Edit[router.MACFilter]] = macFilterEditor{}

func (m macFilterEditor) Limits(ctx context.Context) (any, error) {
	t, err := m.macFilterTable(ctx)
	if err != nil {
		return nil, err
	}
	l := router.MACFilterLimits{ListLimits: router.ListLimits{MaxItems: len(t.slots)}}
	for _, i := range t.interfaces {
		l.Interfaces = append(l.Interfaces, i.name)
	}
	return l, nil
}

func (m macFilterEditor) List(ctx context.Context) ([]router.MACFilter, error) {
	t, err := m.macFilterTable(ctx)
	return t.filters, err
}

func (m macFilterEditor) Check(ctx context.Context, e router.Edit[router.MACFilter]) error {
	_, _, err := m.prepare(ctx, e)
	return err
}

func (m macFilterEditor) Impact(ctx context.Context, e router.Edit[router.MACFilter]) (router.Impact, error) {
	_, after, err := m.prepare(ctx, e)
	if err != nil {
		return router.Impact{}, err
	}
	return after.impact(), nil
}

func (m macFilterEditor) Apply(ctx context.Context, e router.Edit[router.MACFilter]) error {
	form, _, err := m.prepare(ctx, e)
	if err != nil {
		return err
	}
	return m.post(ctx, "/cgi-bin/"+macFiltersPage, form)
}

// prepare reads the current filters, checks e against them and returns the form
// that writes it, and the table that results.
func (m macFilterEditor) prepare(ctx context.Context, e router.Edit[router.MACFilter]) (url.Values, macFilterTable, error) {
	t, err := m.macFilterTable(ctx)
	if err != nil {
		return nil, t, err
	}
	if e.Before == nil && e.After == nil {
		return nil, t, errEmptyEdit
	}
	at := len(t.filters)
	if e.Before != nil {
		if at = slices.Index(t.filters, *e.Before); at < 0 {
			return nil, t, router.ErrStale
		}
		t.filters = slices.Delete(t.filters, at, at+1)
	}
	if e.After == nil {
		form := t.position(*e.Before)
		form.Set("RuleTypeChange", "2")
		return form, t, t.check()
	}

	a := *e.After
	if err := t.checkFilter(a); err != nil {
		return nil, t, err
	}
	if e.Before != nil {
		a.ID = e.Before.ID
	} else if a.ID = t.freeSlot(); a.ID == "" {
		return nil, t, fmt.Errorf("the router already has %d MAC filters, its maximum", len(t.slots))
	}
	t.filters = slices.Insert(t.filters, at, a)
	return t.form(a), t, t.check()
}

func (t macFilterTable) freeSlot() string {
	for _, s := range t.slots {
		if !slices.ContainsFunc(t.filters, func(f router.MACFilter) bool { return f.ID == s }) {
			return s
		}
	}
	return ""
}

// checkFilter checks a against the filters that will remain.
func (t macFilterTable) checkFilter(a router.MACFilter) error {
	if err := checkDeviceMAC(a.MAC); err != nil {
		return err
	}
	if keyOf(filterDirections, a.Direction) == "" {
		return fmt.Errorf("unknown direction %q", a.Direction)
	}
	var names []string
	for _, i := range t.interfaces {
		names = append(names, i.name)
	}
	if !slices.Contains(names, a.Interface) {
		return fmt.Errorf("unknown interface %q: the router has %s", a.Interface, strings.Join(names, ", "))
	}
	for _, f := range t.filters {
		if f.MAC == a.MAC && f.Interface == a.Interface && f.Direction == a.Direction {
			return fmt.Errorf("filter %s is the same", f.ID)
		}
	}
	return nil
}

// checkDeviceMAC reports addresses that are not of a single device or not in
// the usual form.
func checkDeviceMAC(s string) error {
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 || hw.String() != s {
		return fmt.Errorf("%q is not a MAC address like 01:23:45:67:89:ab", s)
	}
	if hw[0]&1 != 0 || s == "00:00:00:00:00:00" {
		return fmt.Errorf("%s does not identify a single device", s)
	}
	return nil
}

// macFilterMode implements router.Setting.
type macFilterMode struct{ writer }

var _ router.Impacter[router.Edit[router.MACFilterMode]] = macFilterMode{}

func (m macFilterMode) Get(ctx context.Context) (router.MACFilterMode, error) {
	t, err := m.macFilterTable(ctx)
	return router.MACFilterMode{Mode: t.mode}, err
}

func (m macFilterMode) Check(ctx context.Context, e router.Edit[router.MACFilterMode]) error {
	_, err := m.prepare(ctx, e)
	return err
}

func (m macFilterMode) Impact(ctx context.Context, e router.Edit[router.MACFilterMode]) (router.Impact, error) {
	after, err := m.prepare(ctx, e)
	if err != nil {
		return router.Impact{}, err
	}
	i := after.impact()
	switch {
	case after.mode == router.FilterAllow:
		i.Warning = "every device that is not in the list loses access, including those that connect later"
	case after.mode == router.FilterOff:
		i.Warning = "the devices that the filters block now will have access"
	}
	return i, nil
}

func (m macFilterMode) Apply(ctx context.Context, e router.Edit[router.MACFilterMode]) error {
	after, err := m.prepare(ctx, e)
	if err != nil {
		return err
	}
	return m.post(ctx, "/cgi-bin/"+macFiltersPage, after.form(after.filters[0]))
}

// prepare returns the table that results from e.
func (m macFilterMode) prepare(ctx context.Context, e router.Edit[router.MACFilterMode]) (macFilterTable, error) {
	t, err := m.macFilterTable(ctx)
	switch {
	case err != nil:
		return t, err
	case e.Before == nil || e.After == nil:
		return t, errEmptyEdit
	case e.Before.Mode != t.mode:
		return t, router.ErrStale
	case keyOf(filterModes, e.After.Mode) == "":
		return t, fmt.Errorf("unknown filter mode %q", e.After.Mode)
	case len(t.filters) == 0:
		return t, errors.New("this router only takes the mode together with a filter: add one first")
	}
	t.mode = e.After.Mode
	return t, t.check()
}
