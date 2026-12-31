package router

// NATSettings apply to all connections.
type NATSettings struct {
	// Loopback lets devices on the LAN use the public address of a forwarded
	// port.
	Loopback bool `json:"loopback"`
}
