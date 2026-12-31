package cli

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

func pickLAN(r *router.Router) router.Reader[router.LAN] { return r.Network.LAN }

func (a *app) lanCmd() *cobra.Command {
	cmd := getCmd(a, "lan", "Show and change LAN and DHCP settings", pickLAN, lanTable)
	cmd.AddCommand(a.lanSetCmd(), a.lanDHCPCmd(), a.lanAliasesCmd(), a.lanIPv6Cmd())
	return cmd
}

func lanTable(l router.LAN) [][]string {
	var rows [][]string
	if l.Name != "" {
		rows = append(rows, []string{"Network", l.Name})
	}
	rows = append(rows,
		[]string{"Router IP", addr(l.IP)},
		[]string{"Netmask", addr(l.Netmask)},
		[]string{"DNS", dash(lanDNSText(l.DNSMode, l.DNS))},
		[]string{"DHCP", dhcpText(l)},
	)
	if l.PoolStart.IsValid() {
		rows = append(rows, []string{"DHCP range", addr(l.PoolStart) + " - " + addr(l.PoolEnd)})
	}
	if l.LeaseTime != 0 {
		rows = append(rows, []string{"Lease time", l.LeaseTime.String()})
	}
	for _, other := range l.Others {
		rows = append(rows, []string{""})
		rows = append(rows, lanTable(other)...)
	}
	return rows
}

func dhcpText(l router.LAN) string {
	if l.Relay.IsValid() {
		return "relayed to " + l.Relay.String()
	}
	return onOff(l.DHCP)
}

func lanDNSText(mode router.DNSMode, servers []netip.Addr) string {
	names := map[router.DNSMode]string{
		router.DNSISP:    "of the internet provider",
		router.DNSRouter: "the router",
		router.DNSNone:   "none",
	}
	if s, ok := names[mode]; ok {
		return s
	}
	parts := make([]string, len(servers))
	for i, a := range servers {
		parts[i] = a.String()
	}
	s := strings.Join(parts, ", ")
	if mode == router.DNSMixed {
		s = strings.TrimSpace("mixed " + s)
	}
	return s
}

func describeLAN(l router.LAN) string {
	s := "router " + l.Prefix().String() + ", DHCP " + dhcpText(l)
	if l.DHCP {
		s += fmt.Sprintf(" %s - %s, leases of %s, DNS %s", l.PoolStart, l.PoolEnd, l.LeaseTime, dash(lanDNSText(l.DNSMode, l.DNS)))
	}
	return s
}

// dhcpFlags are what the DHCP server gives.
type dhcpFlags struct {
	pool, dns string
	leaseTime time.Duration
}

func (f *dhcpFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.pool, "pool", "", "first and last addresses to give, such as 192.168.1.33-192.168.1.200")
	cmd.Flags().DurationVar(&f.leaseTime, "lease-time", 0, "how long a device keeps its address, such as 12h")
	cmd.Flags().StringVar(&f.dns, "dns", "", "DNS servers for the devices: isp, router, none or one or two addresses separated by a comma")
}

// apply sets on l the fields whose flags were given.
func (f *dhcpFlags) apply(cmd *cobra.Command, l *router.LAN) (err error) {
	set := cmd.Flags().Changed
	if set("pool") {
		if l.PoolStart, l.PoolEnd, err = parsePool(f.pool); err != nil {
			return fmt.Errorf("--pool: %w", err)
		}
	}
	if set("lease-time") {
		l.LeaseTime = router.Duration(f.leaseTime)
	}
	if set("dns") {
		if l.DNSMode, l.DNS, err = parseDNS(f.dns); err != nil {
			return fmt.Errorf("--dns: %w", err)
		}
	}
	return nil
}

func parsePool(s string) (first, last netip.Addr, err error) {
	a, b, _ := strings.Cut(s, "-")
	first, err1 := netip.ParseAddr(strings.TrimSpace(a))
	last, err2 := netip.ParseAddr(strings.TrimSpace(b))
	if err1 != nil || err2 != nil {
		return first, last, fmt.Errorf("%q is not two addresses separated by a hyphen", s)
	}
	return first, last, nil
}

func parseDNS(s string) (router.DNSMode, []netip.Addr, error) {
	switch mode := router.DNSMode(strings.ToLower(s)); mode {
	case router.DNSISP, router.DNSRouter, router.DNSNone:
		return mode, nil, nil
	}
	var servers []netip.Addr
	for part := range strings.SplitSeq(s, ",") {
		a, err := netip.ParseAddr(strings.TrimSpace(part))
		if err != nil {
			return "", nil, fmt.Errorf("%q is not isp, router, none or a list of addresses", s)
		}
		servers = append(servers, a)
	}
	return router.DNSManual, servers, nil
}

func (a *app) lanSetCmd() *cobra.Command {
	var (
		w    writeFlags
		f    dhcpFlags
		ipIn string
	)
	cmd := &cobra.Command{
		Use: "set", Short: "Change the router's address and what its DHCP server gives", Args: cobra.NoArgs,
		Long: "Change the router's address and what its DHCP server gives.\n\n" +
			"With another --ip, the DHCP range moves to the new network, and so does the router: it is no\n" +
			"longer at the old address.",
		Example: "  router-admin lan set --pool 192.168.1.50-192.168.1.199 --dns 192.168.1.10\n" +
			"  router-admin lan set --ip 192.168.50.1/24",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return editSetting(a, cmd, w, pickLAN, describeLAN, func(l *router.LAN) error {
				if cmd.Flags().Changed("ip") {
					to, err := parseLANNetwork(ipIn, l.Prefix().Bits())
					if err != nil {
						return fmt.Errorf("--ip: %w", err)
					}
					if cmd.Flags().Changed("pool") {
						l.PoolStart, l.PoolEnd = netip.Addr{}, netip.Addr{} // given, so it need not fit
					}
					if err := l.Move(to); err != nil {
						return err
					}
				}
				return f.apply(cmd, l)
			})
		},
	}
	cmd.Flags().StringVar(&ipIn, "ip", "", "address of the router, and optionally the size of the network, such as 192.168.1.1/24")
	f.register(cmd)
	cmd.MarkFlagsOneRequired("ip", "pool", "lease-time", "dns")
	return w.register(cmd)
}

// parseLANNetwork reads an address with a network size, or with bits if it has none.
func parseLANNetwork(s string, bits int) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, bits), nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return p, fmt.Errorf("%q is not an address with a network size, such as 192.168.1.1/24", s)
	}
	return p, nil
}

const defaultLease = 12 * time.Hour

func (a *app) lanDHCPCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "dhcp", Short: "Choose who gives addresses to the devices"}
	set := func(cmd *cobra.Command, w writeFlags, change func(*router.LAN) error) error {
		return editSetting(a, cmd, w, pickLAN, describeLAN, change)
	}
	// without returns l with nobody giving addresses.
	without := func(l router.LAN) router.LAN {
		return router.LAN{Name: l.Name, IP: l.IP, Netmask: l.Netmask, Others: l.Others}
	}

	var on, off, relay writeFlags
	var f dhcpFlags
	onCmd := &cobra.Command{
		Use: "on", Short: "Make the router give addresses", Args: cobra.NoArgs,
		Example: "  router-admin lan dhcp on --pool 192.168.1.33-192.168.1.200",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return set(cmd, on, func(l *router.LAN) error {
				if !l.DHCP {
					if f.pool == "" {
						return errors.New("the DHCP server is off, and needs a range: add --pool")
					}
					*l = without(*l)
					l.DHCP, l.LeaseTime, l.DNSMode = true, router.Duration(defaultLease), router.DNSRouter
				}
				return f.apply(cmd, l)
			})
		},
	}
	f.register(onCmd)
	offCmd := &cobra.Command{
		Use: "off", Short: "Stop giving addresses, as when another device does it", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return set(cmd, off, func(l *router.LAN) error {
				*l = without(*l)
				return nil
			})
		},
	}
	relayCmd := &cobra.Command{
		Use: "relay <server>", Short: "Pass the requests for addresses to another DHCP server", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			server, err := netip.ParseAddr(args[0])
			if err != nil {
				return fmt.Errorf("%q is not an IP address", args[0])
			}
			return set(cmd, relay, func(l *router.LAN) error {
				*l = without(*l)
				l.Relay = server
				return nil
			})
		},
	}
	cmd.AddCommand(on.register(onCmd), off.register(offCmd), relay.register(relayCmd))
	return cmd
}
