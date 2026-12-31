package router

// VoIPAccount is a phone number that the router registers with a provider.
type VoIPAccount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
	Number   string `json:"number"`
}

// VoIPProvider is the service that VoIP accounts connect to. Addresses are
// "host:port", or empty if there is none.
type VoIPProvider struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Domain    string `json:"domain"`
	Server    string `json:"server"`
	Registrar string `json:"registrar"`
	// Proxy is the outbound proxy.
	Proxy     string `json:"proxy,omitempty"`
	LocalPort uint16 `json:"local_port"`
	Transport string `json:"transport"`
	// RTP are the ports for the audio.
	RTP PortRange `json:"rtp_ports"`
	// DTMF is how the keys pressed during a call are sent, such as "RFC2833".
	DTMF string `json:"dtmf"`
	// Fax is how faxes are sent: "T38" or "G711".
	Fax           string `json:"fax"`
	ExpirySeconds int    `json:"expiry_seconds"`
}
