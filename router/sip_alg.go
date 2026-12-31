package router

// SIPALG is the switch that makes the router rewrite the SIP messages of phones
// on the network.
type SIPALG struct {
	Enabled bool `json:"enabled"`
}
