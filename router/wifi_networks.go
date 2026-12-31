package router

// The security modes that drivers should use for WiFiNetwork.Security. A mode
// that has none of these names, such as one with a RADIUS server, keeps the name
// that the router gives it.
const (
	SecurityOpen     = "open"
	SecurityOpenOWE  = "open+owe"
	SecurityOWE      = "owe" // no key, but encrypted
	SecurityWEP      = "wep"
	SecurityWPA      = "wpa"
	SecurityWPAWPA2  = "wpa+wpa2"
	SecurityWPA2     = "wpa2"
	SecurityWPA2WPA3 = "wpa2+wpa3"
	SecurityWPA3     = "wpa3"
)

// WiFiNetwork is one SSID on one radio.
type WiFiNetwork struct {
	// ID is assigned by the router.
	ID    string `json:"id"`
	SSID  string `json:"ssid"`
	Radio string `json:"radio"` // the name of a Radio
	Band  Band   `json:"band"`
	// Enabled is false if the network or its radio is off.
	Enabled  bool   `json:"enabled"`
	Security string `json:"security"`
	// Key is empty if the network has none.
	Key Secret `json:"key,omitzero"`
	// Hidden networks do not announce their name.
	Hidden bool `json:"hidden,omitempty"`
	// Isolated networks keep their devices away from the others.
	Isolated bool `json:"isolated,omitempty"`
}

func (n WiFiNetwork) WithoutID() WiFiNetwork {
	n.ID = ""
	return n
}
