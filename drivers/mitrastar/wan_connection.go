package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	wanDialog = "wanRemoteNode_GPON_Edit.cgi"

	encapIPoE   = "IPoE"
	encapPPPoE  = "PPPoE"
	encapBridge = "Bridge"

	minPacket      = 128
	maxPacketIPoE  = 1500
	maxPacketPPPoE = 1492
)

var (
	// The edit button of each connection has the two parts of its id: the type,
	// and its position in a tree.
	wanEditRe = regexp.MustCompile(`editGPONWan\((\d+),(\d+),(\d+),(\d+)\)`)

	pppTextRe = regexp.MustCompile(`^[!-~]{1,64}$`)

	ipVersions = map[string]router.IPVersion{"0": router.IPv4Only, "1": router.DualStack, "2": router.IPv6Only}
	natModes   = map[string]router.NATMode{"Disabled": router.NATOff, "Enable": router.NATOn, "FullNAT": router.NATFull}
)

// wanNode is a connection and the dialog that edits it.
type wanNode struct {
	router.WANConnection
	kind, index string // what the router calls wanType and wanIA
	form        formState
}

func (d device) wanConnections(ctx context.Context) ([]router.WANConnection, error) {
	nodes, err := d.wanNodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]router.WANConnection, len(nodes))
	for i, n := range nodes {
		out[i] = n.WANConnection
	}
	return out, nil
}

func (d device) wanNodes(ctx context.Context) ([]wanNode, error) {
	p, err := d.page(ctx, wanPage)
	if err != nil {
		return nil, err
	}
	var out []wanNode
	for i := 1; p.has(fmt.Sprintf("MLG_GPONWanName_%d", i)); i++ {
		m := wanEditRe.FindStringSubmatch(p.attr(fmt.Sprintf("gpon_editBtn%d", i), "onclick"))
		if m == nil {
			p.fail("connection %d cannot be identified", i)
			return nil, p.err
		}
		n, err := d.wanNode(ctx, m[1], strings.Join(m[2:], ","))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		p.fail("no WAN connections found")
	}
	return out, p.err
}

func (d device) wanNode(ctx context.Context, kind, index string) (wanNode, error) {
	p, err := d.page(ctx, wanDialog+"?wanType="+kind+"&wanIA="+index)
	if err != nil {
		return wanNode{}, err
	}
	f := p.formState()
	c := router.WANConnection{
		ID:            kind + "," + index,
		Name:          f.get("RN_Name"),
		Enabled:       f.checked("RN_Active"),
		Bridged:       f.get("RN_Mode") == "1",
		DefaultRoute4: f.checked("RN_Default_WAN"),
		DefaultRoute6: f.checked("RN_IPv6Default_WAN"),
	}
	if c.Name == "" {
		p.fail("a connection has no name")
	}
	if f.checked("Enable_VLAN") {
		c.VLAN, c.Priority = f.int("Wan_VID"), f.int("Wan_Priority")
	}
	switch encap := f.get("RN_EncapMode_R"); {
	case c.Bridged:
		c.Encapsulation, c.NAT = encapBridge, router.NATOff
		c.MTU = p.packetSize("wan_mtu", maxPacketIPoE)
		return wanNode{c, kind, index, f}, p.err
	case encap == "0":
		c.Encapsulation = encapIPoE
		c.MTU = p.packetSize("wan_mtu", maxPacketIPoE)
	case encap == "1":
		c.Encapsulation = encapPPPoE
		c.MTU = p.packetSize("wan_mtu", maxPacketPPPoE)
		c.MRU = p.packetSize("wan_mru", maxPacketPPPoE)
		c.Username = f.get("RN_UserName")
		c.Password = readSecret(f.get("RN_Password"), c.Username != "")
		c.ServiceName = f.get("RN_ServiceName")
		c.OnDemand = f.get("RN_ConnNail") == "Connect_on_Demand"
	default:
		p.fail("unknown encapsulation")
	}
	c.IPVersion = oneOf(f, "ipVerRadio", ipVersions)
	c.NAT = oneOf(f, "RN_SelNATMode", natModes)
	if static(f, "RN_IP") {
		ip := p.addr("RN_IPAddr", f.get("RN_IPAddr"))
		bits := 32
		if c.Encapsulation == encapIPoE {
			bits = p.maskBits("RN_Subnet", f.get("RN_Subnet"))
			c.Gateway = optionalAddr(f.get("RN_Gateway"))
		}
		c.Address = netip.PrefixFrom(ip, bits)
	}
	if static(f, "RN_IP") || static(f, "RN_DNS") {
		c.DNS1, c.DNS2 = optionalAddr(f.get("RN_PrimaryDns")), optionalAddr(f.get("RN_SecondaryDns"))
	}
	return wanNode{c, kind, index, f}, p.err
}

// static reports whether a field is set by hand instead of by the operator.
func static(f formState, name string) bool {
	return !oneOf(f, name, map[string]bool{"1": true, "0": false})
}

// packetSize reads an MTU like the page does, which replaces those that are
// missing or too big.
func (p *page) packetSize(name string, max int) int {
	n, err := strconv.Atoi(p.jsVar(name))
	if err != nil || n == 0 || n > max {
		return max
	}
	return n
}

func (p *page) maskBits(what, s string) int {
	if a := p.addr(what, s); a.Is4() {
		if ones, bits := net.IPMask(a.AsSlice()).Size(); bits != 0 {
			return ones
		}
	}
	p.fail("%s is not a netmask", what)
	return 0
}

// wanEditor implements router.Editor for the connections that exist. The panel
// of this firmware cannot add or remove them.
type wanEditor struct{ writer }

var _ router.Impacter[router.Edit[router.WANConnection]] = wanEditor{}

func (w wanEditor) List(ctx context.Context) ([]router.WANConnection, error) {
	return w.wanConnections(ctx)
}

func (w wanEditor) Check(ctx context.Context, e router.Edit[router.WANConnection]) error {
	_, err := w.prepare(ctx, e)
	return err
}

func (w wanEditor) Apply(ctx context.Context, e router.Edit[router.WANConnection]) error {
	form, err := w.prepare(ctx, e)
	if err != nil {
		return err
	}
	return w.post(ctx, "/cgi-bin/"+wanPage, form)
}

// Impact tells what stops working. The panel stays reachable from the LAN
// in all cases.
func (wanEditor) Impact(_ context.Context, e router.Edit[router.WANConnection]) (router.Impact, error) {
	b, a := e.Before, e.After
	service := fmt.Sprintf("the service that uses %s, such as phone or TV,", a.Name)
	if b.DefaultRoute4 || b.DefaultRoute6 {
		service = "the Internet"
	}
	switch {
	case b.Enabled && !a.Enabled:
		return router.Impact{Warning: service + " stops working until the connection is enabled again"}, nil
	case !a.Enabled:
		return router.Impact{}, nil
	}
	return router.Impact{Warning: service + " stops while the connection restarts, and until the change is undone if the operator does not accept it"}, nil
}

// prepare reads the current connections, checks e against them and returns the
// form that writes it.
func (w wanEditor) prepare(ctx context.Context, e router.Edit[router.WANConnection]) (url.Values, error) {
	if e.Before == nil || e.After == nil {
		return nil, errors.New("this router's panel cannot add or remove WAN connections, only change them")
	}
	nodes, err := w.wanNodes(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(nodes, func(n wanNode) bool { return n.WANConnection == *e.Before })
	if i < 0 {
		return nil, router.ErrStale
	}
	if err := checkWAN(nodes, i, *e.After); err != nil {
		return nil, err
	}
	form := nodes[i].values(*e.After)
	return form, nodes[i].form.page.err
}

// checkWAN applies the rules of the panel's script to what changes in
// connection i.
func checkWAN(nodes []wanNode, i int, a router.WANConnection) error {
	b := nodes[i].WANConnection
	if b.Bridged {
		return errors.New("bridged connections cannot be changed with this driver")
	}
	allowed := b
	allowed.Enabled, allowed.VLAN, allowed.Priority = a.Enabled, a.VLAN, a.Priority
	allowed.MTU, allowed.IPVersion, allowed.NAT = a.MTU, a.IPVersion, a.NAT
	allowed.DNS1, allowed.DNS2 = a.DNS1, a.DNS2
	ppp := b.Encapsulation == encapPPPoE
	if ppp {
		allowed.MRU, allowed.Username, allowed.Password = a.MRU, a.Username, a.Password
	}
	if allowed != a {
		return errors.New("this driver can only change the state, VLAN, priority, MTU, IP version, NAT and DNS of a connection, and the MRU, user and password of a PPPoE one")
	}

	if a.VLAN != b.VLAN || a.Priority != b.Priority || a.Enabled && !b.Enabled {
		if err := checkVLAN(nodes, i, a); err != nil {
			return err
		}
	}
	limit := maxPacketIPoE
	if ppp {
		limit = maxPacketPPPoE
	}
	if a.MTU != b.MTU && (a.MTU < minPacket || a.MTU > limit) {
		return fmt.Errorf("the MTU must be from %d to %d", minPacket, limit)
	}
	if a.MRU != b.MRU && (a.MRU < minPacket || a.MRU > limit) {
		return fmt.Errorf("the MRU must be from %d to %d", minPacket, limit)
	}
	if _, ok := keyFor(ipVersions, a.IPVersion); !ok {
		return fmt.Errorf("unknown IP version %q", a.IPVersion)
	}
	if _, ok := keyFor(natModes, a.NAT); !ok || a.NAT != b.NAT && a.NAT == router.NATFull {
		return fmt.Errorf("the NAT cannot be changed to %q", a.NAT)
	}
	if a.DNS1 != b.DNS1 || a.DNS2 != b.DNS2 {
		if err := checkWANDNS(a); err != nil {
			return err
		}
	}
	if !ppp {
		return nil
	}
	if a.Username != b.Username && !pppTextRe.MatchString(a.Username) {
		return errors.New("the user must have 1 to 64 letters, digits or symbols, without spaces")
	}
	password, known := a.Password.Reveal()
	if !known {
		return errors.New("the router does not show the current PPPoE password, so any change needs it again")
	}
	if a.Password != b.Password && !pppTextRe.MatchString(password) {
		return errors.New("the password must have 1 to 64 letters, digits or symbols, without spaces")
	}
	return nil
}

func checkVLAN(nodes []wanNode, i int, a router.WANConnection) error {
	switch {
	case a.VLAN == 0 && a.Priority != 0:
		return errors.New("a priority needs a VLAN")
	case a.VLAN < 0 || a.VLAN > 4094:
		return errors.New("the VLAN must be from 1 to 4094, or 0 for none")
	case a.Priority < 0 || a.Priority > 7:
		return errors.New("the priority must be from 0 to 7")
	}
	for j, n := range nodes {
		if j != i && a.Enabled && a.VLAN != 0 && n.VLAN == a.VLAN {
			return fmt.Errorf("%s already uses VLAN %d", n.Name, a.VLAN)
		}
	}
	return nil
}

func checkWANDNS(a router.WANConnection) error {
	if a.DNS1 == (netip.Addr{}) && a.DNS2 == (netip.Addr{}) && !a.Address.IsValid() {
		return nil // given by the operator
	}
	for _, ip := range []netip.Addr{a.DNS1, a.DNS2} {
		if !ip.Is4() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() {
			return errors.New("the router needs two IPv4 DNS servers, or none to use the operator's")
		}
	}
	return nil
}

// wanCopied are the fields that are sent back as they came.
var wanCopied = []string{
	"TypeValue", "TransModeValue", "RN_IPAddr", "RN_Subnet", "RN_Gateway", "RN_PrimaryDns", "RN_SecondaryDns",
	"option77value", "wan_IPv6Addr", "wan_IPv6Prefix", "wan_IPv6DefGw", "wan_IPv6DNS1", "wan_IPv6DNS2",
	"ipVerRadio", "RN_IPv6Default_WAN_H", "RN_UserName", "RN_Password", "RN_ServiceName", "RN_TimeOut", "RN_PPPAuth",
	"Wan_Priority", "Wan_VID", "RN_Active_H", "RN_Default_WAN_H", "RN_Name", "RADVDEnable",
	"wan_QOS", "wan_PCR", "wan_SCR", "wan_MBS", "wanTypeFlag",
	"RN_QoS", "RN_PeakRate", "RN_SustainRate", "RN_BurstSize", "RN_RIPDirection", "RN_RIPVersion",
	"RN_Multicast", "RN_MVLAN", "RN_MLDproxy", "RN_MRU", "DHCP_VendorClass", "Proxy_version", "WAN_PPP_PASS",
	"NATTypeSetIndex", "FullSetIndex",
}

// values returns what the dialog's submitsave would send for a, including the
// fields that its scripts fill in when it loads.
func (n wanNode) values(a router.WANConnection) url.Values {
	f, b := n.form, n.WANConnection
	v := url.Values{"wanType": {n.kind}, "wanIA": {n.index}, "RN_WANGPONformSaveFlag": {"1"}, "RN_ModeFlag": {"0"}}
	for _, name := range wanCopied {
		v.Set(name, f.get(name))
	}
	pick := func(name string, cond bool, yes, no string) {
		if !cond {
			yes = no
		}
		v.Set(name, yes)
	}
	ppp := a.Encapsulation == encapPPPoE
	staticIP := a.Address.IsValid()

	v.Set("wan_ENCAP", a.Encapsulation)
	pick("RN_EncapFlag", ppp, "1", "0")
	switch {
	case ppp:
		v.Set("wanTypeRadio", "2")
	case staticIP:
		v.Set("wanTypeRadio", "1")
	default:
		v.Set("wanTypeRadio", "0")
	}
	if a.Enabled != b.Enabled {
		pick("RN_Active_H", a.Enabled, "1", "0")
	}

	pick("VLANEnableFlag", a.VLAN != 0, "1", "0")
	if a.VLAN != 0 && (a.VLAN != b.VLAN || a.Priority != b.Priority) {
		v.Set("Wan_VID", strconv.Itoa(a.VLAN))
		v.Set("Wan_Priority", strconv.Itoa(a.Priority))
	}

	// 2 leaves out the advanced settings, among them these sizes.
	pick("RN_AdvformSaveFlag", a.MTU != b.MTU || a.MRU != b.MRU, "3", "2")
	v.Set("RN_MTU", strconv.Itoa(a.MTU))
	if ppp {
		v.Set("RN_MRU", strconv.Itoa(a.MRU))
	}

	ipVersion, _ := keyFor(ipVersions, a.IPVersion)
	v.Set("ipVerRadio", ipVersion)
	v.Set("ipv6Flag", ipVersion)
	pick("RN_IPbtn", staticIP, "Static", "DHCP")
	// The script only fills this in while IPv4 is shown.
	v.Set("wan_PPPGetIP", "")
	if ppp && (a.IPVersion != router.IPv6Only || b.IPVersion != router.IPv6Only) {
		pick("wan_PPPGetIP", staticIP, "Static", "Dynamic")
	}
	if ppp && staticIP {
		v.Set("RN_Subnet", "255.255.255.255")
		v.Set("RN_Gateway", "")
	}
	manualDNS := staticIP || a.DNS1.IsValid()
	if a.DNS1 == b.DNS1 && a.DNS2 == b.DNS2 {
		manualDNS = staticIP || static(f, "RN_DNS")
	}
	pick("RN_DNSbtn", manualDNS, "UserDefined", "FromISP")
	if a.DNS1.IsValid() && a.DNS1 != b.DNS1 {
		v.Set("RN_PrimaryDns", a.DNS1.String())
	}
	if a.DNS2.IsValid() && a.DNS2 != b.DNS2 {
		v.Set("RN_SecondaryDns", a.DNS2.String())
	}
	pppIPv6 := ppp && a.IPVersion != router.IPv4Only // it cannot be static
	pick("Ipv6DyStRadio", pppIPv6 || f.get("Ipv6DyStRadio") == "0", "0", "1")
	pick("PPPIPv6PDRadio", f.get("PPPIPv6PDRadio") == "Yes", "1", "0")
	pick("DynIPv6EnableRadio", f.get("DynIPv6EnableRadio") == "1", "DHCP", "SLAAC")
	pick("PPPIPv6ModeRadio", f.get("PPPIPv6ModeRadio") == "1", "DHCP", "SLAAC")
	pick("option77TypeRadio", f.get("option77TypeRadio") == "1", "1", "0")

	connect := f.get("RN_ConnNail")
	pick("RN_ConnNail", connect == "Connect_Keep_Alive" || ppp && connect == "", "AlwaysOn", "OnDemand")
	if ppp {
		v.Set("RN_UserName", a.Username)
		password, _ := a.Password.Reveal()
		v.Set("RN_Password", password)
	}

	if m := f.get("RN_Multicast"); m != "No" {
		v.Set("RN_Multicast", "Yes")
		pick("Proxy_version", m == "IGMPv3", "IGMPv3", "IGMPv2")
	}
	if f.get("RN_RIPDirection") == "None" {
		v.Set("RN_RIPVersion", "N/A")
	}
	nat, _ := keyFor(natModes, a.NAT)
	v.Set("RN_SelNAT", nat)
	if a.NAT != router.NATFull {
		v.Set("FullSetIndex", "0")
	}
	return v
}
