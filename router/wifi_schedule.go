package router

import "time"

// WiFiOffTime is a time when the router turns its WiFi off.
type WiFiOffTime struct {
	// ID is assigned by the router.
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
	Days    Days      `json:"days"`
	From    TimeOfDay `json:"from"`
	To      TimeOfDay `json:"to"`
}

func (t WiFiOffTime) WithoutID() WiFiOffTime {
	t.ID = ""
	return t
}

// WiFiSchedule is the switch of all the times when the WiFi is off.
type WiFiSchedule struct {
	Enabled bool `json:"enabled"`
	// Force turns the WiFi off even if there are devices on it.
	Force bool `json:"force"`
}

// Clock is the one that a schedule follows, which may be wrong or in another
// time zone.
type Clock struct {
	Time time.Time `json:"time"`
}
