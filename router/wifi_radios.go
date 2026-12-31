package router

// Band is a WiFi frequency band.
type Band string

const (
	Band24 Band = "2.4GHz"
	Band5  Band = "5GHz"
)

type Radio struct {
	Band    Band   `json:"band"`
	Enabled bool   `json:"enabled"`
	Channel int    `json:"channel,omitempty"`
	Mode    string `json:"mode,omitempty"`
	MAC     string `json:"mac,omitempty"`
}
