// Package cli implements the router-admin command line.
package cli

import (
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	defaultHost = "192.168.1.1"
	envHost     = "ROUTER_HOST"
	envPassword = "ROUTER_PASSWORD"
)

type app struct {
	drivers      []router.Driver
	router       string
	host         string
	passwordFile string
	json         bool
	showSecrets  bool
	timeout      time.Duration

	sessionPassword string // of the last session, to keep it out of recordings
}

// New returns the root command, supporting the routers of the given drivers.
func New(drivers []router.Driver) *cobra.Command {
	a := &app{drivers: drivers}
	root := &cobra.Command{
		Use:     "router-admin",
		Version: version(),
		Short:   "Use your home router's admin panel from the terminal",
		Long: "Use your home router's admin panel from the terminal.\n\n" +
			"The router is the one given with --router, --host or " + envHost + ", in that order, or else\n" +
			"the one saved by login without a name. The password comes from --password-file,\n" +
			envPassword + ", the system keyring if login saved it, or a prompt, in that order.\n" +
			"Commands that change the router ask first, and accept --dry-run.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	host := os.Getenv(envHost)
	if host == "" {
		host = defaultHost
	}
	f := root.PersistentFlags()
	f.StringVar(&a.router, "router", "", "name of a router saved with login")
	f.StringVar(&a.host, "host", host, "router address or URL (env "+envHost+")")
	f.StringVar(&a.passwordFile, "password-file", "", "read the password from this file")
	f.BoolVar(&a.json, "json", false, "print JSON")
	f.BoolVar(&a.showSecrets, "show-secrets", false, "show passwords and keys instead of dots when reading them")
	f.DurationVar(&a.timeout, "timeout", time.Minute, "give up after this long")

	root.AddCommand(
		a.backupCmd(),
		a.changePasswordCmd(),
		a.clientsCmd(),
		a.ddnsCmd(),
		a.detectCmd(),
		a.dmzCmd(),
		a.extraCmd(),
		a.factoryResetCmd(),
		a.featuresCmd(),
		a.fibreCmd(),
		a.firewallCmd(),
		a.firmwareCmd(),
		a.lanCmd(),
		a.leasesCmd(),
		a.loginCmd(),
		a.logoutCmd(),
		a.logsCmd(),
		a.natCmd(),
		a.parentalCmd(),
		a.pingCmd(),
		a.portsCmd(),
		a.qosCmd(),
		a.rebootCmd(),
		a.recordCmd(),
		a.remoteCmd(),
		a.restoreCmd(),
		a.routesCmd(),
		a.statusCmd(),
		a.systemCmd(),
		a.tracerouteCmd(),
		a.trafficCmd(),
		a.upnpCmd(),
		a.voipCmd(),
		a.wanCmd(),
		a.wifiCmd(),
	)
	return root
}
