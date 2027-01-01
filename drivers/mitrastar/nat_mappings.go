package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	mappingsPage     = "NAT_AddrMapping.cgi"
	mappingAddDialog = "addrMap_add.cgi"
	maxMappings      = 16
	mappingSets      = 8
)

// mappingType says how many addresses there are on each side of a mapping.
type mappingType string

const (
	oneToOne   mappingType = "one-to-one"
	manyToOne  mappingType = "many-to-one"
	manyToMany mappingType = "many-to-many"
	oneToMany  mappingType = "one-to-many"
)

// mappingTypes are in the order of the values of the form.
var mappingTypes = []struct {
	name  mappingType
	label string // in the list, which differs from that of the dialog
	// The page ignores the end of a side with a single address.
	localRange, globalRange bool
}{
	{oneToOne, "1-1", false, false},
	{manyToOne, "M-1", true, false},
	{manyToMany, "M-M", true, true},
	{oneToMany, "1-M", false, true},
}

// addressMapping translates local addresses to global ones, for connections in
// "Full Feature" NAT mode that use its set.
type addressMapping struct {
	// ID is assigned by the router and may change when other mappings do.
	ID          string      `json:"id"`
	Set         int         `json:"set" help:"from 1 to 8, chosen by each connection"`
	Type        mappingType `json:"type" enum:"one-to-one,many-to-one,many-to-many,one-to-many"`
	LocalStart  netip.Addr  `json:"local_start"`
	LocalEnd    netip.Addr  `json:"local_end,omitzero" help:"only for many local addresses"`
	GlobalStart netip.Addr  `json:"global_start"`
	GlobalEnd   netip.Addr  `json:"global_end,omitzero" help:"only for many global addresses"`
}

func (m addressMapping) WithoutID() addressMapping {
	m.ID = ""
	return m
}

// mappings reads a table with these cells: number, set, local start and end,
// global start and end, type and buttons.
func (d device) mappings(ctx context.Context) ([]addressMapping, error) {
	p, err := d.page(ctx, mappingsPage)
	if err != nil {
		return nil, err
	}
	if !p.has("NAT_AddrMap_Type_text") {
		p.fail("address mapping table not found")
	}
	var out []addressMapping
	for _, r := range p.tableRows(p.byID("IpAddrMap_list"), 8) {
		m := addressMapping{
			ID:          r.id,
			Set:         p.atoi("mapping set", r.text(1)),
			LocalStart:  p.addr("local start", r.text(2)),
			GlobalStart: p.addr("global start", r.text(4)),
		}
		for _, t := range mappingTypes {
			if t.label != r.text(6) {
				continue
			}
			m.Type = t.name
			if t.localRange {
				m.LocalEnd = p.addr("local end", r.text(3))
			}
			if t.globalRange {
				m.GlobalEnd = p.addr("global end", r.text(5))
			}
		}
		if m.Type == "" {
			p.fail("unknown mapping type %q", r.text(6))
		}
		out = append(out, m)
	}
	return out, p.err
}

// mappingEditor implements router.Editor.
type mappingEditor struct{ writer }

func (m mappingEditor) Limits(context.Context) (any, error) {
	return router.ListLimits{MaxItems: maxMappings}, nil
}

func (m mappingEditor) List(ctx context.Context) ([]addressMapping, error) { return m.mappings(ctx) }

func (m mappingEditor) Check(ctx context.Context, e router.Edit[addressMapping]) error {
	_, err := m.prepare(ctx, e)
	return err
}

func (m mappingEditor) Apply(ctx context.Context, e router.Edit[addressMapping]) error {
	form, err := m.prepare(ctx, e)
	if err != nil {
		return err
	}
	return m.post(ctx, "/cgi-bin/"+mappingsPage, form)
}

// prepare reads the current mappings, checks e against them and returns the
// form that writes it.
func (m mappingEditor) prepare(ctx context.Context, e router.Edit[addressMapping]) (url.Values, error) {
	all, err := m.mappings(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkCurrent(all, e); err != nil {
		return nil, err
	}
	switch {
	case e.After == nil:
		return url.Values{"delnum": {e.Before.ID}}, nil
	case e.Before != nil:
		// The dialog does not submit which mapping it edits.
		return nil, errors.New("this router cannot edit an address mapping: remove it and add another")
	case len(all) >= maxMappings:
		return nil, fmt.Errorf("the router already has %d address mappings, its maximum", maxMappings)
	}
	form, err := mappingForm(*e.After)
	if err != nil {
		return nil, err
	}
	p, err := m.page(ctx, mappingAddDialog)
	if err != nil {
		return nil, err
	}
	form.Set("add_flag", p.input("add_flag"))
	return form, p.err
}

// mappingForm checks m like the router's page does and returns its fields.
func mappingForm(m addressMapping) (url.Values, error) {
	if m.Set < 1 || m.Set > mappingSets {
		return nil, fmt.Errorf("the set must be from 1 to %d", mappingSets)
	}
	for i, t := range mappingTypes {
		if t.name != m.Type {
			continue
		}
		localEnd, err := mappingEnd("local", m.LocalStart, m.LocalEnd, t.localRange)
		if err != nil {
			return nil, err
		}
		globalEnd, err := mappingEnd("global", m.GlobalStart, m.GlobalEnd, t.globalRange)
		if err != nil {
			return nil, err
		}
		return url.Values{
			"EditFlag":      {"1"},
			"RULETYPE":      {strconv.Itoa(i)},
			"LOCALSTARTIP":  {m.LocalStart.String()},
			"LOCALENDIP":    {localEnd.String()},
			"PUBLICSTARTIP": {m.GlobalStart.String()},
			"PUBLICENDIP":   {globalEnd.String()},
			"SetIndex":      {strconv.Itoa(m.Set)},
		}, nil
	}
	return nil, fmt.Errorf("unknown mapping type %q", m.Type)
}

// mappingEnd checks the addresses of one side of a mapping and returns what to
// submit as its end.
func mappingEnd(side string, start, end netip.Addr, ranged bool) (netip.Addr, error) {
	if !mappable(start) {
		return end, fmt.Errorf("the %s start is not a valid IPv4 address", side)
	}
	switch {
	case !ranged && end.IsValid():
		return end, fmt.Errorf("this type of mapping has a single %s address", side)
	case !ranged:
		return netip.IPv4Unspecified(), nil
	case !mappable(end):
		return end, fmt.Errorf("the %s end is not a valid IPv4 address", side)
	case end.Less(start):
		return end, fmt.Errorf("the %s end is before its start", side)
	}
	return end, nil
}

func mappable(ip netip.Addr) bool {
	if !ip.Is4() {
		return false
	}
	b := ip.As4()
	return b[0] != 0 && b[0] != 127 && b[0] <= 223 && b[3] != 255
}
