package router

// Firewall is the main switch of the router's firewall.
type Firewall struct {
	Enabled bool `json:"enabled"`
}

// FirewallAction is what happens to matching traffic.
type FirewallAction string

const (
	FirewallAllow  FirewallAction = "allow"
	FirewallDrop   FirewallAction = "drop"   // silently
	FirewallReject FirewallAction = "reject" // telling the sender
)

// FirewallPolicy is what the firewall does with traffic of an interface that
// none of its rules match.
type FirewallPolicy struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	IPVersion int            `json:"ip_version"`
	Interface string         `json:"interface"` // as the router calls it
	Direction string         `json:"direction"` // in or out
	Action    FirewallAction `json:"action"`
	Rules     int            `json:"rules"` // rules that come before the policy
}

// DoSProtection limits floods of packets. Counts are per second.
type DoSProtection struct {
	Enabled      bool `json:"enabled"`
	TCP          int  `json:"tcp_per_second"`
	UDP          int  `json:"udp_per_second"`
	ICMP         int  `json:"icmp_per_second"`
	ICMPRedirect bool `json:"icmp_redirect"`
	Log          bool `json:"log"`
}
