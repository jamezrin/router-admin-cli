package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	tunnelPage = "ipTunnel.cgi"

	// noTunnelWAN is shown while the default WAN connection is down.
	noTunnelWAN = "NULL"
)

var (
	tunnelNameRe = regexp.MustCompile(`^[A-Za-z0-9 _.-]{0,64}$`)
	tunnelIPoERe = regexp.MustCompile(`var ipoe = (\d+);`)
	tunnelPPPRe  = regexp.MustCompile(`var ppp = (\d+);`)
)

// tunnelForm is the page and what is needed to check changes to it.
type tunnelForm struct {
	router.Tunnel
	formState
	wan  string
	ipoe bool // whether the default WAN connection is IPoE
}

func (d device) tunnelForm(ctx context.Context) (tunnelForm, error) {
	p, err := d.page(ctx, tunnelPage)
	if err != nil {
		return tunnelForm{}, err
	}
	f := tunnelForm{
		formState: p.formState(),
		wan:       p.text("ID_IPTunnel_AssociatedWanIfName"),
		ipoe:      p.find(tunnelIPoERe, "type of WAN") == "1" && p.find(tunnelPPPRe, "type of WAN") == "0",
	}
	yes := map[string]bool{"1": true, "0": false}
	t := router.Tunnel{
		Enabled: oneOf(f.formState, "Name_IPTunnel_Active_Radio", yes),
		Name:    f.get("Name_IPTunnel_TunnelName"),
	}
	switch f.get("Name_IPTunnel_Mode") {
	case "6in4":
		t.Type = oneOf(f.formState, "Name_6in4Tunnel_Mechanism", map[string]router.TunnelType{
			"6to4": router.Tunnel6to4, "IPv6RapidDeployment": router.Tunnel6rd,
		})
		if t.Type == router.Tunnel6to4 {
			break
		}
		if t.Automatic = oneOf(f.formState, "Name_6in4Tunnel_Dynamic", yes); t.Automatic {
			break
		}
		t.IPv4MaskLen = f.int("Name_6in4Tunnel_IPv4MaskLen")
		t.Prefix = netip.PrefixFrom(p.addr("prefix", f.get("Name_6in4Tunnel_Prefix")), f.int("Name_6in4Tunnel_Prefix_Length"))
		t.Relay = p.addr("relay", f.get("Name_6in4Tunnel_BorderRelayAddress"))
	case "4in6":
		t.Type = router.TunnelDSLite
		if t.Automatic = oneOf(f.formState, "Name_4in6Tunnel_Dynamic", yes); !t.Automatic {
			t.Remote = p.addr("remote address", f.get("Name_4in6_RemoteIpv6Address"))
		}
	default:
		p.fail("unknown tunnel mode")
	}
	f.Tunnel = t
	return f, p.err
}

func (d device) tunnelStatus(ctx context.Context) (router.TunnelStatus, error) {
	f, err := d.tunnelForm(ctx)
	if err != nil {
		return router.TunnelStatus{}, err
	}
	id := "ID_6in4Tunnel_ConnStatus"
	if f.Type == router.TunnelDSLite {
		id = "ID_4in6Tunnel_ConnStatus"
	}
	s := router.TunnelStatus{Up: f.page.text(id) == "Up"}
	if f.wan != noTunnelWAN {
		s.Interface = f.wan
	}
	return s, f.page.err
}

// tunnelSetting implements router.Setting.
type tunnelSetting struct{ writer }

func (s tunnelSetting) Get(ctx context.Context) (router.Tunnel, error) {
	f, err := s.tunnelForm(ctx)
	return f.Tunnel, err
}

func (s tunnelSetting) Check(ctx context.Context, e router.Edit[router.Tunnel]) error {
	_, err := s.prepare(ctx, e)
	return err
}

func (s tunnelSetting) Apply(ctx context.Context, e router.Edit[router.Tunnel]) error {
	form, err := s.prepare(ctx, e)
	if err != nil {
		return err
	}
	return s.post(ctx, "/cgi-bin/"+tunnelPage, form)
}

func (s tunnelSetting) prepare(ctx context.Context, e router.Edit[router.Tunnel]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errEmptyEdit
	}
	f, err := s.tunnelForm(ctx)
	if err != nil {
		return nil, err
	}
	if f.Tunnel != *e.Before {
		return nil, router.ErrStale
	}
	if err := f.check(*e.After); err != nil {
		return nil, err
	}
	form := f.form(*e.After)
	return form, f.page.err
}

// check applies the rules of the page's script, whose sum of the two lengths
// has a mistake that makes it refuse every manual 6rd tunnel.
func (f tunnelForm) check(a router.Tunnel) error {
	if off := f.Tunnel; !a.Enabled {
		off.Enabled = false
		if off == a {
			return nil
		}
	}
	if a.Name != f.Name && !tunnelNameRe.MatchString(a.Name) {
		return errors.New("the name can have up to 64 letters, digits, spaces, dots, dashes and underscores")
	}
	if a.Enabled && f.wan == noTunnelWAN {
		return errors.New("a tunnel needs the default WAN connection to be up")
	}
	rd := a.Type == router.Tunnel6rd && !a.Automatic
	switch {
	case a.Type == router.Tunnel6to4 && a.Automatic:
		return errors.New("a 6to4 tunnel has nothing to get from the operator")
	case !rd && (a.Prefix.IsValid() || a.IPv4MaskLen != 0 || a.Relay.IsValid()):
		return errors.New("the prefix, IPv4 mask length and relay are only for 6rd tunnels that are not automatic")
	case a.Remote.IsValid() && (a.Type != router.TunnelDSLite || a.Automatic):
		return errors.New("the remote address is only for DS-Lite tunnels that are not automatic")
	}
	switch a.Type {
	case router.Tunnel6to4:
	case router.Tunnel6rd:
		if a.Automatic {
			if !f.ipoe {
				return errors.New("automatic 6rd needs an IPoE Internet connection")
			}
			return nil
		}
		return check6rd(a)
	case router.TunnelDSLite:
		if !a.Automatic && (!a.Remote.Is6() || a.Remote.Is4In6() || a.Remote.IsUnspecified() || a.Remote.Zone() != "") {
			return errors.New("the remote address must be an IPv6 address")
		}
	default:
		return fmt.Errorf("unknown tunnel type %q", a.Type)
	}
	return nil
}

func check6rd(a router.Tunnel) error {
	p := a.Prefix
	switch {
	case !p.IsValid() || !p.Addr().Is6() || p.Addr().Is4In6() || p != p.Masked() || p.Addr().As16()[0] == 0:
		return errors.New("the prefix must be an IPv6 network such as 2001:db8::/32")
	case p.Bits() < 16 || p.Bits() > 64:
		return errors.New("the length of the prefix must be from 16 to 64")
	case a.IPv4MaskLen < 0 || a.IPv4MaskLen > 32:
		return errors.New("the IPv4 mask length must be from 0 to 32")
	case p.Bits()+32-a.IPv4MaskLen > 64:
		return errors.New("the prefix and the rest of the IPv4 address do not fit in 64 bits: use a shorter prefix or a longer IPv4 mask")
	case !a.Relay.Is4() || a.Relay.IsUnspecified() || a.Relay.IsLoopback() || a.Relay.IsMulticast():
		return errors.New("the relay must be an IPv4 address")
	}
	return nil
}

// form returns what the page would send, with the stored values of the type of
// tunnel that is not in use.
func (f tunnelForm) form(a router.Tunnel) url.Values {
	bit := map[bool]string{true: "1", false: "0"}
	v := url.Values{
		"Activated":           {bit[a.Enabled]},
		"TunnelName":          {a.Name},
		"Mode":                {"6in4"},
		"AssociatedWanIfName": {f.wan},
		"AssociatedLanIfName": {"br0"},

		"tunnel6in4_Mechanism": {f.get("Name_6in4Tunnel_Mechanism")},
		"tunnel6in4_Dynamic":   {f.get("Name_6in4Tunnel_Dynamic")},

		"tunnel4in6_Mechanism":         {"DualStackLite"},
		"tunnel4in6_Dynamic":           {f.get("Name_4in6Tunnel_Dynamic")},
		"tunnel4in6_RemoteIpv6Address": {f.get("Name_4in6_RemoteIpv6Address")},
	}
	set6in4 := func(maskLen, prefix, prefixLen, relay string) {
		v.Set("tunnel6in4_IPv4MaskLen", maskLen)
		v.Set("tunnel6in4_Prefix", prefix)
		v.Set("tunnel6in4_Prefix_Length", prefixLen)
		v.Set("tunnel6in4_BorderRelayAddress", relay)
	}
	set6in4(f.get("Name_6in4Tunnel_IPv4MaskLen"), f.get("Name_6in4Tunnel_Prefix"),
		f.get("Name_6in4Tunnel_Prefix_Length"), f.get("Name_6in4Tunnel_BorderRelayAddress"))

	switch a.Type {
	case router.TunnelDSLite:
		v.Set("Mode", "4in6")
		v.Set("tunnel4in6_Dynamic", bit[a.Automatic])
		v.Set("tunnel4in6_RemoteIpv6Address", "")
		if !a.Automatic {
			v.Set("tunnel4in6_RemoteIpv6Address", a.Remote.String())
		}
	case router.Tunnel6rd:
		v.Set("tunnel6in4_Mechanism", "IPv6RapidDeployment")
		v.Set("tunnel6in4_Dynamic", bit[a.Automatic])
		if a.Automatic {
			set6in4("", "", "", "")
			break
		}
		set6in4(strconv.Itoa(a.IPv4MaskLen), a.Prefix.Addr().String(), strconv.Itoa(a.Prefix.Bits()), a.Relay.String())
	}
	if v.Get("tunnel6in4_Mechanism") == "6to4" || a.Type == router.Tunnel6to4 {
		// The script of the page has the standard values.
		constant := func(id string) string {
			return f.page.find(regexp.MustCompile(`getElementById\("`+id+`"\)\.value = "([^"\n]+)"`), id)
		}
		v.Set("tunnel6in4_Mechanism", "6to4")
		set6in4(constant("ID_6in4Tunnel_IPv4MaskLen"), constant("ID_6in4Tunnel_Prefix"),
			constant("ID_6in4Tunnel_Prefix_Length"), constant("ID_6in4Tunnel_BorderRelayAddress"))
	}
	return v
}
