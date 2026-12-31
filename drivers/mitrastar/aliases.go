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

const aliasPage = "ipalias.cgi"

// aliasForm is the page of the only alias, and what it knows of the LAN.
type aliasForm struct {
	vc       string // lan_Alias_VC, which the page sends back
	ip, mask string
	enabled  bool
	lan      netip.Prefix
	pools    []addrRange // those that are on
}

func (d device) aliasForm(ctx context.Context) (aliasForm, error) {
	p, err := d.page(ctx, aliasPage)
	if err != nil {
		return aliasForm{}, err
	}
	f := aliasForm{
		vc:      p.input("lan_Alias_VC"),
		ip:      p.input("uiViewAliasIPAddr"),
		mask:    p.input("uiViewAliasNetMask"),
		enabled: p.radioValue("LAN_IP_Alias_Enable") == yes,
		lan:     prefix(p.input("uiViewIPAddr"), p.input("uiViewNetMask")),
	}
	if !f.lan.IsValid() {
		p.fail("the router's address was not recognised")
	}
	if f.enabled && !prefix(f.ip, f.mask).IsValid() {
		p.fail("the alias was not recognised")
	}
	if p.input("dhcpTypeRadio1") == "1" {
		start := p.addr("StartIp", p.input("StartIp"))
		size, err := strconv.Atoi(p.input("PoolSize"))
		if err != nil {
			p.fail("PoolSize is not a number")
		}
		if start.Is4() {
			f.pools = append(f.pools, addrRange{start, lastAddr(start, size)})
		}
	}
	for flag, name := range map[string]string{"option60Flag": "ConPool", "option60Flag_2": "ConPool2"} {
		if p.input(flag) == yes {
			f.pools = append(f.pools, addrRange{p.addr(name, p.input(name+"StartIp")), p.addr(name, p.input(name+"EndIp"))})
		}
	}
	return f, p.err
}

// aliases returns the alias, unless it is off and blank.
func (f aliasForm) aliases() []router.LANAlias {
	a := prefix(f.ip, f.mask)
	if !a.IsValid() || a.Addr().IsUnspecified() {
		return nil
	}
	return []router.LANAlias{{ID: "1", Address: a, Enabled: f.enabled}}
}

// aliasEditor implements router.Editor.
type aliasEditor struct{ writer }

var _ router.Impacter[router.Edit[router.LANAlias]] = aliasEditor{}

func (aliasEditor) Limits(context.Context) (any, error) { return router.ListLimits{MaxItems: 1}, nil }

func (ed aliasEditor) List(ctx context.Context) ([]router.LANAlias, error) {
	f, err := ed.aliasForm(ctx)
	return f.aliases(), err
}

func (ed aliasEditor) Check(ctx context.Context, e router.Edit[router.LANAlias]) error {
	_, err := ed.prepare(ctx, e)
	return err
}

func (ed aliasEditor) Apply(ctx context.Context, e router.Edit[router.LANAlias]) error {
	form, err := ed.prepare(ctx, e)
	if err != nil {
		return err
	}
	return ed.post(ctx, "/cgi-bin/"+aliasPage, form)
}

func (aliasEditor) Impact(_ context.Context, e router.Edit[router.LANAlias]) (router.Impact, error) {
	if e.Before == nil || !e.Before.Enabled || e.After != nil && *e.After == *e.Before {
		return router.Impact{}, nil
	}
	return router.Impact{
		Warning: fmt.Sprintf("devices that reach the router at %s, this one included if it does, lose their connection", e.Before.Address.Addr()),
		Lockout: true,
	}, nil
}

func (ed aliasEditor) prepare(ctx context.Context, e router.Edit[router.LANAlias]) (url.Values, error) {
	f, err := ed.aliasForm(ctx)
	if err != nil {
		return nil, err
	}
	now := f.aliases()
	switch {
	case e.Before == nil && e.After == nil:
		return nil, errEmptyEdit
	case e.Before != nil && (len(now) == 0 || now[0] != *e.Before):
		return nil, router.ErrStale
	case e.Before == nil && len(now) > 0:
		return nil, errors.New("the router has a single alias, which is already set")
	}
	f.ip, f.mask, f.enabled = "", "", false
	if a := e.After; a != nil {
		if err := checkAlias(a.Address, f.lan); err != nil {
			return nil, err
		}
		f.ip, f.mask, f.enabled = a.Address.Addr().String(), router.Netmask(a.Address.Bits()).String(), a.Enabled
	}
	for _, pool := range f.pools {
		inAlias := f.enabled && e.After.Address.Contains(pool.first) && e.After.Address.Contains(pool.last)
		if !inAlias && !(f.lan.Contains(pool.first) && f.lan.Contains(pool.last)) {
			return nil, fmt.Errorf("the DHCP range %s would be in no network of the router: change it first", pool)
		}
	}
	return url.Values{
		"aliasFlag":             {yes},
		"lan_Alias_VC":          {f.vc},
		"LAN_IP_Alias_Enable_H": {yesOrNo(f.enabled)},
		"uiViewAliasIPAddr":     {f.ip},
		"uiViewAliasNetMask":    {f.mask},
	}, nil
}

func checkAlias(a, lan netip.Prefix) error {
	if !a.IsValid() || !a.Addr().Is4() || a.Bits() < 8 || a.Bits() > 30 {
		return errors.New("an alias needs an IPv4 address with a network size, such as 192.168.2.1/24")
	}
	if err := checkHost(a.Addr(), a); err != nil {
		return err
	}
	if a.Overlaps(lan) {
		return fmt.Errorf("%s is in the main network of the router, %s", a, lan.Masked())
	}
	return nil
}
