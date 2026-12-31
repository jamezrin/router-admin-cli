package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
)

// lanSetupPage holds the LAN, DHCP, conditional pool, multicast and RIP
// settings in one form. Every feature that changes one of them reads the whole
// form, changes it and sends it whole.
const lanSetupPage = "lanSetup.cgi"

// Values of dhcpTypeRadio.
const (
	dhcpOff    = "0"
	dhcpServer = "1"
	dhcpRelay  = "2"
)

const (
	noAddr       = "0.0.0.0"
	yes, no      = "Yes", "No"
	bridgedRoute = "IP_Bridged"
)

// lanForm has the values of the page as text, so that those that this package
// does not understand are kept.
type lanForm struct {
	vc           string // lan_VC, which the page sends back
	ip, mask     string
	alias        netip.Prefix // not valid if it is off
	defaultRoute string

	rip, ripDirection       string
	multicast               string
	igmpSnooping, igmpLeave bool

	dhcp        string
	start, size string
	lease       string
	dns         [2]lanDNS
	relay       string

	pools [2]lanPool
}

// lanDNS is one of the DNS servers that devices get.
type lanDNS struct {
	mode   string // of the dnsModes
	manual string
	isp    string // the current one of the internet connection
}

const (
	dnsISP    = "0"
	dnsManual = "1"
	dnsProxy  = "2"
	dnsNone   = "3"
)

// lanPool is a range for the devices that send some vendor id.
type lanPool struct {
	active                    bool
	start, end, mask, gateway string
	dns                       [2]string
	followsDNS                [2]bool // the page gives it the DNS server of the LAN
	vendor, match, exclude    string
	// Options are text encoded in base64.
	option77On, option240On     bool
	option77, option240, attrID string
}

var (
	yesRe    = regexp.MustCompile(`if\s*\("([^"]*)" == "Yes"\)`)
	base64Re = regexp.MustCompile(`base64\.decode\("([^"]*)"\)`)
	attrIDRe = regexp.MustCompile(`option240attrid(?:_2)?\.value\s*=\s*"([^"]*)"`)
	ispDNSRe = regexp.MustCompile(`var tmp\s*=\s*"([^"]*)"`)
)

func (d device) lanSetup(ctx context.Context) (lanForm, error) {
	p, err := d.page(ctx, lanSetupPage)
	if err != nil {
		return lanForm{}, err
	}
	f := lanForm{
		vc:           p.input("lan_VC"),
		ip:           p.input("uiViewIPAddr"),
		mask:         p.input("uiViewNetMask"),
		defaultRoute: p.input("defaultRoute_isp"),
		rip:          p.selectValue("lan_RIP"),
		ripDirection: p.selectValue("lan_RIP_Dir"),
		multicast:    p.selectValue("lan_Multicast"),
		igmpSnooping: p.radioValue("igmp_snoop_act") == yes,
		igmpLeave:    p.radioValue("igmp_quickleave_act") == yes,
		dhcp:         p.radioValue("dhcpTypeRadio"),
		start:        p.input("StartIp"),
		size:         p.input("PoolSize"),
		lease:        p.input("dhcp_LeaseTime"),
		relay:        p.input("ServerIp"),
	}
	if !prefix(f.ip, f.mask).IsValid() {
		p.fail("the router's address was not recognised")
	}
	if p.input("LanAliasEnable_H") == yes {
		f.alias = prefix(p.input("uiViewAliasIPAddr"), p.input("uiViewAliasNetMask"))
	}
	for i, name := range []string{"PrimaryDns", "SecondDns"} {
		script := p.jsFunc([]string{"doDNSTypeChangeFirst", "doDNSTypeChangeSecond"}[i])
		f.dns[i] = lanDNS{
			mode:   p.selectValue(fmt.Sprintf("MLG_DNSServer%d_LANSetup", i+1)),
			manual: p.input(name),
			isp:    p.matches(script, ispDNSRe, 1, "DNS server of the internet connection")[0],
		}
	}

	script77, script240 := p.jsFunc("getDhcpOption77"), p.jsFunc("getDhcpOption240")
	on77, text77 := p.matches(script77, yesRe, 2, "option 77"), p.matches(script77, base64Re, 2, "option 77")
	on240, text240 := p.matches(script240, yesRe, 2, "option 240"), p.matches(script240, base64Re, 2, "option 240")
	attrIDs := p.matches(script240, attrIDRe, 2, "option 240")
	for i, n := range []string{"", "2"} {
		pool := &f.pools[i]
		*pool = lanPool{
			active:      p.radioValue("dhcpConSer"+n+"TypeRadio") == "1",
			start:       p.input("ConSer" + n + "Start"),
			end:         p.input("ConSer" + n + "End"),
			mask:        p.input("ConSer" + n + "SubnetMask"),
			gateway:     p.input("ConSer" + n + "Gateway"),
			vendor:      p.input("ConSer" + n + "Opt60"),
			match:       p.radioValue("ConSer" + n + "Opt60Type"),
			exclude:     p.radioValue("ConSer" + n + "VendorIdExRadio"),
			option77On:  on77[i] == yes,
			option77:    text77[i],
			option240On: on240[i] == yes,
			option240:   text240[i],
			attrID:      attrIDs[i],
		}
		for j := range pool.dns {
			name := fmt.Sprintf("ConSer%sDNS%d", n, j+1)
			pool.dns[j], pool.followsDNS[j] = p.input(name), p.isDisabled(name)
		}
	}
	return f, p.err
}

// address is what the page sends for a DNS server.
func (s lanDNS) address(f lanForm) string {
	switch s.mode {
	case dnsManual:
		return s.manual
	case dnsProxy:
		return f.ip
	case dnsISP:
		if a := optionalAddr(s.isp); a.IsValid() {
			return a.String()
		}
	}
	return noAddr
}

// values is the form that the page sends to save f, also when little of it
// changed. It blanks what is turned off.
func (f lanForm) values() url.Values {
	v := url.Values{
		"lanFlag":                 {"0"},
		"lan_VC":                  {f.vc},
		"dhcpFlag":                {"0"},
		"uiViewIPAddr":            {f.ip},
		"uiViewNetMask":           {f.mask},
		"lan_RIP":                 {f.rip},
		"lan_RIP_Dir":             {f.ripDirection},
		"igmp_snoop_act_h":        {bit(f.igmpSnooping)},
		"igmp_quickleave_act_h":   {bit(f.igmpLeave)},
		"lan_Multicast":           {f.multicast},
		"dhcpTypeRadio":           {f.dhcp},
		"StartIp":                 {noAddr},
		"PoolSize":                {"0"},
		"CommitFirwall":           {"0"},
		"dhcp_LeaseTime":          {"0"},
		"PrimaryDns":              {noAddr},
		"SecondDns":               {noAddr},
		"ServerIp":                {"0"},
		"MLG_DNSServer1_LANSetup": {f.dns[0].mode},
		"MLG_DNSServer2_LANSetup": {f.dns[1].mode},
	}
	dns := [2]string{f.dns[0].address(f), f.dns[1].address(f)}
	switch f.dhcp {
	case dhcpServer:
		v.Set("StartIp", f.start)
		v.Set("PoolSize", f.size)
		v.Set("dhcp_LeaseTime", f.lease)
		v.Set("PrimaryDns", dns[0])
		v.Set("SecondDns", dns[1])
	case dhcpRelay:
		v.Set("ServerIp", f.relay)
	}
	f.pools[0].addTo(v, "", "", dns)
	f.pools[1].addTo(v, "2", "_2", dns)
	return v
}

// addTo adds a pool to v. Some names have the number of the pool in the middle,
// n, and others at the end.
func (p lanPool) addTo(v url.Values, n, suffix string, dns [2]string) {
	set := func(name, value string) { v.Set("conser"+n+name, value) }
	for i := range dns {
		if !p.followsDNS[i] {
			dns[i] = p.dns[i]
		}
	}
	v.Set("dhcpConSer"+n+"Active", yesOrNo(p.active))
	if p.active {
		set("Start", p.start)
		set("End", p.end)
		set("SubMask", p.mask)
		set("Gateway", p.gateway)
		set("DNS1", dns[0])
		set("DNS2", dns[1])
		set("Otp60", p.vendor)
		v.Set("dhcpOption77Active"+suffix, yesOrNo(p.option77On))
		set("Otp77", p.option77)
	} else {
		for _, name := range []string{"Start", "End", "SubMask", "Gateway", "DNS1", "DNS2"} {
			set(name, noAddr)
		}
		set("Otp60", "0")
	}
	set("Otp60Type", p.match)
	set("VendorIdEx", p.exclude)
	v.Set("dhcpOption240Active"+suffix, yesOrNo(p.option240On))
	v.Set("dhcpOption240Tag"+suffix, "240")
	v.Set("dhcpOption240Value"+suffix, p.option240)
	v.Set("option240attrid"+suffix, p.attrID)
}

// check has the rules of the page's script for the whole form.
func (f lanForm) check() error {
	lan := prefix(f.ip, f.mask)
	if !lan.IsValid() || lan.Bits() < 8 || lan.Bits() > 30 {
		return fmt.Errorf("%s with the netmask %s is not a usable network", f.ip, f.mask)
	}
	if err := checkHost(lan.Addr(), lan); err != nil {
		return fmt.Errorf("the router's address: %w", err)
	}
	if f.alias.IsValid() && f.alias.Overlaps(lan) {
		return fmt.Errorf("the alias of the router, %s, is in the same network", f.alias)
	}

	var main addrRange
	switch f.dhcp {
	case dhcpOff:
	case dhcpServer:
		start, err := netip.ParseAddr(f.start)
		if err != nil {
			return errors.New("the DHCP range has no start")
		}
		size, err := strconv.Atoi(f.size)
		if err != nil || size < 1 || size > 254 {
			return errors.New("the DHCP range must have between 1 and 254 addresses")
		}
		main = addrRange{start, lastAddr(start, size)}
		if err := f.checkRange(main); err != nil {
			return fmt.Errorf("the DHCP range: %w", err)
		}
		if n, err := strconv.Atoi(f.lease); err != nil || n < 1 || n > 999999 {
			return errors.New("the lease time must be between 1 and 999999 seconds")
		}
		for _, s := range f.dns {
			if a, err := netip.ParseAddr(s.manual); s.mode == dnsManual && (err != nil || !a.Is4()) {
				return fmt.Errorf("the DNS server %q is not an IPv4 address", s.manual)
			}
		}
	case dhcpRelay:
		if a, err := netip.ParseAddr(f.relay); err != nil || !a.Is4() || a.IsUnspecified() {
			return errors.New("relaying DHCP needs the IPv4 address of a server")
		}
		if f.defaultRoute == bridgedRoute {
			return errors.New("the router cannot relay DHCP while its internet connection is a bridge")
		}
	default:
		return fmt.Errorf("unknown DHCP mode %q", f.dhcp)
	}

	var ranges [2]addrRange
	for i, p := range f.pools {
		if !p.active {
			continue
		}
		r, err := f.checkPool(p)
		if err == nil && main.overlaps(r) {
			err = fmt.Errorf("it overlaps the DHCP range, %s", main)
		}
		if err != nil {
			return fmt.Errorf("conditional pool %d: %w", i+1, err)
		}
		ranges[i] = r
	}
	if f.pools[0].active && f.pools[1].active {
		if ranges[0].overlaps(ranges[1]) {
			return errors.New("the two conditional pools overlap")
		}
		if f.pools[0].vendor == f.pools[1].vendor {
			return errors.New("the two conditional pools have the same vendor id")
		}
	}
	return nil
}

func (f lanForm) checkPool(p lanPool) (r addrRange, err error) {
	if r.first, err = netip.ParseAddr(p.start); err != nil {
		return r, errors.New("it has no start")
	}
	if r.last, err = netip.ParseAddr(p.end); err != nil {
		return r, errors.New("it has no end")
	}
	net := prefix(p.gateway, p.mask)
	if !net.IsValid() {
		return r, errors.New("its gateway and netmask are not valid")
	}
	if err := checkHost(net.Addr(), net); err != nil {
		return r, fmt.Errorf("its gateway: %w", err)
	}
	if !net.Contains(r.first) || !net.Contains(r.last) {
		return r, fmt.Errorf("it is not in the network of its gateway, %s", net.Masked())
	}
	if r.first == net.Addr() {
		return r, errors.New("it starts at its gateway")
	}
	return r, f.checkRange(r)
}

// checkRange checks a range of addresses to give to devices.
func (f lanForm) checkRange(r addrRange) error {
	lan := prefix(f.ip, f.mask)
	net := lan
	if f.alias.IsValid() && f.alias.Contains(r.first) {
		net = f.alias
	}
	for _, a := range []netip.Addr{r.first, r.last} {
		if !net.Contains(a) {
			return fmt.Errorf("%s is not in the local network, %s", a, net.Masked())
		}
		if err := checkHost(a, net); err != nil {
			return err
		}
	}
	if r.last.Less(r.first) {
		return fmt.Errorf("%s is after %s", r.first, r.last)
	}
	if a, b := r.first.As4(), r.last.As4(); [3]byte(a[:3]) != [3]byte(b[:3]) {
		return errors.New("only the last number of the first and last addresses may differ")
	}
	if r.contains(net.Addr()) {
		return fmt.Errorf("it contains the router's address, %s", net.Addr())
	}
	return nil
}

// checkHost checks that a can belong to a device of net.
func checkHost(a netip.Addr, net netip.Prefix) error {
	b := a.As4()
	edge := a == net.Masked().Addr() || !net.Contains(a.Next()) // network or broadcast
	if edge || b[0] == 0 || b[0] == 127 || b[0] > 223 || b[3] == 0 || b[3] == 255 {
		return fmt.Errorf("%s is not the address of a device", a)
	}
	return nil
}

// addrRange is an inclusive range. The zero value is empty.
type addrRange struct{ first, last netip.Addr }

func (r addrRange) contains(a netip.Addr) bool {
	return r.first.IsValid() && !a.Less(r.first) && !r.last.Less(a)
}

func (r addrRange) overlaps(o addrRange) bool {
	return o.first.IsValid() && (r.contains(o.first) || o.contains(r.first) && r.first.IsValid())
}

func (r addrRange) String() string { return r.first.String() + " - " + r.last.String() }
