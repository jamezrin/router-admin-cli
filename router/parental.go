package router

// ParentalRule blocks a device at certain times.
type ParentalRule struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	MAC  string `json:"mac"`
	Days Days   `json:"days"`
	// The device is blocked between From and To of each day.
	From TimeOfDay `json:"from"`
	To   TimeOfDay `json:"to"`
}

func (r ParentalRule) WithoutID() ParentalRule {
	r.ID = ""
	return r
}
