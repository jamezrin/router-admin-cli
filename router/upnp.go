package router

// UPnP lets devices open ports by themselves. While Enabled is off, the rest
// has no effect.
type UPnP struct {
	Enabled bool `json:"enabled"`
	// Notify announces the service to the network.
	Notify bool `json:"notify"`
	// PortForwarding lets devices create port forwarding rules.
	PortForwarding bool `json:"port_forwarding"`
}
