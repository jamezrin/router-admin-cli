package router

import (
	"net/netip"
	"strings"
)

// Client is a device known to the router.
type Client struct {
	Name string     `json:"name,omitempty"`
	MAC  string     `json:"mac"`
	IP   netip.Addr `json:"ip,omitzero"`
	// Connection is empty if it is not known. See Locate.
	Connection Connection `json:"connection,omitempty"`
	// Band is only for WiFi.
	Band Band `json:"band,omitempty"`
}

// Connection is how a device reaches the router.
type Connection string

const (
	// Wired includes devices behind another access point that is wired.
	Wired  Connection = "wired"
	OnWiFi Connection = "wifi"
)

// Locate fills in how clients are connected, from all the WiFi stations. A
// device that is not one of them is taken as wired.
func Locate(clients []Client, stations []Station) {
	for i := range clients {
		c := &clients[i]
		c.Connection, c.Band = Wired, ""
		rate := -1
		for _, s := range stations {
			// A device that changed band may be in both lists for a while.
			if strings.EqualFold(s.MAC, c.MAC) && s.RateMbps > rate {
				c.Connection, c.Band, rate = OnWiFi, s.Band, s.RateMbps
			}
		}
	}
}

// ClientName is the input of the action that names a client.
type ClientName struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
}
