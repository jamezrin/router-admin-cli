package cli

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var wanKind = kind[router.WANConnection]{
	noun: "connection",
	pick: func(r *router.Router) router.Lister[router.WANConnection] { return r.Network.WANConnections },
	keys: func(c router.WANConnection) []string { return []string{c.Name, c.ID} },
	describe: func(c router.WANConnection) string {
		parts := []string{enabledText(c.Enabled), c.Encapsulation, "VLAN " + vlanText(c), "MTU " + strconv.Itoa(c.MTU)}
		if c.MRU != 0 {
			parts = append(parts, "MRU "+strconv.Itoa(c.MRU))
		}
		parts = append(parts, "IP version "+string(c.IPVersion), "NAT "+string(c.NAT), "DNS "+dnsText(c))
		if c.Username != "" {
			parts = append(parts, "user "+c.Username)
		}
		return c.Name + ": " + strings.Join(parts, ", ")
	},
}

func vlanText(c router.WANConnection) string {
	if c.VLAN == 0 {
		return "none"
	}
	return fmt.Sprintf("%d priority %d", c.VLAN, c.Priority)
}

func dnsText(c router.WANConnection) string {
	if !c.DNS1.IsValid() && !c.DNS2.IsValid() {
		return "from the operator"
	}
	return addr(c.DNS1) + " " + addr(c.DNS2)
}

func (a *app) wanShowCmd() *cobra.Command {
	var name string
	cmd := a.featureCmd("show <name>", "Show a WAN connection in detail", func(ctx context.Context, r *router.Router, _ io.Writer) (any, [][]string, error) {
		all, err := router.List(ctx, wanKind.pick(r))
		if err != nil {
			return nil, nil, err
		}
		c, err := wanKind.find(all, name)
		if err != nil {
			return nil, nil, err
		}
		c = reveal(a, c)
		return c, wanConnectionTable(c), nil
	})
	cmd.Args = cobra.ExactArgs(1)
	cmd.PreRun = func(_ *cobra.Command, args []string) { name = args[0] }
	return cmd
}

func wanConnectionTable(c router.WANConnection) [][]string {
	rows := [][]string{
		{"ID", c.ID},
		{"Name", c.Name},
		{"Enabled", yesNo(c.Enabled)},
		{"Encapsulation", c.Encapsulation},
		{"VLAN", vlanText(c)},
		{"MTU", strconv.Itoa(c.MTU)},
	}
	if c.Bridged {
		return rows
	}
	address, gateway := "from the operator", "from the operator"
	if c.Address.IsValid() {
		address, gateway = c.Address.String(), addr(c.Gateway)
	}
	rows = append(rows, [][]string{
		{"IP version", string(c.IPVersion)},
		{"NAT", string(c.NAT)},
		{"Default IPv4 route", yesNo(c.DefaultRoute4)},
		{"Default IPv6 route", yesNo(c.DefaultRoute6)},
		{"IPv4 address", address},
		{"IPv4 gateway", gateway},
		{"DNS", dnsText(c)},
	}...)
	if c.MRU != 0 { // only PPP has one
		rows = append(rows, [][]string{
			{"MRU", strconv.Itoa(c.MRU)},
			{"User", dash(c.Username)},
			{"Password", dash(c.Password.String())},
			{"Service name", dash(c.ServiceName)},
			{"Connects", map[bool]string{true: "on demand", false: "always"}[c.OnDemand]},
		}...)
	}
	return rows
}

// wanFlags describe a connection on the command line.
type wanFlags struct {
	vlan, priority, mtu, mru      int
	nat, ipVersion, dns, username string
	password                      secretFlag
}

func (f *wanFlags) register(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.IntVar(&f.vlan, "vlan", 0, "VLAN from 1 to 4094, or 0 for none")
	fl.IntVar(&f.priority, "priority", 0, "802.1p priority from 0 to 7")
	fl.IntVar(&f.mtu, "mtu", 0, "biggest packet to send")
	fl.IntVar(&f.mru, "mru", 0, "biggest packet to receive, for PPPoE")
	fl.StringVar(&f.nat, "nat", "", "on or off")
	fl.StringVar(&f.ipVersion, "ip-version", "", "ipv4, ipv6 or dual")
	fl.StringVar(&f.dns, "dns", "", "two servers separated by a comma, or auto for the operator's")
	fl.StringVar(&f.username, "user", "", "PPPoE user")
	f.password.register(cmd, "ppp-password", "the PPPoE password")
	cmd.MarkFlagsOneRequired("vlan", "priority", "mtu", "mru", "nat", "ip-version", "dns", "user", "ppp-password", "ppp-password-file")
}

// apply sets on c the fields whose flags were given.
func (f *wanFlags) apply(cmd *cobra.Command, c *router.WANConnection) (err error) {
	set := cmd.Flags().Changed
	if set("vlan") {
		if c.VLAN = f.vlan; c.VLAN == 0 {
			c.Priority = 0
		}
	}
	if set("priority") {
		c.Priority = f.priority
	}
	if set("mtu") {
		c.MTU = f.mtu
	}
	if set("mru") {
		c.MRU = f.mru
	}
	if set("nat") {
		if f.nat != "on" && f.nat != "off" {
			return fmt.Errorf("--nat: %q is not on or off", f.nat)
		}
		c.NAT = router.NATMode(f.nat)
	}
	if set("ip-version") {
		c.IPVersion = router.IPVersion(f.ipVersion)
	}
	if set("dns") {
		if c.DNS1, c.DNS2, err = parseDNSPair(f.dns); err != nil {
			return err
		}
	}
	if set("user") {
		c.Username = f.username
	}
	return nil
}

func parseDNSPair(s string) (a, b netip.Addr, err error) {
	if s == "auto" {
		return a, b, nil
	}
	first, second, ok := strings.Cut(s, ",")
	a, err1 := netip.ParseAddr(strings.TrimSpace(first))
	b, err2 := netip.ParseAddr(strings.TrimSpace(second))
	if !ok || err1 != nil || err2 != nil {
		return a, b, fmt.Errorf("--dns: %q is not two addresses separated by a comma, or auto", s)
	}
	return a, b, nil
}

func (a *app) wanEditCmd() *cobra.Command {
	var (
		w writeFlags
		f wanFlags
	)
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change the given fields of a WAN connection", Args: cobra.ExactArgs(1),
		Long: "Change the given fields of a WAN connection.\n\n" +
			"A wrong value cuts the Internet, the phone or the TV until it is undone, and remote\n" +
			"help with it. The router can still be reached from the local network. Before you\n" +
			"start, save a backup of its settings and the output of: router-admin wan show <name>",
		Example: "  router-admin wan edit Internet --dns 9.9.9.9,149.112.112.112",
		RunE: func(cmd *cobra.Command, args []string) error {
			password, given, err := f.password.read(cmd)
			if err != nil {
				return err
			}
			return replaceItem(a, cmd, w, wanKind, args[0], func(c *router.WANConnection) error {
				if given {
					c.Password = password
				}
				return f.apply(cmd, c)
			})
		},
	}
	f.register(cmd)
	return w.register(cmd)
}
