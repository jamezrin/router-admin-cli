package router

// Band is a WiFi frequency band.
type Band string

const (
	Band24 Band = "2.4GHz"
	Band5  Band = "5GHz"
	Band6  Band = "6GHz"
)

// Radio is a WiFi transmitter with its settings.
type Radio struct {
	// Name identifies the radio, such as "radio0", as a router may have two on
	// the same band.
	Name    string `json:"name"`
	Band    Band   `json:"band"`
	Enabled bool   `json:"enabled"`
	// Channel is the one in use, or the fixed one. It is 0 if unknown.
	Channel int `json:"channel,omitempty"`
	// AutoChannel means that the router chooses the channel, so writing Channel
	// has no effect.
	AutoChannel bool `json:"auto_channel"`
	// WidthMHz is the widest channel that the radio uses, or 0 if unknown.
	WidthMHz int `json:"width_mhz,omitempty"`
	// Mode is the set of 802.11 standards, such as "ax" or "b+g+n".
	Mode string `json:"mode,omitempty"`
	// TxPowerPercent is 0 if the router does not tell.
	TxPowerPercent int    `json:"tx_power_percent,omitempty"`
	MAC            string `json:"mac,omitempty"`
}

// WithoutID leaves out an automatic channel, which may change at any time.
func (r Radio) WithoutID() Radio {
	if r.AutoChannel {
		r.Channel = 0
	}
	return r
}
