package router

// Band is a WiFi frequency band.
type Band string

const (
	Band24 Band = "2.4GHz"
	Band5  Band = "5GHz"
	Band6  Band = "6GHz"
)

type Radio struct {
	// Name identifies the radio, such as "radio0", as a router may have two on
	// the same band.
	Name    string `json:"name"`
	Band    Band   `json:"band"`
	Enabled bool   `json:"enabled"`
	Channel int    `json:"channel,omitempty"`
	Mode    string `json:"mode,omitempty"`
	MAC     string `json:"mac,omitempty"`
}
