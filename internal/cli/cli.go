// Package cli implements the router-admin command line.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	defaultHost = "192.168.1.1"
	envHost     = "ROUTER_HOST"
	envPassword = "ROUTER_PASSWORD"
)

type app struct {
	drivers      []router.Driver
	host         string
	passwordFile string
	json         bool
	timeout      time.Duration
}

// New returns the root command, supporting the routers of the given drivers.
func New(drivers []router.Driver) *cobra.Command {
	a := &app{drivers: drivers}
	root := &cobra.Command{
		Use:   "router-admin",
		Short: "Use your home router's admin panel from the terminal",
		Long: "Use your home router's admin panel from the terminal.\n\n" +
			"The password comes from --password-file, " + envPassword + " or a prompt, in that order.\n" +
			"Only the ports subcommands change settings. They ask first, and accept --dry-run.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	host := os.Getenv(envHost)
	if host == "" {
		host = defaultHost
	}
	f := root.PersistentFlags()
	f.StringVar(&a.host, "host", host, "router address or URL (env "+envHost+")")
	f.StringVar(&a.passwordFile, "password-file", "", "read the password from this file")
	f.BoolVar(&a.json, "json", false, "print JSON")
	f.DurationVar(&a.timeout, "timeout", time.Minute, "give up after this long")

	wifi := &cobra.Command{Use: "wifi", Short: "WiFi radios, networks and stations"}
	wifi.AddCommand(
		listCmd(a, "radios", "Show the WiFi radios", func(r *router.Router) router.Lister[router.Radio] { return r.WiFi.Radios }, radioTable),
		listCmd(a, "networks", "List WiFi networks (keys are never shown)", func(r *router.Router) router.Lister[router.WiFiNetwork] { return r.WiFi.Networks }, networkTable),
		listCmd(a, "stations", "List devices connected over WiFi", func(r *router.Router) router.Lister[router.Station] { return r.WiFi.Stations }, stationTable),
	)
	ports := listCmd(a, "ports", "List and change port forwarding rules", func(r *router.Router) router.Lister[router.PortForward] { return r.NAT.Forwards }, forwardTable)
	ports.AddCommand(a.portCmds()...)
	root.AddCommand(
		a.detectCmd(),
		getCmd(a, "status", "Show model, firmware, load, fibre and port status", func(r *router.Router) router.Reader[router.Status] { return r.System.Status }, statusTable),
		getCmd(a, "lan", "Show LAN and DHCP settings", func(r *router.Router) router.Reader[router.LAN] { return r.Network.LAN }, lanTable),
		listCmd(a, "wan", "List WAN connections", func(r *router.Router) router.Lister[router.WAN] { return r.Network.WAN }, wanTable),
		listCmd(a, "clients", "List devices on the network", func(r *router.Router) router.Lister[router.Client] { return r.Network.Clients }, clientTable),
		listCmd(a, "leases", "List static DHCP leases", func(r *router.Router) router.Lister[router.StaticLease] { return r.Network.Leases }, leaseTable),
		listCmd(a, "traffic", "Show bytes sent and received per interface", func(r *router.Router) router.Lister[router.Traffic] { return r.Network.Traffic }, trafficTable),
		ports,
		wifi,
	)
	return root
}

// getCmd builds a command that shows one feature with a single value.
func getCmd[T any](a *app, use, short string, pick func(*router.Router) router.Reader[T], table func(T) [][]string) *cobra.Command {
	return a.featureCmd(use, short, func(ctx context.Context, r *router.Router) (any, [][]string, error) {
		v, err := router.Get(ctx, pick(r))
		if err != nil {
			return nil, nil, err
		}
		return v, table(v), nil
	})
}

// listCmd builds a command that shows one feature with many values. The first
// table row is the header.
func listCmd[T any](a *app, use, short string, pick func(*router.Router) router.Lister[T], table func([]T) [][]string) *cobra.Command {
	return a.featureCmd(use, short, func(ctx context.Context, r *router.Router) (any, [][]string, error) {
		v, err := router.List(ctx, pick(r))
		if err != nil {
			return nil, nil, err
		}
		if v == nil {
			v = []T{} // [] rather than null in JSON
		}
		return v, table(v), nil
	})
}

type readFunc func(context.Context, *router.Router) (value any, table [][]string, err error)

func (a *app) featureCmd(use, short string, read readFunc) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var (
				v     any
				table [][]string
			)
			err := a.session(cmd, func(ctx context.Context, r *router.Router) (err error) {
				v, table, err = read(ctx, r)
				return err
			})
			if err != nil {
				return err
			}
			return a.print(cmd.OutOrStdout(), v, table)
		},
	}
}

// session logs in, runs f and logs out. The context given to f has the
// command's timeout.
func (a *app) session(cmd *cobra.Command, f func(context.Context, *router.Router) error) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
	defer cancel()
	base := baseURL(a.host)
	d, _, err := router.Detect(ctx, a.drivers, base)
	if err != nil {
		return fmt.Errorf("%s: %w", a.host, err)
	}
	password, err := a.password(cmd.Context(), cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	// Time spent typing the password does not count.
	ctx, cancel = context.WithTimeout(cmd.Context(), a.timeout)
	defer cancel()
	r, err := d.Open(ctx, base, router.Credentials{Password: password})
	if err != nil {
		return err
	}
	err = f(ctx, r)
	if cerr := r.Close(); cerr != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning: could not log out:", cerr)
	}
	return err
}

func (a *app) detectCmd() *cobra.Command {
	return &cobra.Command{
		Use: "detect", Short: "Identify the router without logging in", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), a.timeout)
			defer cancel()
			_, id, err := router.Detect(ctx, a.drivers, baseURL(a.host))
			if err != nil {
				return fmt.Errorf("%s: %w", a.host, err)
			}
			return a.print(cmd.OutOrStdout(), id, [][]string{
				{"Vendor", id.Vendor}, {"Model", id.Model}, {"Driver", id.Driver}, {"Tested", yesNo(id.Tested)},
			})
		},
	}
}

func (a *app) password(ctx context.Context, prompt io.Writer) (string, error) {
	if a.passwordFile != "" {
		b, err := os.ReadFile(a.passwordFile)
		if err != nil {
			return "", err
		}
		return nonEmpty(strings.TrimRight(string(b), "\r\n"))
	}
	if p := os.Getenv(envPassword); p != "" {
		return p, nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", fmt.Errorf("no password: use --password-file or %s", envPassword)
	}
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	fmt.Fprint(prompt, "Router password: ")
	p, err := await(ctx, func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})
	fmt.Fprintln(prompt)
	if err != nil {
		_ = term.Restore(fd, state) // an interrupted read leaves echo off
		return "", err
	}
	return nonEmpty(p)
}

// await returns the result of read, or stops waiting for it when ctx is
// cancelled: reading from a terminal cannot be interrupted.
func await(ctx context.Context, read func() (string, error)) (string, error) {
	type result struct {
		s   string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		s, err := read()
		ch <- result{s, err}
	}()
	select {
	case r := <-ch:
		return r.s, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func nonEmpty(p string) (string, error) {
	if p == "" {
		return "", errors.New("the password is empty")
	}
	return p, nil
}

func (a *app) print(w io.Writer, v any, table [][]string) error {
	if a.json {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(v)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, row := range table {
		for i, cell := range row {
			row[i] = printable(cell)
		}
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	return tw.Flush()
}

// printable drops control characters: device names and SSIDs are chosen by
// others and could otherwise send escape codes to the terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}

func baseURL(host string) string {
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}
	return strings.TrimRight(host, "/")
}
