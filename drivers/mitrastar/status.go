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
		Model:    p.text("ModelName_Value_ConnectionStatus"),
		Firmware: p.text(firmwareID),
		Serial:   p.optional("Serial_number_Value"),
		MAC:      mac(p.optional("MACAddressColon_Value_ConnectionStatus")),
		UptimeSeconds: 86400*p.int("MLG_Status_SysUpTime_Days_Value") +
			3600*p.int("MLG_Status_SysUpTime_Hours_Value") +
			60*p.int("MLG_Status_SysUpTime_Minutes_Value"),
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
	ponUptime := p.optional("MLG_Home_PonUp_Value")
	if p.err != nil {
		return router.Status{}, p.err
	}

	// Only the operator's page reports optical levels.
	op, err := d.page(ctx, "deviceinfo.cgi")
	if err != nil {
		return router.Status{}, err
	}
	s.Optical = &router.Optical{
		RxPowerDBm:    op.floatVar("opticalRX"),
		TxPowerDBm:    op.floatVar("opticalTX"),
		TemperatureC:  op.floatVar("opticaltemperature"),
		VoltageV:      op.floatVar("opticalvoltage"),
		UptimeSeconds: parseUptime(ponUptime),
	}
	return s, op.err
}
