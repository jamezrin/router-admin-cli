package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// defaultProfile is the router used when none is chosen.
const defaultProfile = "default"

// Keyrings may ignore case, so names must not differ only by it.
var profileNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// profile is a named router in the config file. It must never hold a password.
type profile struct {
	Address string `json:"address"`
	// Driver is empty until login detects it, if the file was written by hand.
	Driver   string `json:"driver,omitempty"`
	Username string `json:"username,omitempty"`
	// Certificate is the one that the user trusted at login.
	Certificate router.Fingerprint `json:"certificate,omitzero"`
}

func (p profile) endpoint() router.Endpoint {
	return router.Endpoint{URL: p.Address, Certificate: p.Certificate}
}

type config struct {
	Routers map[string]profile `json:"routers"`
}

// target is the router a command talks to.
type target struct {
	profile        // its Address is a base URL
	name    string // empty without a profile
}

// target chooses the router: --router, --host, ROUTER_HOST, the profile called
// default, and last the usual address of home routers.
func (a *app) target(cmd *cobra.Command) (target, error) {
	host := cmd.Flags().Changed("host")
	if a.router != "" && host {
		return target{}, errors.New("use either --router or --host")
	}
	if a.router == "" && (host || os.Getenv(envHost) != "") {
		return target{profile: profile{Address: baseURL(a.host)}}, nil
	}
	c, err := loadConfig()
	if err != nil {
		return target{}, err
	}
	name := a.profileName()
	p, ok := c.Routers[name]
	switch {
	case ok:
		return target{p, name}, nil
	case a.router != "":
		known := strings.Join(slices.Sorted(maps.Keys(c.Routers)), ", ")
		if known == "" {
			known = "none"
		}
		return target{}, fmt.Errorf("no router is called %q (saved: %s); add it with router-admin login --router <name> --host <address>", name, known)
	}
	return target{profile: profile{Address: baseURL(a.host)}}, nil
}

func (a *app) profileName() string {
	if a.router == "" {
		return defaultProfile
	}
	return a.router
}

// detect identifies the router at t. If its driver is known, no other is tried,
// and any other router that answers there is an error.
func (a *app) detect(ctx context.Context, t target) (router.Driver, router.Identity, error) {
	drivers := a.drivers
	if t.Driver != "" {
		i := slices.IndexFunc(drivers, func(d router.Driver) bool { return d.Name() == t.Driver })
		if i < 0 {
			return nil, router.Identity{}, fmt.Errorf("router %s has an unknown driver %q", t.name, t.Driver)
		}
		drivers = drivers[i : i+1]
	}
	d, id, err := router.Detect(ctx, drivers, t.endpoint())
	if t.Driver != "" && errors.Is(err, router.ErrNotDetected) {
		err = fmt.Errorf("this is not the %s router saved as %s: %w", t.Driver, t.name, err)
	}
	if ce := certificateError(err); ce != nil {
		err = ce // the same for every driver
	}
	if err != nil {
		return nil, router.Identity{}, fmt.Errorf("%s: %w", t.Address, err)
	}
	return d, id, nil
}

func configPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME") // honoured on every system
	if !filepath.IsAbs(dir) {
		var err error
		if dir, err = os.UserConfigDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "router-admin", "config.json"), nil
}

// loadConfig returns an empty config if there is no file.
func loadConfig() (config, error) {
	c := config{Routers: map[string]profile{}}
	path, err := configPath()
	if err != nil {
		return c, nil // no home directory, as in some containers
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields() // such as a password
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if c.Routers == nil {
		c.Routers = map[string]profile{}
	}
	for name, p := range c.Routers {
		if err := checkName(name); err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
		if p.Address, err = profileAddress(p.Address); err != nil {
			return c, fmt.Errorf("%s: router %s: %w", path, name, err)
		}
		c.Routers[name] = p
	}
	return c, nil
}

// save replaces the config file in one step.
func (c config) save() error {
	path, err := configPath()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p // keep a link to someone's dotfiles
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails once renamed
	_, err = f.Write(append(b, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func checkName(name string) error {
	if !profileNameRe.MatchString(name) {
		return fmt.Errorf("invalid router name %q: use lowercase letters, digits, - and _", name)
	}
	return nil
}

// profileAddress returns the base URL of a router to save. Errors leave the
// address out, as it may contain a password.
func profileAddress(address string) (string, error) {
	u, err := url.Parse(baseURL(address))
	switch {
	case err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https"):
		return "", errors.New("the address is not valid")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return "", errors.New("the address must not have a user, password, query or fragment")
	}
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}
