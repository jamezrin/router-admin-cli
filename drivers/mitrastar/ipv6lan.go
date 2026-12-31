package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const ipv6LANPage = "ipv6LanSetup.cgi"

// ipv6Form is the page, always sent whole. What this package does not
// understand is sent as it was: the flags of the announcements that are hidden
// in this firmware, the order of DNS queries and the attempts to detect
// duplicates, among others.
type ipv6Form struct {
	url.Values
	defaultWAN string // the connection that gives the prefix, unless it is static
}

// Fields that are sent with the value in the page. The page's script computes
// the others when it loads.
var ipv6Inputs = []string{
	"isIPv6Supported", "uiViewIPv6Addr", "uiViewIPv6Prefix", "identifer_input", "IPv6LanULAAddr", "getRadvdMode",
	"getDhcpv6Mode", "DelegateStaticRAMOFlag_H", "StaticIPv6Addr", "IPv6PrefixLen", "IPv6PreferredTime",
	"IPv6ValidLifeTime", "AdvSendAdvert", "AdvIntervalOpt", "AdvCurHopLimit", "AdvDefaultLifetime", "AdvReachableTime",
	"AdvRetransTimer", "AdvLinkMTU", "RAMOFlagMode", "AdvManagedFlag", "AdvOtherConfigFlag", "DAD_Transmits",
	"MinRtrAdvInterval", "MaxRtrAdvInterval", "IPv6Enable", "IPv6globalenable", "Ipv6linklocalenable", "Refreshtime",
	"uiViewIPv6PrefixRadvd", "uiViewIPv6PrefixLenRadvd", "uiPreferredLifetimeRadvd", "uiValidLifetimeRadvd",
	"Address_Pool_start", "Address_Pool_end", "dhcp6sModeFlag", "uiViewIPv6DHCPPrefix", "uiPreferredLifetimeDHCP6",
	"uiValidLifetimeDHCP6", "uiPrimaryDNSDHCP6", "uiSecondaryDNSDHCP6", "uiViewIPv6DHCPPrefixLen",
}

// Values of IPv6ULAType. With the first one, the page makes up an address.
const (
	ulaAuto   = "0"
	ulaManual = "1"
	ulaNone   = "2"
)

// ipv6DNSModes are the values of dhcp6sModeFlag, while the server gives DNS
// servers.
var ipv6DNSModes = map[string]router.DNSMode{"0": router.DNSRouter, "1": router.DNSISP, "2": router.DNSManual}

var (
	wanIndexRe = regexp.MustCompile(`var PrefixPVCselecttmp\s*=\s*"(\d*)"`)
	wanCountRe = regexp.MustCompile(`var ip6wan_num\s*=\s*(\d+)`)
	wanNamesRe = regexp.MustCompile(`var IP6WanIfname\s*=\s*new Array\(([^)]*)\)`)
	jsStringRe = regexp.MustCompile(`"([^"]*)"`)
)

func (d device) ipv6Form(ctx context.Context) (ipv6Form, error) {
	p, err := d.page(ctx, ipv6LANPage)
	if err != nil {
		return ipv6Form{}, err
	}
	v := url.Values{"action": {"1"}, "getRadvdEnable": {"1"}}
	for _, name := range ipv6Inputs {
		v.Set(name, p.input(name))
	}
	v.Set("linklocal_type_H", bit(p.radioValue("linklocal_type") == yes))
	v.Set("rs_identifer_H", bit(p.radioValue("rs_identifer") == yes))
	v.Set("IPv6ULAType", p.radioValue("IPv6ULAType"))
	v.Set("IPv6LanAddrAssignModeFlag_H", p.selectValue("IPv6LanAddrAssignModeFlag"))
	v.Set("IPv6LanDNSAssignModeFlag_H", p.selectValue("IPv6LanDNSAssignModeFlag"))
	v.Set("IPv6LanDNSQueryModeFlag_H", p.selectValue("IPv6LanDNSQueryModeFlag"))
	v.Set("AdvDefaultPreference", p.selectValue("AdvDefaultPreference"))
	v.Set("DecrementLifetimes", advFlag(p.checkbox("MLG_IPv6Lan_DecrementLifetime_chk")))
	v.Set("MTUDelegateStaticFlag_H", p.radioValue("MTUDelegateStaticFlag"))
	v.Set("LinkMTUMode", v.Get("MTUDelegateStaticFlag_H"))
	v.Set("dhcp6sEnableRadio", p.radioValue("dhcp6sEnableRadio"))
	v.Set("dhcp6sEnableFlag", v.Get("dhcp6sEnableRadio"))
	v.Set("dhcp6sModeRadio", v.Get("dhcp6sModeFlag"))
	if s := p.radioValue("DelegateStaticRAMOFlag"); s != "" {
		v.Set("DelegateStaticRAMOFlag_H", s)
		v.Set("RAMOFlagMode", s)
	}
	v.Set("LanDelegateStaticFlag_H", v.Get("getRadvdMode"))
	if v.Get("getRadvdMode") != v.Get("getDhcpv6Mode") {
		p.fail("the source of the prefix was not recognised")
	}

	script := p.jsFunc("addAttend")
	index := p.atoi("the connection of the prefix", p.matches(script, wanIndexRe, 1, "connection of the prefix")[0])
	count := p.atoi("the number of connections", p.matches(script, wanCountRe, 1, "number of connections")[0])
	var names []string
	for _, m := range jsStringRe.FindAllStringSubmatch(p.matches(script, wanNamesRe, 1, "names of the connections")[0], -1) {
		names = append(names, m[1])
	}
	if p.err != nil {
		return ipv6Form{}, p.err
	}
	names = names[:min(count, len(names))]
	f := ipv6Form{Values: v}
	// The browser cannot choose a connection that is not in the list.
	if s := p.input("defaultRoute_isp"); slices.Contains(names, s) {
		f.defaultWAN = s
	}
	switch {
	case v.Get("LanDelegateStaticFlag_H") == "0":
		v.Set("PrefixPVCselect", f.defaultWAN)
	case index < len(names):
		v.Set("PrefixPVCselect", names[index])
	case len(names) > 0:
		v.Set("PrefixPVCselect", names[0])
	default:
		v.Set("PrefixPVCselect", "")
	}
	return f, p.err
}

func (f ipv6Form) values() url.Values { return f.Values }

func (f ipv6Form) lan() (router.LANIPv6, error) {
	r := ipv6Reader{f: f}
	l := router.LANIPv6{
		Enabled: r.oneOf("IPv6Enable", "0", "1") == "1",
		DHCP: router.DHCPv6{
			Enabled:   r.oneOf("dhcp6sEnableFlag", "0", "1") == "1",
			Stateful:  r.oneOf("IPv6LanAddrAssignModeFlag_H", "0", "1") == "1",
			PoolStart: optionalAddr(f.Get("Address_Pool_start")),
			PoolEnd:   optionalAddr(f.Get("Address_Pool_end")),
			DNSMode:   router.DNSNone,
			Refresh:   r.duration("Refreshtime", time.Second),
		},
		Advertisements: router.RouterAdvertisements{
			Enabled:       r.oneOf("AdvSendAdvert", "on", "off") == "on",
			Lifetime:      r.duration("AdvDefaultLifetime", time.Second),
			MinInterval:   r.duration("MinRtrAdvInterval", time.Second),
			MaxInterval:   r.duration("MaxRtrAdvInterval", time.Second),
			HopLimit:      int(r.number("AdvCurHopLimit")),
			Preference:    router.RouterPreference(r.oneOf("AdvDefaultPreference", "low", "medium", "high")),
			ReachableTime: r.duration("AdvReachableTime", time.Millisecond),
			RetransTimer:  r.duration("AdvRetransTimer", time.Millisecond),
		},
	}
	if l.DHCP.Stateful && (!l.DHCP.PoolStart.IsValid() || !l.DHCP.PoolEnd.IsValid()) {
		r.fail("Address_Pool_start")
	}
	if f.Get("linklocal_type_H") == "1" {
		l.LinkLocal = r.addr("uiViewIPv6Addr")
	}
	if f.Get("rs_identifer_H") == "1" {
		id, err := parseInterfaceID(f.Get("identifer_input"))
		if err != nil {
			r.fail("identifer_input")
		}
		l.InterfaceID = id
	}
	if r.oneOf("IPv6ULAType", ulaAuto, ulaManual, ulaNone) != ulaNone {
		l.UniqueLocal = optionalAddr(f.Get("IPv6LanULAAddr"))
	}
	if r.oneOf("LanDelegateStaticFlag_H", "0", "1") == "1" {
		l.StaticPrefix = netip.PrefixFrom(r.addr("StaticIPv6Addr"), int(min(r.number("IPv6PrefixLen"), 128)))
		l.PreferredLifetime = r.duration("IPv6PreferredTime", time.Second)
		l.ValidLifetime = r.duration("IPv6ValidLifeTime", time.Second)
	}
	mode := ipv6DNSModes[r.oneOf("dhcp6sModeFlag", "0", "1", "2")]
	if r.oneOf("IPv6LanDNSAssignModeFlag_H", "0", "1") == "1" {
		l.DHCP.DNSMode = mode
		if mode == router.DNSManual {
			l.DHCP.DNS = []netip.Addr{r.addr("uiPrimaryDNSDHCP6")}
			if a := optionalAddr(f.Get("uiSecondaryDNSDHCP6")); a.IsValid() {
				l.DHCP.DNS = append(l.DHCP.DNS, a)
			}
		}
	}
	if r.oneOf("MTUDelegateStaticFlag_H", "0", "1") == "1" {
		l.Advertisements.MTU = int(r.number("AdvLinkMTU"))
	}
	return l, r.err
}

// ipv6Reader keeps the first field that it could not read.
type ipv6Reader struct {
	f   ipv6Form
	err error
}

func (r *ipv6Reader) fail(name string) {
	if r.err == nil {
		r.err = fmt.Errorf("%s: field %s not recognised (the firmware may have changed)", ipv6LANPage, name)
	}
}

func (r *ipv6Reader) oneOf(name string, values ...string) string {
	s := r.f.Get(name)
	if !slices.Contains(values, s) {
		r.fail(name)
	}
	return s
}

func (r *ipv6Reader) number(name string) uint64 {
	n, err := strconv.ParseUint(r.f.Get(name), 10, 32)
	if err != nil {
		r.fail(name)
	}
	return n
}

func (r *ipv6Reader) duration(name string, unit time.Duration) router.Duration {
	return router.Duration(time.Duration(r.number(name)) * unit)
}

func (r *ipv6Reader) addr(name string) netip.Addr {
	a, err := netip.ParseAddr(r.f.Get(name))
	if err != nil {
		r.fail(name)
	}
	return a
}

// setLAN changes only the fields that differ, so that the rest is sent as it
// was read.
func (f *ipv6Form) setLAN(before, after router.LANIPv6) error {
	if err := checkIPv6LAN(before, after); err != nil {
		return err
	}
	set := f.Set
	set("IPv6Enable", bit(after.Enabled))
	if after.LinkLocal != before.LinkLocal {
		set("linklocal_type_H", bit(after.LinkLocal.IsValid()))
		if after.LinkLocal.IsValid() {
			set("uiViewIPv6Addr", after.LinkLocal.String())
		}
	}
	if after.InterfaceID != before.InterfaceID {
		set("rs_identifer_H", bit(after.InterfaceID.IsValid()))
		if after.InterfaceID.IsValid() {
			set("identifer_input", strings.Join(lowHalf(after.InterfaceID), ":"))
		}
	}
	if after.UniqueLocal != before.UniqueLocal {
		if after.UniqueLocal.IsValid() {
			set("IPv6ULAType", ulaManual)
			set("IPv6LanULAAddr", after.UniqueLocal.String())
		} else {
			set("IPv6ULAType", ulaNone)
			set("IPv6LanULAAddr", "")
		}
	}
	if static := after.StaticPrefix.IsValid(); static != before.StaticPrefix.IsValid() {
		for _, name := range []string{"LanDelegateStaticFlag_H", "getRadvdMode", "getDhcpv6Mode"} {
			set(name, bit(static))
		}
		if !static {
			set("PrefixPVCselect", f.defaultWAN)
		}
	}
	if after.StaticPrefix.IsValid() {
		if after.StaticPrefix != before.StaticPrefix {
			set("StaticIPv6Addr", prefixText(after.StaticPrefix.Addr()))
			set("IPv6PrefixLen", strconv.Itoa(after.StaticPrefix.Bits()))
		}
		set("IPv6PreferredTime", count(after.PreferredLifetime, time.Second))
		set("IPv6ValidLifeTime", count(after.ValidLifetime, time.Second))
	}
	f.setDHCP(before.DHCP, after.DHCP)

	a := after.Advertisements
	set("AdvSendAdvert", advFlag(a.Enabled))
	set("AdvDefaultLifetime", count(a.Lifetime, time.Second))
	set("MinRtrAdvInterval", count(a.MinInterval, time.Second))
	set("MaxRtrAdvInterval", count(a.MaxInterval, time.Second))
	set("AdvCurHopLimit", strconv.Itoa(a.HopLimit))
	set("AdvDefaultPreference", string(a.Preference))
	set("AdvReachableTime", count(a.ReachableTime, time.Millisecond))
	set("AdvRetransTimer", count(a.RetransTimer, time.Millisecond))
	set("MTUDelegateStaticFlag_H", bit(a.MTU != 0))
	set("LinkMTUMode", bit(a.MTU != 0))
	if a.MTU != 0 {
		set("AdvLinkMTU", strconv.Itoa(a.MTU))
	}
	return nil
}

func (f *ipv6Form) setDHCP(before, after router.DHCPv6) {
	f.Set("dhcp6sEnableFlag", bit(after.Enabled))
	f.Set("dhcp6sEnableRadio", bit(after.Enabled))
	f.Set("IPv6LanAddrAssignModeFlag_H", bit(after.Stateful))
	if after.PoolStart != before.PoolStart {
		f.Set("Address_Pool_start", suffixText(after.PoolStart))
	}
	if after.PoolEnd != before.PoolEnd {
		f.Set("Address_Pool_end", suffixText(after.PoolEnd))
	}
	f.Set("Refreshtime", count(after.Refresh, time.Second))
	if after.DNSMode == before.DNSMode && slices.Equal(after.DNS, before.DNS) {
		return
	}
	f.Set("IPv6LanDNSAssignModeFlag_H", bit(after.DNSMode != router.DNSNone))
	for value, mode := range ipv6DNSModes {
		if mode == after.DNSMode {
			f.Set("dhcp6sModeFlag", value)
			f.Set("dhcp6sModeRadio", value)
		}
	}
	if after.DNSMode == router.DNSManual {
		f.Set("uiPrimaryDNSDHCP6", after.DNS[0].String())
		f.Set("uiSecondaryDNSDHCP6", "")
		if len(after.DNS) == 2 {
			f.Set("uiSecondaryDNSDHCP6", after.DNS[1].String())
		}
	}
}

// check is the form interface's. checkIPv6LAN has the rules, but the page also
// refuses to save anything without a pool.
func (f ipv6Form) check() error {
	if !optionalAddr(f.Get("Address_Pool_start")).IsValid() || !optionalAddr(f.Get("Address_Pool_end")).IsValid() {
		return errors.New("the router needs the first and last addresses of the DHCPv6 pool, such as ::1000 and ::2000")
	}
	return nil
}

// checkIPv6LAN has the rules of the page's script, and some that it lacks.
func checkIPv6LAN(before, l router.LANIPv6) error {
	if a := l.LinkLocal; a.IsValid() && (!a.Is6() || !a.IsLinkLocalUnicast() || a.Zone() != "") {
		return fmt.Errorf("the link-local address %s must start with fe80", a)
	}
	if a := l.InterfaceID; a.IsValid() && !isSuffix(a) {
		return fmt.Errorf("the interface id %s must have only the second half of an address, such as ::1", a)
	}
	if a := l.UniqueLocal; a.IsValid() && (!a.Is6() || a.As16()[0] != 0xfd || a.Zone() != "") {
		return fmt.Errorf("the unique local address %s must start with fd", a)
	}
	if err := checkStaticPrefix(l); err != nil {
		return err
	}
	if err := checkDHCPv6(before.DHCP, l.DHCP); err != nil {
		return err
	}
	return checkAdvertisements(l.Advertisements)
}

func checkStaticPrefix(l router.LANIPv6) error {
	p := l.StaticPrefix
	if !p.IsValid() {
		if l.PreferredLifetime != 0 || l.ValidLifetime != 0 {
			return errors.New("lifetimes need a static prefix")
		}
		return nil
	}
	if !p.Addr().Is6() || !p.Addr().IsGlobalUnicast() || p.Bits() < 16 || p.Bits() > 64 || p != p.Masked() {
		return fmt.Errorf("the prefix %s must be a network such as 2001:db8:1::/64, with a size between 16 and 64", p)
	}
	for name, d := range map[string]router.Duration{"preferred": l.PreferredLifetime, "valid": l.ValidLifetime} {
		if err := inRange("the "+name+" lifetime", d, time.Second, 60, math.MaxUint32); err != nil {
			return err
		}
	}
	if l.PreferredLifetime >= l.ValidLifetime {
		return errors.New("the preferred lifetime must be shorter than the valid one")
	}
	return nil
}

func checkDHCPv6(before, d router.DHCPv6) error {
	if d.Stateful || d.PoolStart != before.PoolStart || d.PoolEnd != before.PoolEnd {
		if !isSuffix(d.PoolStart) || !isSuffix(d.PoolEnd) {
			return errors.New("the DHCPv6 pool needs only the second half of its first and last addresses, such as ::1000 and ::2000")
		}
		if d.PoolEnd.Less(d.PoolStart) {
			return fmt.Errorf("the DHCPv6 pool: %s is after %s", d.PoolStart, d.PoolEnd)
		}
	}
	switch d.DNSMode {
	case router.DNSManual:
		if len(d.DNS) < 1 || len(d.DNS) > 2 {
			return errors.New("the router takes one or two IPv6 DNS servers")
		}
	case router.DNSISP, router.DNSRouter, router.DNSNone:
		if len(d.DNS) > 0 {
			return fmt.Errorf("DNS servers need the mode %q", router.DNSManual)
		}
	default:
		return fmt.Errorf("the DNS mode cannot be %q", d.DNSMode)
	}
	for _, a := range d.DNS {
		if !a.Is6() || a.Is4In6() || a.IsUnspecified() || a.IsMulticast() || a.Zone() != "" {
			return fmt.Errorf("the DNS server %s is not an IPv6 address", a)
		}
	}
	return inRange("the refresh time", d.Refresh, time.Second, 600, 86400)
}

func checkAdvertisements(a router.RouterAdvertisements) error {
	if a.HopLimit < 0 || a.HopLimit > 255 {
		return errors.New("the hop limit must be between 0 and 255")
	}
	if a.MTU != 0 && (a.MTU < 1280 || a.MTU > 1500) {
		return errors.New("the MTU must be between 1280 and 1500, or 0 for that of the internet connection")
	}
	switch a.Preference {
	case router.PreferenceLow, router.PreferenceMedium, router.PreferenceHigh:
	default:
		return fmt.Errorf("the preference of the router cannot be %q", a.Preference)
	}
	var retrans error
	if a.RetransTimer != 0 {
		retrans = inRange("the retransmission timer, unless it is 0,", a.RetransTimer, time.Millisecond, 1000, math.MaxUint32)
	}
	return firstError(
		inRange("the lifetime of the router", a.Lifetime, time.Second, 0, 9000),
		inRange("the maximum interval", a.MaxInterval, time.Second, 4, 1800),
		// The page says 0.75 times the maximum, rounded down.
		inRange("the minimum interval", a.MinInterval, time.Second, 3, max(3, int64(time.Duration(a.MaxInterval)/time.Second)*3/4)),
		inRange("the reachable time", a.ReachableTime, time.Millisecond, 0, 3600000),
		retrans,
	)
}

// firstError returns the first error.
func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func inRange(what string, d router.Duration, unit time.Duration, low, high int64) error {
	n := int64(time.Duration(d) / unit)
	if time.Duration(d)%unit != 0 || n < low || n > high {
		return fmt.Errorf("%s must be between %s and %s, in steps of %s", what, time.Duration(low)*unit, time.Duration(high)*unit, unit)
	}
	return nil
}

func count(d router.Duration, unit time.Duration) string {
	return strconv.FormatInt(int64(time.Duration(d)/unit), 10)
}

func advFlag(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// isSuffix reports whether a has only the half that identifies a device.
func isSuffix(a netip.Addr) bool {
	return a.Is6() && a.Zone() == "" && !a.IsUnspecified() && [8]byte(a.AsSlice()[:8]) == [8]byte{}
}

// lowHalf returns the last four groups of an address.
func lowHalf(a netip.Addr) []string { return groups(a)[4:] }

func groups(a netip.Addr) []string {
	b := a.As16()
	out := make([]string, 8)
	for i := range out {
		out[i] = strconv.FormatUint(uint64(b[2*i])<<8|uint64(b[2*i+1]), 16)
	}
	return out
}

// suffixText writes ::1 or ::1:0:0:1, as the page takes neither ::1:0 with more
// groups than needed nor an address that ends in "::".
func suffixText(a netip.Addr) string {
	g := lowHalf(a)
	for len(g) > 1 && g[0] == "0" {
		g = g[1:]
	}
	return "::" + strings.Join(g, ":")
}

// prefixText writes up to four groups and "::", as the page wants.
func prefixText(a netip.Addr) string {
	g := groups(a)[:4]
	for len(g) > 1 && g[len(g)-1] == "0" {
		g = g[:len(g)-1]
	}
	return strings.Join(g, ":") + "::"
}

// parseInterfaceID reads the 64 bits that identify a device, which the page
// writes as 0:0:0:1 or ::1.
func parseInterfaceID(s string) (netip.Addr, error) {
	left, right, short := strings.Cut(s, "::")
	fields := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, ":")
	}
	g, tail := fields(left), fields(right)
	if short {
		for len(g)+len(tail) < 4 {
			g = append(g, "0")
		}
	}
	if g = append(g, tail...); len(g) != 4 {
		return netip.Addr{}, fmt.Errorf("%q is not an interface id", s)
	}
	return netip.ParseAddr("::" + strings.Join(g, ":"))
}

// ipv6Settings implements router.Setting.
type ipv6Settings struct{ writer }

var _ router.Impacter[router.Edit[router.LANIPv6]] = ipv6Settings{}

func (s ipv6Settings) Get(ctx context.Context) (router.LANIPv6, error) {
	f, err := s.ipv6Form(ctx)
	if err != nil {
		return router.LANIPv6{}, err
	}
	return f.lan()
}

func (s ipv6Settings) Check(ctx context.Context, e router.Edit[router.LANIPv6]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s ipv6Settings) Apply(ctx context.Context, e router.Edit[router.LANIPv6]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+ipv6LANPage, form)
}

func (s ipv6Settings) prepare(ctx context.Context, e router.Edit[router.LANIPv6]) (url.Values, error) {
	return editForm(ctx, e, s.ipv6Form, ipv6Form.lan, (*ipv6Form).setLAN)
}

func (ipv6Settings) Impact(_ context.Context, e router.Edit[router.LANIPv6]) (router.Impact, error) {
	b, a := *e.Before, *e.After
	switch {
	case b.Enabled && !a.Enabled:
		return router.Impact{Warning: "devices lose IPv6, and whatever they only reach with it"}, nil
	case b.Advertisements.Enabled && !a.Advertisements.Enabled:
		return router.Impact{Warning: "devices stop using the router for IPv6 when its last announcement expires"}, nil
	}
	return router.Impact{Warning: "IPv6 connections may be cut, and devices may have no IPv6 until they get their settings again"}, nil
}
