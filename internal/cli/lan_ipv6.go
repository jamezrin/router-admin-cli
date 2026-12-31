package cli

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickLANIPv6(r *router.Router) router.Reader[router.LANIPv6] { return r.Network.LANIPv6 }

func (a *app) lanIPv6Cmd() *cobra.Command {
	cmd := getCmd(a, "ipv6", "Show and change IPv6 on the LAN", pickLANIPv6, ipv6Table)
	cmd.AddCommand(a.ipv6SwitchCmd("on", "Turn on IPv6 on the LAN", true), a.ipv6SwitchCmd("off", "Turn off IPv6 on the LAN", false), a.ipv6SetCmd())
	return cmd
}

func ipv6Table(l router.LANIPv6) [][]string {
	orAuto := func(a netip.Addr) string {
		if !a.IsValid() {
			return "from the MAC address"
		}
		return a.String()
	}
	prefix := "from the internet provider"
	if l.StaticPrefix.IsValid() {
		prefix = fmt.Sprintf("%s, preferred for %s, valid for %s", l.StaticPrefix, l.PreferredLifetime, l.ValidLifetime)
	}
	d, ra := l.DHCP, l.Advertisements
	assign := "chosen by the devices"
	if d.Stateful {
		assign = "given by DHCPv6"
	}
	mtu := "of the internet connection"
	if ra.MTU != 0 {
		mtu = strconv.Itoa(ra.MTU)
	}
	return [][]string{
		{"IPv6", onOff(l.Enabled)},
		{"Link-local address", orAuto(l.LinkLocal)},
		{"Interface id", orAuto(l.InterfaceID)},
		{"Unique local address", addr(l.UniqueLocal)},
		{"Prefix", prefix},
		{"Addresses", assign},
		{"DHCPv6", onOff(d.Enabled)},
		{"DHCPv6 range", addr(d.PoolStart) + " - " + addr(d.PoolEnd)},
		{"DHCPv6 DNS", dash(lanDNSText(d.DNSMode, d.DNS))},
		{"DHCPv6 refresh time", d.Refresh.String()},
		{"Router announcements", onOff(ra.Enabled)},
		{"Announced every", ra.MinInterval.String() + " - " + ra.MaxInterval.String()},
		{"Router lifetime", ra.Lifetime.String()},
		{"Router preference", string(ra.Preference)},
		{"Hop limit", strconv.Itoa(ra.HopLimit)},
		{"MTU", mtu},
		{"Reachable time", ra.ReachableTime.String()},
		{"Retransmission timer", ra.RetransTimer.String()},
	}
}

// describeIPv6 has everything on one line, so that any change is seen.
func describeIPv6(l router.LANIPv6) string {
	var parts []string
	for _, row := range ipv6Table(l) {
		parts = append(parts, row[0]+": "+row[1])
	}
	return strings.Join(parts, "; ")
}

func (a *app) ipv6SwitchCmd(use, short string, on bool) *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pickLANIPv6, describeIPv6, func(l *router.LANIPv6) error {
				l.Enabled = on
				return nil
			})
		},
	})
}

const (
	defaultPreferred = time.Hour
	defaultValid     = 12 * time.Hour
)

func (a *app) ipv6SetCmd() *cobra.Command {
	var w writeFlags
	cmd := &cobra.Command{
		Use: "set", Short: "Change IPv6 settings of the LAN", Args: cobra.NoArgs,
		Example: "  router-admin lan ipv6 set --dns router --router-lifetime 30m\n" +
			"  router-admin lan ipv6 set --prefix 2001:db8:1::/64 --interface-id ::1",
	}
	var names []string
	setters := map[string]func(l *router.LANIPv6, value string) error{}
	flag := func(name, usage string, set func(l *router.LANIPv6, value string) error) {
		cmd.Flags().String(name, "", usage)
		names = append(names, name)
		setters[name] = set
	}
	flag("link-local", "address of the router that starts with fe80, or auto", func(l *router.LANIPv6, s string) error {
		return setAddr(&l.LinkLocal, s, "auto")
	})
	flag("interface-id", "second half of the router's address, such as ::1, or auto", func(l *router.LANIPv6, s string) error {
		return setAddr(&l.InterfaceID, s, "auto")
	})
	flag("unique-local", "private address of the router, which starts with fd, or none", func(l *router.LANIPv6, s string) error {
		return setAddr(&l.UniqueLocal, s, "none")
	})
	flag("prefix", "network of the devices, such as 2001:db8:1::/64, or isp", setPrefix)
	flag("preferred-lifetime", "how long devices prefer addresses of a prefix set by hand", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.PreferredLifetime, s)
	})
	flag("valid-lifetime", "how long devices keep addresses of a prefix set by hand", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.ValidLifetime, s)
	})
	flag("dhcp", "on or off: DHCPv6 server", func(l *router.LANIPv6, s string) error { return setOnOff(&l.DHCP.Enabled, s) })
	flag("addresses", "stateless, if devices choose their address, or stateful, if DHCPv6 gives it", func(l *router.LANIPv6, s string) error {
		if s != "stateless" && s != "stateful" {
			return fmt.Errorf("%q is not stateless or stateful", s)
		}
		l.DHCP.Stateful = s == "stateful"
		return nil
	})
	flag("pool", "second half of the first and last addresses that DHCPv6 gives, such as ::1000-::2000", func(l *router.LANIPv6, s string) (err error) {
		l.DHCP.PoolStart, l.DHCP.PoolEnd, err = parsePool(s)
		return err
	})
	flag("dns", "DNS servers for the devices: isp, router, none or one or two addresses separated by a comma", func(l *router.LANIPv6, s string) (err error) {
		l.DHCP.DNSMode, l.DHCP.DNS, err = parseDNS(s)
		return err
	})
	flag("refresh", "how often devices ask DHCPv6 again, such as 12h", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.DHCP.Refresh, s)
	})
	flag("announcements", "on or off: tell devices that this is their router", func(l *router.LANIPv6, s string) error {
		return setOnOff(&l.Advertisements.Enabled, s)
	})
	flag("router-lifetime", "how long devices use the router after an announcement", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.Advertisements.Lifetime, s)
	})
	flag("min-interval", "shortest time between announcements", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.Advertisements.MinInterval, s)
	})
	flag("max-interval", "longest time between announcements", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.Advertisements.MaxInterval, s)
	})
	flag("preference", "low, medium or high, for networks with several routers", func(l *router.LANIPv6, s string) error {
		l.Advertisements.Preference = router.RouterPreference(s)
		return nil
	})
	flag("hop-limit", "hop limit for the devices", func(l *router.LANIPv6, s string) error { return setInt(&l.Advertisements.HopLimit, s) })
	flag("mtu", "MTU for the devices, or isp for that of the internet connection", func(l *router.LANIPv6, s string) error {
		if s == "isp" {
			s = "0"
		}
		return setInt(&l.Advertisements.MTU, s)
	})
	flag("reachable-time", "how long a neighbour is taken as reachable, or 0s to let devices choose", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.Advertisements.ReachableTime, s)
	})
	flag("retrans-timer", "time between questions to a neighbour, or 0s to let devices choose", func(l *router.LANIPv6, s string) error {
		return setDuration(&l.Advertisements.RetransTimer, s)
	})
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return editSetting(a, cmd, w, pickLANIPv6, describeIPv6, func(l *router.LANIPv6) error {
			for _, name := range names { // in order, as lifetimes depend on the prefix
				if !cmd.Flags().Changed(name) {
					continue
				}
				if err := setters[name](l, cmd.Flag(name).Value.String()); err != nil {
					return fmt.Errorf("--%s: %w", name, err)
				}
			}
			return nil
		})
	}
	cmd.MarkFlagsOneRequired(names...)
	return w.register(cmd)
}

func setPrefix(l *router.LANIPv6, s string) error {
	if s == "isp" {
		l.StaticPrefix, l.PreferredLifetime, l.ValidLifetime = netip.Prefix{}, 0, 0
		return nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return fmt.Errorf("%q is not isp or a network such as 2001:db8:1::/64", s)
	}
	if !l.StaticPrefix.IsValid() {
		l.PreferredLifetime, l.ValidLifetime = router.Duration(defaultPreferred), router.Duration(defaultValid)
	}
	l.StaticPrefix = p
	return nil
}

// setAddr reads an address, or a word that means that there is none.
func setAddr(a *netip.Addr, s, none string) (err error) {
	if s == none {
		*a = netip.Addr{}
		return nil
	}
	if *a, err = netip.ParseAddr(s); err != nil {
		return fmt.Errorf("%q is not %s or an address", s, none)
	}
	return nil
}

func setDuration(d *router.Duration, s string) error {
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("%q is not a duration such as 30m", s)
	}
	*d = router.Duration(v)
	return nil
}

func setInt(n *int, s string) (err error) {
	if *n, err = strconv.Atoi(s); err != nil {
		return fmt.Errorf("%q is not a number", s)
	}
	return nil
}

func setOnOff(b *bool, s string) error {
	if s != "on" && s != "off" {
		return errors.New("it must be on or off")
	}
	*b = s == "on"
	return nil
}
