package router

import "net/netip"

// LANAlias is a second address of the router on the local network, for devices
// that have an address of another network.
type LANAlias struct {
	// ID is assigned by the router.
	ID string `json:"id"`
	// Address is the one of the router and the size of its network.
	Address netip.Prefix `json:"address"`
	Enabled bool         `json:"enabled"`
}

func (a LANAlias) WithoutID() LANAlias {
	a.ID = ""
	return a
}
