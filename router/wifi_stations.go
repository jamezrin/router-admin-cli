package router

import (
	"net/netip"
)

// Station is a device connected over WiFi.
type Station struct {
	MAC      string     `json:"mac"`
	IP       netip.Addr `json:"ip,omitzero"`
	SSID     string     `json:"ssid"`
	Band     Band       `json:"band"`
	RateMbps int        `json:"rate_mbps"`
	RSSIDBm  int        `json:"rssi_dbm"`
}
