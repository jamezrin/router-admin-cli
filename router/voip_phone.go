package router

// PhoneSettings are those of the sockets for analogue phones.
type PhoneSettings struct {
	// Region is the country whose tones and voltages are used, such as "ES".
	Region string `json:"region"`
	// CallService is how the keys for call waiting, holding and so on work.
	CallService CallService `json:"call_service"`
}

// CallService is a convention for the keys pressed during a call.
type CallService string

const (
	CallServiceEurope CallService = "europe"
	CallServiceUSA    CallService = "usa"
)

// SpeedDial is a number that can be dialled with a short key. Adding one with a
// key that is taken is an error.
type SpeedDial struct {
	// Key counts from 1.
	Key    int    `json:"key"`
	Number string `json:"number"`
	Name   string `json:"name"`
}

func (s SpeedDial) WithoutID() SpeedDial { return s }
