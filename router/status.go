package router

type Status struct {
	Model         string `json:"model"`
	Firmware      string `json:"firmware"`
	Serial        string `json:"serial,omitempty"`
	MAC           string `json:"mac,omitempty"`
	UptimeSeconds int64  `json:"uptime_seconds"`
	CPUPercent    *int   `json:"cpu_percent,omitempty"`
	MemoryPercent *int   `json:"memory_percent,omitempty"`
	// FibreUptimeSeconds is nil without a fibre port.
	FibreUptimeSeconds *int64 `json:"fibre_uptime_seconds,omitempty"`
	Ports              []Port `json:"ports,omitempty"`
}

// Fibre describes the signal of a fibre link.
type Fibre struct {
	RxPowerDBm   float64 `json:"rx_power_dbm"`
	TxPowerDBm   float64 `json:"tx_power_dbm"`
	TemperatureC float64 `json:"temperature_c"`
	VoltageV     float64 `json:"voltage_v"`
}

// Port is a physical Ethernet port.
type Port struct {
	Name string `json:"name"`
	Up   bool   `json:"up"`
	Rate string `json:"rate,omitempty"`
}
