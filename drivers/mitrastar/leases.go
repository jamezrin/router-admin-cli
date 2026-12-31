package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	leasesPage     = "staticDHCP.cgi"
	leaseListPage  = "dhcp_static_list.cgi"
	leaseAddDialog = "staticDHCP_add.cgi?addFlag=1"
)

func (d device) leases(ctx context.Context) ([]router.StaticLease, error) {
	p, err := d.page(ctx, leaseListPage)
	if err != nil {
		return nil, err
	}
	if !p.has("StaticDHCP_MACAddr_text") {
		p.fail("static lease table not found")
	}
	var out []router.StaticLease
	for i := 1; p.has(fmt.Sprintf("StaticDHCP_MACAddr_value_%d", i)); i++ {
		icon := p.attr(fmt.Sprintf("StaticDHCP_Status_icon_%d", i), "src")
		out = append(out, router.StaticLease{
			ID:      strconv.Itoa(i),
			MAC:     mac(p.text(fmt.Sprintf("StaticDHCP_MACAddr_value_%d", i))),
			IP:      p.addr("static lease", p.text(fmt.Sprintf("StaticDHCP_IPAddr_value_%d", i))),
			Enabled: iconOn(icon),
		})
	}
	if rows := p.doc.Find("tr").Length() - 1; p.err == nil && rows != len(out) {
		p.fail("read %d static leases out of %d", len(out), rows)
	}
	return out, p.err
}

// leaseEditor implements router.Editor.
type leaseEditor struct{ writer }

func (l leaseEditor) Limits(context.Context) (any, error) {
	return router.ListLimits{MaxItems: l.profile.maxLeases}, nil
}

func (l leaseEditor) List(ctx context.Context) ([]router.StaticLease, error) { return l.leases(ctx) }

func (l leaseEditor) Check(ctx context.Context, e router.Edit[router.StaticLease]) error {
	_, err := l.prepare(ctx, e)
	return err
}

func (l leaseEditor) Apply(ctx context.Context, e router.Edit[router.StaticLease]) error {
	form, err := l.prepare(ctx, e)
	if err != nil {
		return err
	}
	return l.post(ctx, "/cgi-bin/"+leasesPage, form)
}

// prepare reads the current leases, checks e against them and returns the form
// that writes it.
func (l leaseEditor) prepare(ctx context.Context, e router.Edit[router.StaticLease]) (url.Values, error) {
	leases, err := l.leases(ctx)
	if err != nil {
		return nil, err
	}
	if e.Before == nil && e.After == nil {
		return nil, errEmptyEdit
	}
	if e.Before != nil {
		found := false
		for _, x := range leases {
			found = found || x == *e.Before
		}
		if !found {
			return nil, router.ErrStale
		}
	}
	if e.After == nil {
		return url.Values{"addFlag": {"0"}, "editFlag": {"0"}, "delnum": {e.Before.ID}}, nil
	}

	// The dialog has the limits that the page enforces.
	p, err := l.page(ctx, leaseAddDialog)
	if err != nil {
		return nil, err
	}
	if err := checkLease(p, leases, e, l.profile.maxLeases); err != nil {
		return nil, err
	}
	form := url.Values{
		"addFlag":  {"0"},
		"editFlag": {"1"},
		"editNum":  {""},
		"delnum":   {"NULL"},
		"active":   {bit(e.After.Enabled)},
		"IpAddr":   {e.After.IP.String()},
		"MACAddr":  {strings.ToUpper(e.After.MAC)},
	}
	if e.Before != nil {
		form.Set("editNum", e.Before.ID)
		return form, nil
	}
	form.Set("addFlag", "1")
	form.Set("editFlag", "0")
	form.Set("emptyEntry", p.input("emptyEntry"))
	return form, p.err
}

func checkLease(p *page, leases []router.StaticLease, e router.Edit[router.StaticLease], max int) error {
	a := *e.After
	hw, err := net.ParseMAC(a.MAC)
	if err != nil || len(hw) != 6 || hw.String() != a.MAC {
		return fmt.Errorf("%q is not a MAC address like 01:23:45:67:89:ab", a.MAC)
	}
	if hw[0]&1 != 0 || hw.String() == "00:00:00:00:00:00" {
		return fmt.Errorf("%s does not identify a single device", a.MAC)
	}
	if a.Name != "" {
		return errors.New("leases have no name on this router")
	}
	if e.Before == nil && len(leases) >= max {
		return fmt.Errorf("the router already has %d static leases, its maximum", max)
	}
	gateway := p.addr("uiViewIPAddr", p.input("uiViewIPAddr"))
	first := p.addr("tmpStartIp", p.input("tmpStartIp"))
	last := lastAddr(first, p.atoi("tmpPoolCount", p.input("tmpPoolCount")))
	if p.err != nil {
		return p.err
	}
	if !a.IP.Is4() || a.IP.Less(first) || last.Less(a.IP) {
		return fmt.Errorf("the address must be in the router's DHCP range, %s - %s", first, last)
	}
	if a.IP == gateway {
		return errors.New("the address belongs to the router itself")
	}
	for _, x := range leases {
		if e.Before != nil && x.ID == e.Before.ID {
			continue
		}
		if x.MAC == a.MAC {
			return fmt.Errorf("%s already has a lease, for %s", x.MAC, x.IP)
		}
		if x.IP == a.IP {
			return fmt.Errorf("%s is already reserved for %s", x.IP, x.MAC)
		}
	}
	return nil
}

func (d device) staticDHCP(ctx context.Context) (router.StaticDHCP, error) {
	p, err := d.page(ctx, leasesPage)
	if err != nil {
		return router.StaticDHCP{}, err
	}
	return router.StaticDHCP{Enabled: p.checked("staticCheckbox")}, p.err
}

// staticDHCPSwitch implements router.Setting.
type staticDHCPSwitch struct{ writer }

func (s staticDHCPSwitch) Get(ctx context.Context) (router.StaticDHCP, error) {
	return s.staticDHCP(ctx)
}

func (s staticDHCPSwitch) Check(ctx context.Context, e router.Edit[router.StaticDHCP]) error {
	if e.Before == nil || e.After == nil {
		return errEmptyEdit
	}
	now, err := s.staticDHCP(ctx)
	if err == nil && now != *e.Before {
		err = router.ErrStale
	}
	return err
}

func (s staticDHCPSwitch) Apply(ctx context.Context, e router.Edit[router.StaticDHCP]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+leasesPage, url.Values{
		"staticDhcpEnable": {bit(e.After.Enabled)},
		"delnum":           {"NULL"},
	})
}

func bit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// lastAddr returns the end of a range of size addresses.
func lastAddr(first netip.Addr, size int) netip.Addr {
	for i := 1; i < size && first.IsValid(); i++ {
		first = first.Next()
	}
	return first
}
