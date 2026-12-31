package router

// WiFiNetwork is one SSID on one band. Keys are deliberately left out.
type WiFiNetwork struct {
	SSID     string `json:"ssid"`
	Band     Band   `json:"band"`
	Enabled  bool   `json:"enabled"`
	Security string `json:"security"`
}
