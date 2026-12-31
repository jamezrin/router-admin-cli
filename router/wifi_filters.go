package router

// WiFiFilter tells which devices can join a network, by MAC address. It is a
// convenience and no protection, as devices can lie about their address.
type WiFiFilter struct {
	Network string     `json:"network"` // the ID of a WiFiNetwork
	SSID    string     `json:"ssid"`
	Band    Band       `json:"band"`
	Mode    FilterMode `json:"mode"`
}

func (f WiFiFilter) WithoutID() WiFiFilter { return f }

// WiFiFilterDevice is a device in the list of the filter of a network. Routers
// keep the list while the filter is off.
type WiFiFilterDevice struct {
	Network string `json:"network"` // the ID of a WiFiNetwork
	SSID    string `json:"ssid"`
	Band    Band   `json:"band"`
	MAC     string `json:"mac"`
}

func (d WiFiFilterDevice) WithoutID() WiFiFilterDevice { return d }
