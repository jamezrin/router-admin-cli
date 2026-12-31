package router

import "net/netip"

// StaticRoute sends the traffic for a network, IPv4 or IPv6, through a gateway
// or an interface.
type StaticRoute struct {
	// ID is assigned by the router and may change when other routes do.
	ID          string       `json:"id"`
	Destination netip.Prefix `json:"destination"`
	// Gateway is not valid if the destination is directly connected.
	Gateway   netip.Addr `json:"gateway,omitzero"`
	Interface string     `json:"interface"`
	// Metric breaks ties between routes: the lowest wins. It is 0 on routers
	// that have none.
	Metric int `json:"metric"`
}

func (r StaticRoute) WithoutID() StaticRoute {
	r.ID = ""
	return r
}
