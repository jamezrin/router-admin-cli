package mitrastar

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
)

// fetchFunc returns the page at a path. Tests replace it with saved pages.
type fetchFunc func(ctx context.Context, path string) (string, error)

func newRouter(fetch fetchFunc, closer io.Closer) *router.Router {
	d := device{fetch}
	return &router.Router{
		System: router.System{
			Status: router.ReaderFunc[router.Status](d.status),
		},
		Network: router.Network{
			WAN:     router.ListerFunc[router.WAN](d.wan),
			LAN:     router.ReaderFunc[router.LAN](d.lan),
			Clients: router.ListerFunc[router.Client](d.clients),
			Leases:  router.ListerFunc[router.StaticLease](d.leases),
			Traffic: router.ListerFunc[router.Traffic](d.traffic),
		},
		WiFi: router.WiFi{
			Radios:   router.ListerFunc[router.Radio](d.radios),
			Networks: router.ListerFunc[router.WiFiNetwork](d.networks),
			Stations: router.ListerFunc[router.Station](d.stations),
		},
		NAT: router.NAT{
			Forwards: router.ListerFunc[router.PortForward](d.forwards),
		},
		Closer: closer,
	}
}

type device struct{ fetch fetchFunc }

func (d device) page(ctx context.Context, name string) (*page, error) {
	path := "/cgi-bin/" + name
	s, err := d.fetch(ctx, path)
	if err != nil {
		return nil, err
	}
	return parsePage(name, s)
}

func (d device) status(ctx context.Context) (router.Status, error) {
	p, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return router.Status{}, err
	}
	s := router.Status{
		Model:    p.text("ModelName_Value_ConnectionStatus"),
		Firmware: p.text("MLG_FirmwareVersion_Value_ConnectionStatus"),
		Serial:   p.optional("Serial_number_Value"),
		MAC:      mac(p.optional("MACAddressColon_Value_ConnectionStatus")),
		UptimeSeconds: 86400*p.int("MLG_Status_SysUpTime_Days_Value") +
			3600*p.int("MLG_Status_SysUpTime_Hours_Value") +
			60*p.int("MLG_Status_SysUpTime_Minutes_Value"),
		CPUPercent:    p.percent("MLG_Home_CPU_Value"),
		MemoryPercent: p.percent("MLG_Home_MemUsage_Value"),
	}
	for i := 1; p.has(fmt.Sprintf("MLG_Home_LAN%d_Status_Value", i)); i++ {
		port := router.Port{
			Name: fmt.Sprintf("LAN%d", i),
			Up:   p.text(fmt.Sprintf("MLG_Home_LAN%d_Status_Value", i)) == "Up",
		}
		if port.Up {
			port.Rate = p.optional(fmt.Sprintf("MLG_Home_LAN%d_Rate_Value", i))
		}
		s.Ports = append(s.Ports, port)
	}
	ponUptime := p.optional("MLG_Home_PonUp_Value")
	if p.err != nil {
		return router.Status{}, p.err
	}

	// Only the operator's page reports optical levels.
	op, err := d.page(ctx, "deviceinfo.cgi")
	if err != nil {
		return router.Status{}, err
	}
	s.Optical = &router.Optical{
		RxPowerDBm:    op.floatVar("opticalRX"),
		TxPowerDBm:    op.floatVar("opticalTX"),
		TemperatureC:  op.floatVar("opticaltemperature"),
		VoltageV:      op.floatVar("opticalvoltage"),
		UptimeSeconds: parseUptime(ponUptime),
	}
	return s, op.err
}

func (d device) wan(ctx context.Context) ([]router.WAN, error) {
	p, err := d.page(ctx, "broadband.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.WAN
	for i := 1; p.has(fmt.Sprintf("MLG_GPONWanName_%d", i)); i++ {
		id := func(field string) string { return fmt.Sprintf("MLG_GPONWan%s_%d", field, i) }
		// "6/1" is VLAN 6 with 802.1p priority 1.
		vlan, _, _ := strings.Cut(p.text(id("VID")), "/")
		out = append(out, router.WAN{
			Name:          p.text(id("Name")),
			Enabled:       p.checked(id("Active_CheckBox")),
			Encapsulation: p.text(id("ENCAP")),
			VLAN:          p.atoi(id("VID"), vlan),
			NAT:           p.text(id("NAT")) == "Enable",
			IP:            optionalAddr(p.text(id("IP"))),
		})
	}
	if len(out) == 0 {
		p.fail("no WAN connections found")
	}
	return out, p.err
}

func (d device) lan(ctx context.Context) (router.LAN, error) {
	p, err := d.page(ctx, "sysinfo.cgi")
	if err != nil {
		return router.LAN{}, err
	}
	l := router.LAN{
		IP:      p.addr("lanIpAddr", p.jsVar("lanIpAddr")),
		Netmask: p.addr("lanSubnetMask", p.jsVar("lanSubnetMask")),
		DHCP:    p.jsVar("dhcpServer") == "Yes",
	}
	for _, name := range []string{"PrimaryDnsv4", "SecondDnsv4"} {
		if a := optionalAddr(p.jsVar(name)); a.IsValid() {
			l.DNS = append(l.DNS, a)
		}
	}
	if p.err != nil || !l.DHCP {
		return l, p.err
	}

	p, err = d.page(ctx, "lan_v4.cgi")
	if err != nil {
		return router.LAN{}, err
	}
	l.PoolStart = p.addr("StartIpv4", p.find(poolStartRe, "DHCP pool start"))
	size := p.atoi("poolcount", p.jsVar("poolcount"))
	l.PoolEnd = l.PoolStart
	for i := 1; i < size && l.PoolEnd.IsValid(); i++ {
		l.PoolEnd = l.PoolEnd.Next()
	}
	return l, p.err
}

var poolStartRe = regexp.MustCompile(`getElementById\("StartIpv4"\)\.value\s*=\s*['"]([^'"]*)`)

func (d device) clients(ctx context.Context) ([]router.Client, error) {
	p, err := d.page(ctx, "connection_table_list.cgi")
	if err != nil {
		return nil, err
	}
	if !p.has("MLG_MACAddress_ConnectionStatus") {
		p.fail("client table not found")
	}
	var out []router.Client
	for i := 1; p.has(fmt.Sprintf("MLG_MAC_Address_%d", i)); i++ {
		out = append(out, router.Client{
			Name: p.optional(fmt.Sprintf("MLG_HostName_%d", i)),
			MAC:  mac(p.text(fmt.Sprintf("MLG_MAC_Address_%d", i))),
			IP:   optionalAddr(p.text(fmt.Sprintf("MLG_IP_Address_%d", i))),
		})
	}
	return out, p.err
}

// leases reads cells by position: the header has ids, but the rows were never
// seen on real hardware, so theirs are unknown.
func (d device) leases(ctx context.Context) ([]router.StaticLease, error) {
	p, err := d.page(ctx, "dhcp_static_list.cgi")
	if err != nil {
		return nil, err
	}
	if !p.has("StaticDHCP_MACAddr_text") {
		p.fail("static lease table not found")
	}
	var out []router.StaticLease
	p.doc.Find("tr").Each(func(i int, tr *goquery.Selection) {
		td := tr.Find("td")
		if i == 0 || td.Length() < 4 {
			return
		}
		icon, _ := td.Eq(1).Find("img").Attr("src")
		out = append(out, router.StaticLease{
			Enabled: strings.Contains(icon, "active_on"),
			MAC:     mac(clean(td.Eq(2).Text())),
			IP:      p.addr("static lease", clean(td.Eq(3).Text())),
		})
	})
	return out, p.err
}

func (d device) traffic(ctx context.Context) ([]router.Traffic, error) {
	// The traffic table identifies connections only by position, in the same
	// order as the WAN table, which has their names.
	wans, err := d.wan(ctx)
	if err != nil {
		return nil, err
	}
	p, err := d.page(ctx, "traffic_wan_frame2.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.Traffic
	for i := 0; p.has(fmt.Sprintf("Connect_Interface_%d", i)); i++ {
		name := fmt.Sprintf("WAN%d", i+1)
		if i < len(wans) && wans[i].Encapsulation == p.text(fmt.Sprintf("Connect_Interface_%d", i)) {
			name = wans[i].Name
		}
		out = append(out, router.Traffic{
			Interface:     name,
			SentBytes:     p.uint(fmt.Sprintf("SendBytes_count_%d", i)),
			ReceivedBytes: p.uint(fmt.Sprintf("RecvBytes_counts_%d", i)),
		})
	}
	if len(out) == 0 {
		p.fail("no WAN traffic found")
	}
	if p.err != nil {
		return nil, p.err
	}

	p, err = d.page(ctx, "traffic_lan_frame.cgi")
	if err != nil {
		return nil, err
	}
	for i := 1; p.has(fmt.Sprintf("LAN%d_BytesSent", i)); i++ {
		out = append(out, router.Traffic{
			Interface:     fmt.Sprintf("LAN%d", i),
			SentBytes:     p.uint(fmt.Sprintf("LAN%d_BytesSent", i)),
			ReceivedBytes: p.uint(fmt.Sprintf("LAN%d_BytesReceived", i)),
		})
	}
	return out, p.err
}

// band holds the ids and pages that differ between the two radios.
type band struct {
	name                                       router.Band
	status, ssid, channel, mode, security, mac string
	morePage, moreSuffix                       string
	stationPage, stationSuffix                 string
}

var bands = []band{
	{
		name: router.Band24, status: "MLG_Home_Status_Value", ssid: "MLG_Home_WLAN_SSID_Value",
		channel: "MLG_Channel_Wireless_Value", mode: "MLG_Home_WLAN_Mode_Value",
		security: "MLG_Home_Security_Mode_Value", mac: "MLG_WiFi_MAC_Value",
		morePage: "wlan_moreAP.cgi", stationPage: "wlan_staionInfo_list",
	},
	{
		name: router.Band5, status: "MLG_Home_5G_Status_Value", ssid: "MLG_Home_5G_WLAN_SSID_Value",
		channel: "MLG_Channel_5G_Wireless_Value", mode: "MLG_Home_5G_WLAN_Mode_Value",
		security: "MLG_Home_5G_Security_Mode_Value", mac: "MLG_Home_5G_WiFi_MAC_Value",
		morePage: "wlan5_moreAP.cgi", moreSuffix: "_5G",
		stationPage: "wlan5_staionInfo_list", stationSuffix: "_5G",
	},
}

func (d device) radios(ctx context.Context) ([]router.Radio, error) {
	p, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return nil, err
	}
	var out []router.Radio
	for _, b := range bands {
		r := router.Radio{
			Band:    b.name,
			Enabled: p.text(b.status) == "On",
			Mode:    p.optional(b.mode),
			MAC:     mac(p.optional(b.mac)),
		}
		if r.Enabled {
			r.Channel = int(p.int(b.channel))
		}
		out = append(out, r)
	}
	return out, p.err
}

// network is an SSID with its index on its band, where 0 is the main one.
type network struct {
	router.WiFiNetwork
	band  band
	index int
}

func (d device) allNetworks(ctx context.Context) ([]network, error) {
	status, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return nil, err
	}
	var out []network
	for _, b := range bands {
		on := status.text(b.status) == "On"
		out = append(out, network{router.WiFiNetwork{
			SSID: status.text(b.ssid), Band: b.name, Enabled: on, Security: status.text(b.security),
		}, b, 0})

		p, err := d.page(ctx, b.morePage)
		if err != nil {
			return nil, err
		}
		for i := 1; p.has(fmt.Sprintf("SSID_MoreAP%s_%d", b.moreSuffix, i)); i++ {
			icon := p.attr(fmt.Sprintf("Active_status_icon%s_%d", b.moreSuffix, i), "src")
			out = append(out, network{router.WiFiNetwork{
				SSID:     p.text(fmt.Sprintf("SSID_MoreAP%s_%d", b.moreSuffix, i)),
				Band:     b.name,
				Enabled:  on && strings.Contains(icon, "active_on"),
				Security: p.text(fmt.Sprintf("AuthMode_MoreAP%s_%d", b.moreSuffix, i)),
			}, b, i})
		}
		if p.err != nil {
			return nil, p.err
		}
	}
	return out, status.err
}

func (d device) networks(ctx context.Context) ([]router.WiFiNetwork, error) {
	all, err := d.allNetworks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]router.WiFiNetwork, len(all))
	for i, n := range all {
		out[i] = n.WiFiNetwork
	}
	return out, nil
}

func (d device) stations(ctx context.Context) ([]router.Station, error) {
	nets, err := d.allNetworks(ctx)
	if err != nil {
		return nil, err
	}
	var out []router.Station
	for _, n := range nets {
		if !n.Enabled {
			continue
		}
		name := n.band.stationPage + ".cgi"
		if n.index > 0 {
			name = fmt.Sprintf("%s%d.cgi", n.band.stationPage, n.index)
		}
		p, err := d.page(ctx, name)
		if err != nil {
			return nil, err
		}
		if !p.has("mac_table") {
			p.fail("station table not found")
		}
		// The two bands spell the rate id differently.
		rate, sfx := "PHY_RATE_Value", n.band.stationSuffix
		if sfx != "" {
			rate = "PHY_RATE"
		}
		for i := 1; p.has(fmt.Sprintf("Sta_Info_MAC_Address%s_%d", sfx, i)); i++ {
			out = append(out, router.Station{
				MAC:      mac(p.text(fmt.Sprintf("Sta_Info_MAC_Address%s_%d", sfx, i))),
				IP:       optionalAddr(p.optional(fmt.Sprintf("Sta_Info_IP_Address%s_%d", sfx, i))),
				SSID:     n.SSID,
				Band:     n.Band,
				RateMbps: int(p.int(fmt.Sprintf("Sta_Info_%s%s_%d", rate, sfx, i))),
				RSSIDBm:  int(p.int(fmt.Sprintf("Sta_Info_RSSI_VALUE%s_%d", sfx, i))),
			})
		}
		if p.err != nil {
			return nil, p.err
		}
	}
	return out, nil
}

// forwards uses the operator's page because the native table omits the
// protocol. Rules are "index|name|protocol|ip|wan from|wan to|lan from|lan
// to|active", joined with "&".
func (d device) forwards(ctx context.Context) ([]router.PortForward, error) {
	p, err := d.page(ctx, "applications.cgi")
	if err != nil {
		return nil, err
	}
	table := p.jsVar("parsePortMapping")
	if p.err != nil || table == "" {
		return nil, p.err
	}
	var out []router.PortForward
	for _, rule := range strings.Split(table, "&") {
		if rule == "" {
			continue
		}
		f := strings.Split(rule, "|")
		if len(f) != 9 {
			p.fail("port rule has %d fields instead of 9", len(f))
			break
		}
		out = append(out, router.PortForward{
			Name:     f[1],
			Protocol: f[2],
			Target:   p.addr("port rule target", f[3]),
			External: router.PortRange{From: p.port(f[4]), To: p.port(f[5])},
			Internal: router.PortRange{From: p.port(f[6]), To: p.port(f[7])},
			Enabled:  f[8] == "Yes",
		})
	}
	return out, p.err
}
