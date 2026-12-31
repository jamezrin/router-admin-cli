package router

// VoIPStatus describes the phone service.
type VoIPStatus struct {
	Accounts []SIPAccount `json:"accounts"`
	Phones   []Phone      `json:"phones"`
}

// SIPAccount is a phone line. Times are as the router writes them.
type SIPAccount struct {
	Name             string `json:"name"`
	Registered       bool   `json:"registered"`
	LastRegistration string `json:"last_registration,omitempty"`
	URL              string `json:"url,omitempty"`
	LastIncoming     string `json:"last_incoming,omitempty"`
	LastOutgoing     string `json:"last_outgoing,omitempty"`
	Call             Call   `json:"call"`
}

// Call is what a line is doing now. Only Status is set when it is idle.
type Call struct {
	Status   string `json:"status"`
	Peer     string `json:"peer,omitempty"`
	Duration string `json:"duration,omitempty"`
	Codec    string `json:"codec,omitempty"`
}

// Phone is a socket for an analogue phone, with the numbers it uses.
type Phone struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Outgoing string `json:"outgoing,omitempty"`
	Incoming string `json:"incoming,omitempty"`
}
