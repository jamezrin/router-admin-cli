package mitrastar

// profile holds what differs between models. Add one only for a model that
// somebody can test.
type profile struct {
	// name is the one on the label.
	name string

	// tested maps each firmware to the features whose changes were tried on
	// real hardware. The others can be read, and changed only at the user's
	// risk. Add a feature here once it was tried, never before.
	tested map[string][]string

	// extensions are the names of those that the model has.
	extensions []string

	ethernetPorts int // 0 if unknown
	ssidsPerBand  int // as listed by the panel, 0 if unknown

	maxForwards int
	maxLeases   int
}

// profiles are by the model that the login page gives.
var profiles = map[string]profile{
	"GPT2742GX4X5v6": gpt2742gx4x5v6,
}

var gpt2742gx4x5v6 = profile{
	name: "GPT-2742GX4X5 v6",
	tested: map[string][]string{
		"GL_g2.5_100XNT0b23": {
			"clients rename",
			"dmz",
			"extra dns-routes",
			"extra nat-full-feature",
			"extra nat-mappings",
			"extra snmp",
			"firewall dos",
			"firewall filters",
			"firewall rules",
			"leases",
			"leases switch",
			"logs settings",
			"nat",
			"nat sip-alg",
			"parental",
			"ping",
			"ports",
			"ports ipv6",
			"ports triggers",
			"qos",
			"qos classes",
			"qos queues",
			"qos scheduler",
			"qos shapers",
			"reboot",
			"remote",
			"remote switch",
			"routes static",
			"system",
			"traceroute",
			"upnp",
			"voip speed-dial",
		},
	},
	extensions: []string{
		"conditional-pools",
		"connection-mode",
		"dns-routes",
		"gpon-password",
		"multicast",
		"nat-full-feature",
		"nat-mappings",
		"pppoe-passthrough",
		"rip",
		"snmp",
		"wifi-advanced-2.4",
		"wifi-advanced-5",
	},
	ethernetPorts: 4,
	ssidsPerBand:  3,
	maxForwards:   80,
	maxLeases:     8,
}

// profileOf returns the profile of a model, or false and a guess for one that
// nobody tested: it may read well enough, but writing to it is a gamble.
func profileOf(model string) (profile, bool) {
	if p, ok := profiles[model]; ok {
		return p, true
	}
	return profile{name: model, maxForwards: gpt2742gx4x5v6.maxForwards, maxLeases: gpt2742gx4x5v6.maxLeases}, false
}
