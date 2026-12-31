package router

import (
	"context"
	"errors"
	"io"
)

// ErrUnsupported means the model or firmware does not offer a feature.
var ErrUnsupported = errors.New("not supported by this router")

// Router is an open session with a router. Features are grouped by area, and a
// nil feature is one the router does not support: use Get and List, which turn
// that into ErrUnsupported. Features that can be changed also implement
// Editor or Setting: use Editable or Changeable to find out. For things that are
// neither, there are Action, Downloader and Uploader.
//
// Data types have one file per feature. Fields a router does not report are
// left empty, or nil where the zero value would be a plausible reading.
type Router struct {
	System  System
	Network Network
	WiFi    WiFi
	NAT     NAT
	VoIP    VoIP
	QoS     QoS

	Security Security

	// Extensions are the features that only this family of routers has.
	Extensions []Extension

	// Pages is nil if the driver does not give access to the panel's pages.
	Pages Pages

	// Closer ends the session. Routers often allow very few at a time.
	io.Closer
}

// The tag of a feature is its name for people, and the command that uses it.
// Areas keep one blank line between features, sorted by field name, so that
// features added in parallel rarely conflict.

type System struct {
	// Backup downloads the settings, passwords included.
	Backup Downloader `feature:"backup"`

	// FactoryReset also erases what the operator configured.
	FactoryReset Action[None, None] `feature:"factory-reset"`

	Firmware Reader[Firmware] `feature:"firmware"`

	// Log may also be a CategoryLog: use ByCategory to find out.
	Log Lister[LogEntry] `feature:"logs"`

	LogClear Action[None, None] `feature:"logs clear"`

	// LogEmail sends the log now, as set in LogSettings.
	LogEmail Action[None, None] `feature:"logs email"`

	LogExport Downloader `feature:"logs export"`

	LogSettings Reader[LogSettings] `feature:"logs settings"`

	Password Action[PasswordChange, None] `feature:"password"`

	Ping Action[Probe, string] `feature:"ping"`

	Reboot Action[None, None] `feature:"reboot"`

	Remote Lister[RemoteService] `feature:"remote"`

	RemoteSwitch Reader[RemoteSwitch] `feature:"remote switch"`

	// Restore takes a file from Backup.
	Restore Uploader `feature:"restore"`

	Settings Reader[SystemSettings] `feature:"system"`

	Status Reader[Status] `feature:"status"`

	Traceroute Action[Probe, string] `feature:"traceroute"`
}

type Network struct {
	Clients Lister[Client] `feature:"clients"`

	// DDNS is dynamic DNS.
	DDNS Reader[DynamicDNS] `feature:"ddns"`

	DDNSStatus Reader[DynamicDNSStatus] `feature:"ddns status"`

	Fibre Reader[Fibre] `feature:"fibre"`

	LAN Reader[LAN] `feature:"lan"`

	LANAliases Lister[LANAlias] `feature:"lan aliases"`

	LANIPv6 Reader[LANIPv6] `feature:"lan ipv6"`

	Leases Lister[StaticLease] `feature:"leases"`

	RenameClient Action[ClientName, None] `feature:"clients rename"`

	Routes Lister[Route] `feature:"routes"`

	// StaticDHCP is nil if static leases are always honoured.
	StaticDHCP Reader[StaticDHCP] `feature:"leases switch"`

	StaticRoutes Lister[StaticRoute] `feature:"routes static"`

	Traffic Lister[Traffic] `feature:"traffic"`

	Tunnel Reader[Tunnel] `feature:"wan tunnel"`

	TunnelStatus Reader[TunnelStatus] `feature:"wan tunnel status"`

	WAN Lister[WAN] `feature:"wan"`

	WANConnections Lister[WANConnection] `feature:"wan show"`

	WANReconnect Action[WANReconnect, WANReconnected] `feature:"wan reconnect"`
}

type WiFi struct {
	FilterDevices Lister[WiFiFilterDevice] `feature:"wifi filter devices"`

	Filters Lister[WiFiFilter] `feature:"wifi filter"`

	Networks Lister[WiFiNetwork] `feature:"wifi networks"`

	OffTimes Lister[WiFiOffTime] `feature:"wifi schedule"`

	Radios Lister[Radio] `feature:"wifi radios"`

	// Schedule is nil if the off times are always honoured.
	Schedule Reader[WiFiSchedule] `feature:"wifi schedule switch"`

	ScheduleClock Reader[Clock] `feature:"wifi schedule clock"`

	Stations Lister[Station] `feature:"wifi stations"`

	WPS Lister[WPS] `feature:"wifi wps"`

	WPSPair Action[WPSPairing, None] `feature:"wifi wps pair"`
}

type NAT struct {
	DMZ Reader[DMZ] `feature:"dmz"`

	Forwards Lister[PortForward] `feature:"ports"`

	SIPALG Reader[SIPALG] `feature:"nat sip-alg"`

	Sessions Lister[ClientSessions] `feature:"traffic sessions"`

	Settings Reader[NATSettings] `feature:"nat"`

	Triggers Lister[PortTrigger] `feature:"ports triggers"`

	UPnP Reader[UPnP] `feature:"upnp"`
}

type VoIP struct {
	Accounts Lister[VoIPAccount] `feature:"voip accounts"`

	Phone Reader[PhoneSettings] `feature:"voip phone"`

	Providers Lister[VoIPProvider] `feature:"voip providers"`

	SpeedDial Lister[SpeedDial] `feature:"voip speed-dial"`

	Status Reader[VoIPStatus] `feature:"voip"`
}

type Security struct {
	DoS Reader[DoSProtection] `feature:"firewall dos"`

	Firewall Reader[Firewall] `feature:"firewall"`

	IPv6Ports Lister[IPv6Port] `feature:"ports ipv6"`

	MACFilterMode Reader[MACFilterMode] `feature:"firewall filters mode"`

	MACFilters Lister[MACFilter] `feature:"firewall filters"`

	Parental Lister[ParentalRule] `feature:"parental"`

	Policies Lister[FirewallPolicy] `feature:"firewall policies"`

	Rules Lister[FirewallRule] `feature:"firewall rules"`
}

type QoS struct {
	// Classes are in the order in which the router tries them.
	Classes Lister[QoSClass] `feature:"qos classes"`

	Queues Lister[QoSQueue] `feature:"qos queues"`

	Scheduler Reader[QoSScheduler] `feature:"qos scheduler"`

	Settings Reader[QoSSettings] `feature:"qos"`

	Shapers Lister[QoSShaper] `feature:"qos shapers"`
}

// Reader reads a single value, such as the LAN settings.
type Reader[T any] interface {
	Get(ctx context.Context) (T, error)
}

// Lister reads a list of things, such as port forwards.
type Lister[T any] interface {
	List(ctx context.Context) ([]T, error)
}

// ReaderFunc adapts a function to Reader.
type ReaderFunc[T any] func(ctx context.Context) (T, error)

func (f ReaderFunc[T]) Get(ctx context.Context) (T, error) { return f(ctx) }

// ListerFunc adapts a function to Lister.
type ListerFunc[T any] func(ctx context.Context) ([]T, error)

func (f ListerFunc[T]) List(ctx context.Context) ([]T, error) { return f(ctx) }

// Get reads r, or returns ErrUnsupported if the router lacks the feature.
func Get[T any](ctx context.Context, r Reader[T]) (T, error) {
	if r == nil {
		var zero T
		return zero, ErrUnsupported
	}
	return r.Get(ctx)
}

// List reads l, or returns ErrUnsupported if the router lacks the feature.
func List[T any](ctx context.Context, l Lister[T]) ([]T, error) {
	if l == nil {
		return nil, ErrUnsupported
	}
	return l.List(ctx)
}
