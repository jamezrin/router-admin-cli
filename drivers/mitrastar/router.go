package mitrastar

import (
	"context"
	"io"
	"net/netip"
	"net/url"
	"slices"

	"github.com/jamezrin/router-admin-cli/router"
)

// fetchFunc returns the page at a path. Tests replace it with saved pages.
type fetchFunc func(ctx context.Context, path string) (string, error)

// postFunc submits a form to a path.
type postFunc func(ctx context.Context, path string, form url.Values) error

// session is what features need beyond pages and forms. Only client
// implements it.
type session interface {
	router.Reopener
	// changePassword logs in again once, with another password.
	changePassword(ctx context.Context, password router.Secret) error
	download(ctx context.Context, path string, w io.Writer) error
	lines(ctx context.Context, path string, add func(line string) error) error
	upload(ctx context.Context, path string, fields []field, file router.File) (page string, err error)
}

// newRouter lists the features. They take one sorted line each, so that those
// added in parallel rarely conflict. The name given to writer is the tag of the
// feature in router.Router.
func newRouter(d device, closer io.Closer) *router.Router {
	r := &router.Router{Closer: closer}
	r.NAT.DMZ = newDMZSetting(d.writer("dmz"))
	r.NAT.Forwards = forwardEditor{d.writer("ports")}
	r.NAT.SIPALG = newSIPALGSetting(d.writer("nat sip-alg"))
	r.NAT.Sessions = router.ListerFunc[router.ClientSessions](d.sessions)
	r.NAT.Settings = natSetting{d.writer("nat")}
	r.NAT.Triggers = triggerEditor{d.writer("ports triggers")}
	r.NAT.UPnP = newUPnPSetting(d.writer("upnp"))
	r.Network.Clients = router.ListerFunc[router.Client](d.clients)
	r.Network.DDNS = ddnsSetting{d.writer("ddns")}
	r.Network.DDNSStatus = router.ReaderFunc[router.DynamicDNSStatus](d.ddnsStatus)
	r.Network.Fibre = router.ReaderFunc[router.Fibre](d.fibre)
	r.Network.LAN = lanSettings{d.writer("lan")}
	r.Network.LANAliases = aliasEditor{d.writer("lan aliases")}
	r.Network.LANIPv6 = ipv6Settings{d.writer("lan ipv6")}
	r.Network.Leases = leaseEditor{d.writer("leases")}
	r.Network.RenameClient = renameClient{d.writer("clients rename")}
	r.Network.Routes = router.ListerFunc[router.Route](d.routes)
	r.Network.StaticDHCP = staticDHCPSwitch{d.writer("leases switch")}
	r.Network.StaticRoutes = newStaticRouteEditor(d.writer("routes static"))
	r.Network.Traffic = router.ListerFunc[router.Traffic](d.traffic)
	r.Network.Tunnel = tunnelSetting{d.writer("wan tunnel")}
	r.Network.TunnelStatus = router.ReaderFunc[router.TunnelStatus](d.tunnelStatus)
	r.Network.WAN = router.ListerFunc[router.WAN](d.wan)
	r.Network.WANConnections = wanEditor{d.writer("wan show")}
	r.Network.WANReconnect = wanReconnect{d.writer("wan reconnect")}
	r.QoS.Classes = classEditor{dialogEditor[router.QoSClass]{d.writer("qos classes"), qosClasses}}
	r.QoS.Queues = dialogEditor[router.QoSQueue]{d.writer("qos queues"), qosQueues}
	r.QoS.Scheduler = qosScheduler{d.writer("qos scheduler")}
	r.QoS.Settings = qosSettings{d.writer("qos")}
	r.QoS.Shapers = dialogEditor[router.QoSShaper]{d.writer("qos shapers"), qosShapers}
	r.Security.DoS = dosProtection{d.writer("firewall dos")}
	r.Security.Firewall = firewallSwitch{d.writer("firewall")}
	r.Security.IPv6Ports = ipv6PortEditor{d.writer("ports ipv6")}
	r.Security.MACFilterMode = macFilterMode{d.writer("firewall filters mode")}
	r.Security.MACFilters = macFilterEditor{d.writer("firewall filters")}
	r.Security.Parental = parentalEditor{d.writer("parental")}
	r.Security.Policies = router.ListerFunc[router.FirewallPolicy](d.firewallPolicies)
	r.Security.Rules = firewallRuleEditor{d.writer("firewall rules")}
	r.System.Backup = backup{d}
	r.System.FactoryReset = factoryReset{d.writer("factory-reset")}
	r.System.Firmware = router.ReaderFunc[router.Firmware](d.firmwareInfo)
	r.System.Log = categoryLog{d.writer("logs")}
	r.System.LogClear = logClear{d.writer("logs clear")}
	r.System.LogEmail = logEmail{d.writer("logs email")}
	r.System.LogExport = logExport{d}
	r.System.LogSettings = logSettings{d.writer("logs settings")}
	r.System.Password = passwordChanger{d.writer("password")}
	r.System.Ping = probe{d.writer("ping"), ping}
	r.System.Reboot = reboot{d.writer("reboot")}
	r.System.Remote = remoteEditor{d.writer("remote")}
	r.System.RemoteSwitch = remoteSwitch{d.writer("remote switch")}
	r.System.Restore = restore{d.writer("restore")}
	r.System.Settings = systemSettings{d.writer("system")}
	r.Pages = panelPages{d.fetch}
	r.System.Status = router.ReaderFunc[router.Status](d.status)
	r.System.Traceroute = probe{d.writer("traceroute"), traceroute}
	r.VoIP.Accounts = router.ListerFunc[router.VoIPAccount](d.voipAccounts)
	r.VoIP.Phone = phoneSetting{d.writer("voip phone")}
	r.VoIP.Providers = router.ListerFunc[router.VoIPProvider](d.voipProviders)
	r.VoIP.SpeedDial = speedDialEditor{d.writer("voip speed-dial")}
	r.VoIP.Status = router.ReaderFunc[router.VoIPStatus](d.voip)
	r.WiFi.FilterDevices = filterDeviceEditor{d.writer("wifi filter devices")}
	r.WiFi.Filters = filterEditor{d.writer("wifi filter")}
	r.WiFi.Networks = networkEditor{d.writer("wifi networks")}
	r.WiFi.OffTimes = offTimeEditor{d.writer("wifi schedule")}
	r.WiFi.Radios = radioEditor{d.writer("wifi radios")}
	r.WiFi.Schedule = scheduleSwitch{d.writer("wifi schedule switch")}
	r.WiFi.ScheduleClock = router.ReaderFunc[router.Clock](d.clock)
	r.WiFi.Stations = router.ListerFunc[router.Station](d.stations)
	r.WiFi.WPS = wpsEditor{d.writer("wifi wps")}
	r.WiFi.WPSPair = wpsPairing{d.writer("wifi wps pair")}
	for _, x := range d.extensions() {
		if slices.Contains(d.profile.extensions, x.Name) {
			r.Extensions = append(r.Extensions, x)
		}
	}
	return r
}

// extensions lists the features that only MitraStar routers have, sorted, one
// per line. The profile of a model says which ones it has.
func (d device) extensions() []router.Extension {
	return []router.Extension{
		router.ExtendEditor("conditional-pools", "DHCP ranges for the devices with some vendor id, such as TV decoders", poolEditor{d.writer("extra conditional-pools")}),
		router.ExtendSetting("connection-mode", "Whether the router shares one Internet connection or hands it to a single computer", connectionMode{d.writer("extra connection-mode")}),
		router.ExtendEditor("dns-routes", "Domains whose traffic uses a given internet connection", dialogEditor[dnsRoute]{d.writer("extra dns-routes"), dnsRoutes}),
		router.ExtendSetting("gpon-password", "Password that identifies the router on the fibre network", newGPONSetting(d.writer("extra gpon-password"))),
		router.ExtendSetting("multicast", "IGMP on the local network, which the operator's TV uses", multicastSettings{d.writer("extra multicast")}),
		router.ExtendSetting("nat-full-feature", "Let connections use the NAT mode that follows nat-mappings", fullFeatureSetting{d.writer("extra nat-full-feature")}),
		router.ExtendEditor("nat-mappings", "Fixed translations between local and public addresses", mappingEditor{d.writer("extra nat-mappings")}),
		router.ExtendSetting("pppoe-passthrough", "Let devices open their own PPPoE connections to the operator", pppoePassthrough{d.writer("extra pppoe-passthrough")}),
		router.ExtendSetting("rip", "RIP routing on the local network", ripSettings{d.writer("extra rip")}),
		router.ExtendSetting("snmp", "Communities, traps and SNMPv3 user", snmpSetting{d.writer("extra snmp")}),
		router.ExtendSetting("wifi-advanced-2.4", "Advanced settings of the 2.4GHz radio", d.advanced24()),
		router.ExtendSetting("wifi-advanced-5", "Advanced settings of the 5GHz radio", d.advanced5()),
	}
}

// device reads the pages of a router. Features are methods of device or, if
// they write, types that embed a writer.
type device struct {
	fetch    fetchFunc
	post     postFunc
	session  session
	recent   *recentPages // nil to always read pages again
	profile  profile
	firmware string
}

// writer is embedded by the features that write. It gives them the methods that
// do not depend on the feature.
type writer struct {
	device
	tested bool
}

func (d device) writer(feature string) writer {
	return writer{d, slices.Contains(d.profile.tested[d.firmware], feature)}
}

// Tested implements router.Tester.
func (w writer) Tested() bool { return w.tested }

// Reopen implements router.Reopener.
func (w writer) Reopen(ctx context.Context, addr netip.Addr) error {
	return w.session.Reopen(ctx, addr)
}

func (d device) page(ctx context.Context, name string) (*page, error) {
	path := "/cgi-bin/" + name
	s, err := d.fetch(ctx, path)
	if err != nil {
		return nil, err
	}
	return parsePage(name, s)
}
