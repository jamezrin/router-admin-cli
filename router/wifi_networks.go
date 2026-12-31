package router

// WiFiNetwork is one SSID on one radio. Keys are deliberately left out.
type WiFiNetwork struct {
	// ID is assigned by the router.
	ID       string `json:"id"`
	SSID     string `json:"ssid"`
	Radio    string `json:"radio"` // the name of a Radio
	Band     Band   `json:"band"`
	Enabled  bool   `json:"enabled"`
	Security string `json:"security"`
}

func (n WiFiNetwork) WithoutID() WiFiNetwork {
	n.ID = ""
	return n
}
