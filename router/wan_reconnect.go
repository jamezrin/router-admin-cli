package router

import "net/netip"

// WANReconnect says which connection to restart.
type WANReconnect struct {
	// Name may be empty if only one connection can be restarted.
	Name string `json:"name"`
}

// WANReconnected is a connection that came back. The operator may give it the
// same address.
type WANReconnected struct {
	Name   string     `json:"name"`
	Before netip.Addr `json:"before,omitzero"`
	After  netip.Addr `json:"after"`
}
