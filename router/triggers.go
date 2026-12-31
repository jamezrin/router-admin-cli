package router

// PortTrigger opens ports to whichever device makes an outgoing connection to
// the trigger ports, for as long as it uses them.
type PortTrigger struct {
	// ID is assigned by the router and may change when other rules do.
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Trigger         PortRange `json:"trigger"`
	TriggerProtocol Protocol  `json:"trigger_protocol"`
	Open            PortRange `json:"open"`
	OpenProtocol    Protocol  `json:"open_protocol"`
	Enabled         bool      `json:"enabled"`
}

func (t PortTrigger) WithoutID() PortTrigger {
	t.ID = ""
	return t
}
