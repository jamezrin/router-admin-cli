package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

// lanSettings implements router.Setting.
type lanSettings struct{ writer }

var _ router.Impacter[router.Edit[router.LAN]] = lanSettings{}

func (s lanSettings) Get(ctx context.Context) (router.LAN, error) {
	f, err := s.lanSetup(ctx)
	if err != nil {
		return router.LAN{}, err
	}
	return f.lan()
}

func (s lanSettings) Check(ctx context.Context, e router.Edit[router.LAN]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s lanSettings) Apply(ctx context.Context, e router.Edit[router.LAN]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+lanSetupPage, form)
}

func (s lanSettings) prepare(ctx context.Context, e router.Edit[router.LAN]) (url.Values, error) {
	return editForm(ctx, e, s.lanSetup, lanForm.lan, (*lanForm).setLAN)
}

// form is a page that is always saved whole.
type form interface {
	check() error
	values() url.Values
}

// editForm reads a form, checks an edit of the part of it that get returns and
// set changes, and returns what to post.
func editForm[T any, F form](ctx context.Context, e router.Edit[T], read func(context.Context) (F, error), get func(F) (T, error), set func(f *F, before, after T) error) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	f, err := read(ctx)
	if err != nil {
		return nil, err
	}
	now, err := get(f)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(now, *e.Before) {
		return nil, router.ErrStale
	}
	if err := set(&f, *e.Before, *e.After); err != nil {
		return nil, err
	}
	if err := f.check(); err != nil {
		return nil, err
	}
	return f.values(), nil
}

func (s lanSettings) Impact(_ context.Context, e router.Edit[router.LAN]) (router.Impact, error) {
	b, a := *e.Before, *e.After
	switch {
	case a.IP != b.IP:
		return router.Impact{
			Warning:   fmt.Sprintf("the router moves to %s, and devices, this one included, have no connection until they get an address in %s. Static leases and port rules may stop working until you change them too", a.IP, a.Prefix().Masked()),
			Lockout:   true,
			Reconnect: &router.Reconnect{Address: a.IP},
		}, nil
	case b.DHCP && !a.DHCP && !a.Relay.IsValid():
		return router.Impact{
			Warning: "devices lose their connection when their address expires, unless it is set by hand on them",
			Lockout: true,
		}, nil
	case a.Relay != b.Relay && a.Relay.IsValid():
		return router.Impact{
			Warning: fmt.Sprintf("devices will depend on the DHCP server at %s to get an address", a.Relay),
			Lockout: true,
		}, nil
	case a.Netmask != b.Netmask:
		return router.Impact{
			Warning: "devices may have no connection until they get the new netmask",
			Lockout: true,
		}, nil
	}
	if b.DHCP && a.DHCP && (a.PoolStart != b.PoolStart || a.PoolEnd != b.PoolEnd) {
		return router.Impact{Warning: "the router may drop the static leases when the DHCP range changes: check them afterwards"}, nil
	}
	return router.Impact{}, nil
}

func (f lanForm) lan() (router.LAN, error) {
	net := prefix(f.ip, f.mask)
	l := router.LAN{IP: net.Addr(), Netmask: router.Netmask(net.Bits()), DHCP: f.dhcp == dhcpServer}
	switch f.dhcp {
	case dhcpOff:
	case dhcpRelay:
		l.Relay = optionalAddr(f.relay)
	case dhcpServer:
		start, err := netip.ParseAddr(f.start)
		size, err2 := strconv.Atoi(f.size)
		lease, err3 := strconv.Atoi(f.lease)
		if err := errors.Join(err, err2, err3); err != nil {
			return l, fmt.Errorf("%s: DHCP range or lease time not recognised: %w", lanSetupPage, err)
		}
		l.PoolStart, l.PoolEnd = start, lastAddr(start, size)
		l.LeaseTime = router.Duration(time.Duration(lease) * time.Second)
		if l.DNSMode = f.dnsMode(); l.DNSMode == "" {
			return l, fmt.Errorf("%s: DNS servers not recognised", lanSetupPage)
		}
		for _, s := range f.dns {
			if a := optionalAddr(s.manual); s.mode == dnsManual && a.IsValid() {
				l.DNS = append(l.DNS, a)
			}
		}
	default:
		return l, fmt.Errorf("%s: DHCP mode not recognised", lanSetupPage)
	}
	return l, nil
}

// The page has a mode for each of the two DNS servers. These are the ones that
// setLAN writes. A second server that is off does not make a mode mixed.
var dnsModes = map[router.DNSMode][2]string{
	router.DNSISP:    {dnsISP, dnsISP},
	router.DNSRouter: {dnsProxy, dnsNone},
	router.DNSNone:   {dnsNone, dnsNone},
}

func (f lanForm) dnsMode() router.DNSMode {
	a, b := f.dns[0].mode, f.dns[1].mode
	names := map[string]router.DNSMode{
		dnsISP: router.DNSISP, dnsManual: router.DNSManual, dnsProxy: router.DNSRouter, dnsNone: router.DNSNone,
	}
	switch {
	case names[a] == "" || names[b] == "":
		return ""
	case a == b || b == dnsNone:
		return names[a]
	}
	return router.DNSMixed
}

func (f *lanForm) setLAN(before, after router.LAN) error {
	if after.IP != before.IP || after.Netmask != before.Netmask {
		if err := f.move(after); err != nil {
			return err
		}
	}
	if !after.DHCP && (after.PoolStart.IsValid() || after.PoolEnd.IsValid() || after.LeaseTime != 0 || after.DNSMode != "" || len(after.DNS) > 0) {
		return errors.New("the DHCP range, lease time and DNS servers need the DHCP server on")
	}
	switch {
	case after.DHCP && after.Relay.IsValid():
		return errors.New("the router can give addresses or relay requests, not both")
	case after.Relay.IsValid():
		f.dhcp, f.relay = dhcpRelay, after.Relay.String()
		return nil
	case !after.DHCP:
		f.dhcp = dhcpOff
		return nil
	}
	f.dhcp = dhcpServer
	size, err := rangeSize(after.PoolStart, after.PoolEnd)
	if err != nil {
		return fmt.Errorf("the DHCP range: %w", err)
	}
	f.start, f.size = after.PoolStart.String(), strconv.Itoa(size)
	lease := time.Duration(after.LeaseTime)
	if lease%time.Second != 0 {
		return errors.New("the lease time must be in whole seconds")
	}
	f.lease = strconv.FormatInt(int64(lease/time.Second), 10)
	return f.setDNS(before, after)
}

func rangeSize(first, last netip.Addr) (int, error) {
	if !first.Is4() || !last.Is4() {
		return 0, errors.New("it needs the first and last IPv4 addresses")
	}
	a, b := first.As4(), last.As4()
	if [3]byte(a[:3]) != [3]byte(b[:3]) {
		return 0, errors.New("only the last number of the first and last addresses may differ")
	}
	if b[3] < a[3] {
		return 0, fmt.Errorf("%s is after %s", first, last)
	}
	return int(b[3]) - int(a[3]) + 1, nil
}

func (f *lanForm) setDNS(before, after router.LAN) error {
	if after.DNSMode == before.DNSMode && slices.Equal(after.DNS, before.DNS) {
		return nil
	}
	if after.DNSMode == router.DNSManual {
		if n := len(after.DNS); n < 1 || n > 2 {
			return errors.New("the router takes one or two DNS servers")
		}
		f.dns[0].mode, f.dns[1].mode = dnsManual, dnsNone
		f.dns[0].manual = after.DNS[0].String()
		if len(after.DNS) == 2 {
			f.dns[1].mode, f.dns[1].manual = dnsManual, after.DNS[1].String()
		}
		return nil
	}
	modes, ok := dnsModes[after.DNSMode]
	if !ok {
		return fmt.Errorf("the DNS mode cannot be changed to %q", after.DNSMode)
	}
	if len(after.DNS) > 0 {
		return fmt.Errorf("DNS servers need the mode %q", router.DNSManual)
	}
	f.dns[0].mode, f.dns[1].mode = modes[0], modes[1]
	return nil
}

// move changes the address and netmask of the router and, like the page, moves
// the conditional pools with it.
func (f *lanForm) move(after router.LAN) error {
	from, to := prefix(f.ip, f.mask), after.Prefix()
	if !after.IP.Is4() || router.Netmask(max(to.Bits(), 0)) != after.Netmask {
		return errors.New("the router needs an IPv4 address and a netmask such as 255.255.255.0")
	}
	for i := range f.pools {
		p := &f.pools[i]
		if gateway, err := netip.ParseAddr(p.gateway); err != nil || gateway != from.Addr() {
			continue // not a pool of this network
		}
		for _, s := range []*string{&p.start, &p.end} {
			a, err := netip.ParseAddr(*s)
			if err != nil && !p.active {
				continue
			}
			moved, ok := router.MoveAddr(a, from, to)
			if !ok && p.active {
				return fmt.Errorf("conditional pool %d, %s - %s, does not fit in %s: change it first", i+1, p.start, p.end, to.Masked())
			}
			*s = moved.String()
		}
		p.gateway, p.mask = after.IP.String(), after.Netmask.String()
	}
	f.ip, f.mask = after.IP.String(), after.Netmask.String()
	return nil
}
