package router

// MACFilter is a device in the list of the router's MAC filter, which applies
// to wired and WiFi devices alike.
type MACFilter struct {
	ID        string          `json:"id"`
	MAC       string          `json:"mac"`
	Interface string          `json:"interface"`
	Direction FilterDirection `json:"direction"`
	Enabled   bool            `json:"enabled"`
}

func (f MACFilter) WithoutID() MACFilter {
	f.ID = ""
	return f
}

// FilterDirection is the traffic of an interface that a filter looks at.
type FilterDirection string

const (
	FilterIn   FilterDirection = "in" // entering the router
	FilterOut  FilterDirection = "out"
	FilterBoth FilterDirection = "both"
)

// MACFilterMode says what the list of MAC filters means.
type MACFilterMode struct {
	Mode FilterMode `json:"mode"`
}

type FilterMode string

const (
	FilterOff   FilterMode = "off"
	FilterDeny  FilterMode = "deny"  // block the devices listed
	FilterAllow FilterMode = "allow" // block all the others
)

// MACFilterLimits are the limits of the list of MAC filters.
type MACFilterLimits struct {
	ListLimits
	Interfaces []string `json:"interfaces"`
}
