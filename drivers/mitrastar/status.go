package mitrastar

import (
	"context"
	"fmt"

	"github.com/jamezrin/router-admin-cli/router"
)

const firmwareID = "MLG_FirmwareVersion_Value_ConnectionStatus"

func (d device) readFirmware(ctx context.Context) (string, error) {
	p, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return "", err
	}
	return p.text(firmwareID), p.err
}

func (d device) status(ctx context.Context) (router.Status, error) {
	p, err := d.page(ctx, "statusview.cgi")
	if err != nil {
		return router.Status{}, err
	}
	s := router.Status{
		Model:         p.text("ModelName_Value_ConnectionStatus"),
		Firmware:      p.text(firmwareID),
		Serial:        p.optional("Serial_number_Value"),
		MAC:           mac(p.optional("MACAddressColon_Value_ConnectionStatus")),
		UptimeSeconds: p.systemUptime(),
		CPUPercent:    p.percent("MLG_Home_CPU_Value"),
		MemoryPercent: p.percent("MLG_Home_MemUsage_Value"),
	}
	for i := 1; p.has(fmt.Sprintf("MLG_Home_LAN%d_Status_Value", i)); i++ {
		port := router.Port{
			Name: fmt.Sprintf("LAN%d", i),
			Up:   p.text(fmt.Sprintf("MLG_Home_LAN%d_Status_Value", i)) == "Up",
		}
		if port.Up {
			port.Rate = p.optional(fmt.Sprintf("MLG_Home_LAN%d_Rate_Value", i))
		}
		s.Ports = append(s.Ports, port)
	}
	if n := d.profile.ethernetPorts; n != 0 && len(s.Ports) != n {
		p.fail("found %d Ethernet ports instead of %d", len(s.Ports), n)
	}
	if up := p.optional("MLG_Home_PonUp_Value"); up != "" {
		s.FibreUptimeSeconds = new(parseUptime(up))
	}
	return s, p.err
}

// systemUptime adds up the parts of the uptime, of which the router leaves out
// those that are zero.
func (p *page) systemUptime() (seconds int64) {
	found := false
	for unit, n := range map[string]int64{"Days": 86400, "Hours": 3600, "Minutes": 60} {
		if id := "MLG_Status_SysUpTime_" + unit + "_Value"; p.has(id) {
			seconds += n * p.int(id)
			found = true
		}
	}
	if !found && !p.has("MLG_Home_SysUp") {
		p.fail("uptime not found")
	}
	return seconds
}

// fibre reads the only page with the optical levels, which is a slow one.
func (d device) fibre(ctx context.Context) (router.Fibre, error) {
	p, err := d.page(ctx, "deviceinfo.cgi")
	if err != nil {
		return router.Fibre{}, err
	}
	f := router.Fibre{
		RxPowerDBm:   p.floatVar("opticalRX"),
		TxPowerDBm:   p.floatVar("opticalTX"),
		TemperatureC: p.floatVar("opticaltemperature"),
		VoltageV:     p.floatVar("opticalvoltage"),
	}
	return f, p.err
}
