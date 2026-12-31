package router

// WPS tells whether devices can join the main network of a radio without its
// key, with a button.
type WPS struct {
	Radio   string `json:"radio"` // the name of a Radio
	Band    Band   `json:"band"`
	Enabled bool   `json:"enabled"`
}

func (w WPS) WithoutID() WPS { return w }

// WPSPairing lets one device join, as the button of the router does.
type WPSPairing struct {
	Band Band `json:"band"`
	// Radio is only needed if the router has two on that band.
	Radio string `json:"radio,omitempty"`
}
