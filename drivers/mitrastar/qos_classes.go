package mitrastar

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

const classesPage = "qos_class.cgi"

// classEditor is a dialogEditor of a list whose order matters.
type classEditor struct {
	dialogEditor[router.QoSClass]
}

// Ordered implements router.Ordered.
func (classEditor) Ordered() {}

var qosClasses = dialogList[router.QoSClass]{
	noun: "class", max: 32,
	table: classesPage, header: "ClassName_ClassSetup_Text",
	edit: "doEdit", remove: "doDel",
	dialog: "qos_class_add.cgi?index=", blank: "qos_class_add.cgi?index=0", target: classesPage,
	delete: url.Values{"saveflag": {"delete"}}, indexField: "delidx",
	setID: func(c *router.QoSClass, id string) { c.ID = id },
	position: func(p *page) int {
		return p.atoi("ClassOrderSel", p.options("ClassOrderSel", nil).selected().value)
	},
	parse: parseClass,
	form:  classForm,
}

// etherTypes are the values of the options, which have no reliable names.
var etherTypes = map[string]router.EtherType{
	"0": router.EtherIPv4,
	"1": router.EtherARP,
	"2": router.EtherIPv6,
	"3": router.EtherPPPoEDiscovery,
	"4": router.EtherPPPoESession,
	"7": router.EtherVLAN,
}

var tagActions = map[string]router.TagAction{
	"-1": "",
	"1":  router.TagAdd,
	"2":  router.TagRemark,
	"3":  router.TagRemove,
}

// criterion is a row of the dialog: a checkbox that activates it, its values and
// another checkbox that excludes them.
type criterion struct {
	name            string
	value           func(*router.QoSMatch) *router.Criterion
	active, exclude string
	fields          []string
	// allowed reports whether the dialog lets one use it in a class.
	allowed func(router.QoSMatch) bool
	needs   string // what allowed asks for
	// unused is what the dialog sends for each field if it is not allowed.
	unused string
	parse  func(v []string) (string, error)
	// format returns the fields for a normalized value, or nil if it is of
	// another IP protocol.
	format func(s string) []string
}

var criteria = []criterion{
	{name: "source MAC", value: func(m *router.QoSMatch) *router.Criterion { return &m.SourceMAC },
		active: "SrcMacActiveCheck", exclude: "SrcMACExcludeCheck", fields: []string{"SrcMACTxt", "SrcMACMaskTxt"},
		allowed: func(router.QoSMatch) bool { return true },
		parse:   parseMasked, format: formatMasked},
	{name: "destination MAC", value: func(m *router.QoSMatch) *router.Criterion { return &m.DestinationMAC },
		active: "DestMacActiveCheck", exclude: "DestMACExcludeCheck", fields: []string{"DestMACTxt", "DestMACMaskTxt"},
		allowed: fromLAN, needs: "packets that do not come from the internet",
		parse: parseMasked, format: formatMasked},
	{name: "source", value: func(m *router.QoSMatch) *router.Criterion { return &m.Source },
		active: "SrcIPActiveCheck", exclude: "SrcIPExcludeCheck", fields: []string{"SrcIPTxt", "SrcIPMaskTxt"},
		allowed: isIPv4, needs: needsIP, parse: parseNetwork4, format: formatNetwork4},
	{name: "destination", value: func(m *router.QoSMatch) *router.Criterion { return &m.Destination },
		active: "DestIPActiveCheck", exclude: "DestIPExcludeCheck", fields: []string{"DestIPTxt", "DestIPMaskTxt"},
		allowed: isIPv4, needs: needsIP, parse: parseNetwork4, format: formatNetwork4},
	{name: "source", value: func(m *router.QoSMatch) *router.Criterion { return &m.Source },
		active: "SrcIPv6ActiveCheck", exclude: "SrcIPv6ExcludeCheck", fields: []string{"SrcIPv6Txt", "SrcIPv6MaskTxt"},
		allowed: isIPv6, needs: needsIP, parse: parseMasked, format: formatNetwork6},
	{name: "destination", value: func(m *router.QoSMatch) *router.Criterion { return &m.Destination },
		active: "DestIPv6ActiveCheck", exclude: "DestIPv6ExcludeCheck", fields: []string{"DestIPv6Txt", "DestIPv6MaskTxt"},
		allowed: isIPv6, needs: needsIP, parse: parseMasked, format: formatNetwork6},
	{name: "source port", value: func(m *router.QoSMatch) *router.Criterion { return &m.SourcePort },
		active: "SrcPortActiveCheck", exclude: "SrcPortExcludeCheck", fields: []string{"SrcPortTxt", "SrcPortRangeTxt"},
		allowed: hasPorts, needs: needsPorts, parse: parseRange, format: formatRange},
	{name: "destination port", value: func(m *router.QoSMatch) *router.Criterion { return &m.DestinationPort },
		active: "DestPortActiveCheck", exclude: "DestPortExcludeCheck", fields: []string{"DestPortTxt", "DestPortRangeTxt"},
		allowed: hasPorts, needs: needsPorts, parse: parseRange, format: formatRange},
	{name: "priority", value: func(m *router.QoSMatch) *router.Criterion { return &m.Priority },
		active: "EthPriActiveCheck", exclude: "EthPriExcludeCheck", fields: []string{"EthPriSel"}, unused: "0",
		allowed: isVLAN, needs: needsVLAN, parse: parseOne, format: formatOne},
	{name: "VLAN", value: func(m *router.QoSMatch) *router.Criterion { return &m.VLAN },
		active: "VLANIDActiveCheck", exclude: "VLANIDExcludeCheck", fields: []string{"VLANIDTxt"}, unused: "0",
		allowed: isVLAN, needs: needsVLAN, parse: parseOne, format: formatOne},
	{name: "protocol", value: func(m *router.QoSMatch) *router.Criterion { return &m.Protocol },
		active: "IPProtoActiveCheck", exclude: "ProtoExcludeCheck", fields: []string{"ProtoSel", "UserDefinedProtoTxt"},
		allowed: isIP, needs: needsIP, parse: parseIPProtocol, format: formatIPProtocol},
	{name: "length", value: func(m *router.QoSMatch) *router.Criterion { return &m.Length },
		active: "IPLengthActiveCheck", exclude: "IpLengthExcludeCheck", fields: []string{"IPLengthMinTxt", "IPLengthMaxTxt"},
		allowed: isIP, needs: needsIP, parse: parseRange, format: formatRange},
	{name: "DSCP", value: func(m *router.QoSMatch) *router.Criterion { return &m.DSCP },
		active: "DSCPActiveCheck", exclude: "DSCPExcludeCheck", fields: []string{"DSCPTxt", "DSCPRangeTxt"},
		allowed: isIP, needs: needsIP, parse: parseRange, format: formatRange},
	{name: "TCP ACK", value: func(m *router.QoSMatch) *router.Criterion { return &m.TCPACK },
		active: "TCPACKActiveCheck", exclude: "TCPACKExcludeCheck",
		allowed: func(m router.QoSMatch) bool {
			return m.Protocol == "tcp" && (m.EtherType == router.EtherIPv4 || m.EtherType == router.EtherIPv6)
		}, needs: "the ether type ipv4 or ipv6 and the protocol tcp",
		parse:  func([]string) (string, error) { return "yes", nil },
		format: func(string) []string { return []string{} }},
}

const (
	needsIP    = "the ether type ipv4, ipv6 or pppoe"
	needsPorts = "the protocol tcp or udp"
	needsVLAN  = "the ether type 802.1q"
)

func isIPv4(m router.QoSMatch) bool {
	return m.EtherType == router.EtherIPv4 || m.EtherType == router.EtherPPPoEDiscovery || m.EtherType == router.EtherPPPoESession
}

func isIPv6(m router.QoSMatch) bool { return m.EtherType == router.EtherIPv6 }
func isIP(m router.QoSMatch) bool   { return isIPv4(m) || isIPv6(m) }
func isVLAN(m router.QoSMatch) bool { return m.EtherType == router.EtherVLAN }

func hasPorts(m router.QoSMatch) bool {
	v, _ := m.Protocol.Split()
	return isIP(m) && (v == "tcp" || v == "udp")
}

// fromLAN relies on interfaceName: other names are those of WAN connections.
func fromLAN(m router.QoSMatch) bool {
	return m.Interface == "" || m.Interface == "Local" || strings.HasPrefix(m.Interface, "LAN") || strings.HasPrefix(m.Interface, "WLAN")
}

func parseClass(p *page) router.QoSClass {
	c := router.QoSClass{
		Name:    p.input("classNameTxt"),
		Enabled: p.checked("ClassActiveCheck"),
		Queue:   p.options("ToQueueSel", textName).selected().name,
	}
	if p.checked("FromInterfaceActiveCheck") {
		c.Match.Interface = p.options("FromInterfaceSel", interfaceName).selected().name
	}
	if p.checked("EtherTypeActiveCheck") {
		c.Match.EtherType = lookup(p, etherTypes, "EtherSel")
	}
	for _, x := range criteria {
		if !p.checked(x.active) {
			continue
		}
		var values []string
		for _, f := range x.fields {
			values = append(values, p.field(f))
		}
		v, err := x.parse(values)
		if to := x.value(&c.Match); err != nil || *to != "" {
			p.fail("the %s of a class cannot be recognised", x.name)
		} else if *to = router.Criterion(v); p.checked(x.exclude) {
			*to = "!" + *to
		}
	}
	if p.options("dscpMarkSel", nil).selected().value == "0" {
		c.Mark.DSCP = p.input("dscpValTxt")
	}
	c.Mark.Tag = lookup(p, tagActions, "VlanSel")
	if c.Mark.Tag == router.TagAdd || c.Mark.Tag == router.TagRemark {
		c.Mark.VLAN = p.input("vlanValTxt")
		if v := p.field("EthPriMarkSelect"); v != "-1" {
			c.Mark.Priority = v
		}
	}
	n, err := c.Normalize()
	if err != nil {
		p.fail("a class cannot be recognised: %v", err)
	}
	return n
}

func lookup[T any](p *page, m map[string]T, id string) T {
	v, ok := m[p.options(id, nil).selected().value]
	if !ok {
		p.fail("%s has an unknown value", id)
	}
	return v
}

// key is the opposite of lookup.
func key[T comparable](m map[string]T, v T) string {
	for k, x := range m {
		if x == v {
			return k
		}
	}
	return ""
}

var lanQueuesRe = regexp.MustCompile(`wanifcnt\s*=\s*(\d+)`)

// field returns what a browser would send for a text field or list.
func (p *page) field(name string) string {
	s := p.doc.Find(`select[name="` + name + `"]`).First()
	if s.Length() == 0 {
		return p.input(name)
	}
	o := s.Find("option[selected]")
	if o.Length() == 0 {
		o = s.Find("option")
	}
	return o.First().AttrOr("value", "")
}

// classForm imitates the dialog. It keeps the values of the criteria that the
// class does not use, and clears those that the dialog would not let it use.
func classForm(c dialogChange[router.QoSClass]) (url.Values, error) {
	a, p := c.after, c.dialog
	if n, err := a.Normalize(); err != nil {
		return nil, err
	} else if n != a {
		return nil, errors.New("the class is not normalized")
	}
	if !qosNameRe.MatchString(a.Name) {
		return nil, errQoSName
	}
	if slices.ContainsFunc(c.others, func(x router.QoSClass) bool { return x.Name == a.Name }) {
		return nil, fmt.Errorf("there is already a class %q", a.Name)
	}
	queue, err := classQueue(p, a)
	if err != nil {
		return nil, err
	}

	place := strconv.Itoa(c.place)
	if _, err := p.options("ClassOrderSel", nil).value("position", place); err != nil {
		return nil, err
	}
	form := qosForm(c, "actionflag", "ObjectIndex")
	form["index"] = form["ObjectIndex"]
	form.Del("ObjectIndex")
	form.Set("active", bit(a.Enabled))
	form.Set("className", a.Name)
	form.Set("classOrder", place)
	form.Set("ToQueueSel", queue)

	form.Set("FromInterfaceActiveCheck", bit(a.Match.Interface != ""))
	form.Set("FromInterfaceSel", p.field("FromInterfaceSel"))
	if a.Match.Interface != "" {
		v, err := p.options("FromInterfaceSel", interfaceName).value("interface", a.Match.Interface)
		if err != nil {
			return nil, err
		}
		form.Set("FromInterfaceSel", v)
	}
	form.Set("EtherTypeActiveCheck", bit(a.Match.EtherType != ""))
	form.Set("EtherSel", p.field("EtherSel"))
	if a.Match.EtherType != "" {
		form.Set("EtherSel", key(etherTypes, a.Match.EtherType))
	}
	if err := setCriteria(form, p, a.Match); err != nil {
		return nil, err
	}
	return form, setMark(form, p, a)
}

// classQueue returns the value of the queue. The list has first the queues of the
// WAN, which are the only ones for traffic that does not come from it.
func classQueue(p *page, c router.QoSClass) (string, error) {
	queues := p.options("ToQueueSel", textName)
	v, err := queues.value("queue", c.Queue)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(queues.list, func(o option) bool { return o.value == v })
	wan := p.atoi("wanifcnt", p.find(lanQueuesRe, "wanifcnt"))
	switch lan := fromLAN(c.Match); {
	case lan && i >= wan:
		return "", fmt.Errorf("the queue %q is not for traffic to the internet", c.Queue)
	case !lan && i < wan:
		return "", fmt.Errorf("the queue %q is not for traffic to the LAN", c.Queue)
	}
	return v, nil
}

func setCriteria(form url.Values, p *page, m router.QoSMatch) error {
	for _, x := range criteria {
		var (
			want    = *x.value(&m)
			allowed = x.allowed(m)
		)
		v, except := want.Split()
		if !allowed {
			// The list has two criteria for each address, one per protocol.
			if want != "" && !slices.ContainsFunc(criteria, func(y criterion) bool { return y.name == x.name && y.allowed(m) }) {
				return fmt.Errorf("the %s needs %s", x.name, x.needs)
			}
			form.Set(x.active, "0")
			form.Set(x.exclude, "0")
			for _, f := range x.fields {
				form.Set(f, x.unused)
			}
			continue
		}
		if want == "" {
			form.Set(x.active, "0")
			form.Set(x.exclude, bit(p.checked(x.exclude)))
			for _, f := range x.fields {
				form.Set(f, p.field(f))
			}
			continue
		}
		values := x.format(v)
		if len(values) != len(x.fields) {
			return fmt.Errorf("the %s is not of the protocol of the ether type", x.name)
		}
		form.Set(x.active, "1")
		form.Set(x.exclude, bit(except))
		for i, f := range x.fields {
			form.Set(f, values[i])
		}
	}
	if form.Get("ProtoSel") != otherProtocol {
		form.Set("UserDefinedProtoTxt", "")
	}
	return nil
}

func setMark(form url.Values, p *page, c router.QoSClass) error {
	switch {
	case !isIP(c.Match):
		if c.Mark.DSCP != "" {
			return fmt.Errorf("a new DSCP needs %s", needsIP)
		}
		form.Set("dscpAction", "-1")
		form.Set("dscpMark", "")
	case c.Mark.DSCP == "":
		form.Set("dscpAction", "-1")
		form.Set("dscpMark", p.input("dscpValTxt"))
	default:
		form.Set("dscpAction", "0")
		form.Set("dscpMark", c.Mark.DSCP)
	}
	form.Set("vlanTagAction", key(tagActions, c.Mark.Tag))
	form.Set("vlanMark", p.input("vlanValTxt"))
	form.Set("EthPriMark", p.field("EthPriMarkSelect"))
	if c.Mark.Tag == router.TagAdd || c.Mark.Tag == router.TagRemark {
		form.Set("vlanMark", c.Mark.VLAN)
		form.Set("EthPriMark", c.Mark.Priority)
		if c.Mark.Priority == "" {
			form.Set("EthPriMark", "-1")
		}
	}
	return nil
}

func parseOne(v []string) (string, error) { return v[0], nil }
func formatOne(s string) []string         { return []string{s} }

// parseMasked joins a value and its mask, which may be blank.
func parseMasked(v []string) (string, error) {
	if v[1] == "" {
		return v[0], nil
	}
	return v[0] + "/" + v[1], nil
}

func formatMasked(s string) []string {
	addr, mask, _ := strings.Cut(s, "/")
	return []string{addr, mask}
}

func parseNetwork4(v []string) (string, error) {
	if v[1] == "" {
		return v[0], nil
	}
	mask, err := netip.ParseAddr(v[1])
	if bits := maskBits(mask); err == nil && bits >= 0 {
		return v[0] + "/" + strconv.Itoa(bits), nil
	}
	return "", errors.New("invalid netmask")
}

func formatNetwork4(s string) []string {
	if a, err := netip.ParseAddr(s); err == nil && a.Is4() {
		return []string{s, bitsMask(32).String()}
	}
	if n, err := netip.ParsePrefix(s); err == nil && n.Addr().Is4() {
		return []string{n.Addr().String(), bitsMask(n.Bits()).String()}
	}
	return nil
}

func formatNetwork6(s string) []string {
	if a, err := netip.ParseAddr(s); err == nil && a.Is6() {
		return []string{s, "128"}
	}
	if n, err := netip.ParsePrefix(s); err == nil && n.Addr().Is6() {
		return []string{n.Addr().String(), strconv.Itoa(n.Bits())}
	}
	return nil
}

func parseRange(v []string) (string, error) {
	if v[1] == "" {
		return v[0], nil
	}
	return v[0] + "-" + v[1], nil
}

func formatRange(s string) []string {
	from, to, _ := strings.Cut(s, "-")
	return []string{from, to}
}

// otherProtocol is the option of ProtoSel for those given by number.
const otherProtocol = "-1"

func parseIPProtocol(v []string) (string, error) {
	if v[0] == otherProtocol {
		return v[1], nil
	}
	return v[0], nil
}

func formatIPProtocol(s string) []string {
	switch s {
	case "tcp":
		return []string{"6", ""}
	case "udp":
		return []string{"17", ""}
	}
	return []string{otherProtocol, s}
}
