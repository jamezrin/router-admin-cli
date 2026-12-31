package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"

	"github.com/jamezrin/router-admin-cli/router"
)

// keyringService groups our entries in the system keyring. Each is named after
// a profile.
const keyringService = "router-admin-cli"

// secret is what the keyring holds: a password and the only router it may be
// sent to.
type secret struct {
	binding
	Password string `json:"password"`
}

type binding struct {
	Address  string `json:"address"`
	Driver   string `json:"driver"`
	Model    string `json:"model"`
	Username string `json:"username,omitempty"`
}

func bind(t target, id router.Identity) binding {
	return binding{t.Address, id.Driver, id.Model, t.Username}
}

func (a *app) loginCmd() *cobra.Command {
	var username, fingerprint string
	cmd := &cobra.Command{
		Use: "login", Short: "Save a router, and its password in the system keyring", Args: cobra.NoArgs,
		Long: "Save a router, and its password in the system keyring.\n\n" +
			"The router is saved under the name given with --router, or as \"" + defaultProfile + "\", which is\n" +
			"used when no router is chosen. The password is tried once, and only saved if it works.\n\n" +
			"Routers with an https:// address usually sign their own certificate. login shows its\n" +
			"fingerprint and asks whether to trust it, and from then on only that one is accepted. Without\n" +
			"a terminal, give the fingerprint that you expect with --fingerprint.",
		Example: "  router-admin login\n" +
			"  router-admin login --router attic --host https://192.168.1.2",
		RunE: func(cmd *cobra.Command, _ []string) error {
			name := a.profileName()
			if err := checkName(name); err != nil {
				return err
			}
			c, err := loadConfig()
			if err != nil {
				return err
			}
			t := target{c.Routers[name], name}
			if t.Address == "" || cmd.Flags().Changed("host") || (a.router == "" && os.Getenv(envHost) != "") {
				if t.Address, err = profileAddress(a.host); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("username") {
				t.Username = username
			}
			t.Driver = "" // it may be a new router
			https := strings.HasPrefix(t.Address, "https:")
			switch {
			case fingerprint != "" && !https:
				return errors.New("--fingerprint needs an address that starts with https://")
			case fingerprint != "":
				if t.Certificate, err = router.ParseFingerprint(fingerprint); err != nil {
					return fmt.Errorf("--fingerprint: %w", err)
				}
			case !https:
				t.Certificate = router.Fingerprint{}
			}
			var s secret
			password := func(id router.Identity) (string, error) {
				fmt.Fprintf(cmd.ErrOrStderr(), "%s at %s\n", strings.TrimSpace(printable(id.Vendor)+" "+printable(id.Model)), t.Address)
				p, err := a.password(cmd.Context(), cmd.ErrOrStderr())
				s = secret{bind(t, id), p}
				return p, err
			}
			try := func() error {
				return a.connect(cmd, t, password, func(context.Context, *router.Router) error { return nil })
			}
			err = try()
			if ce := certificateError(err); ce != nil && fingerprint == "" {
				if err := askTrust(cmd, t, ce); err != nil {
					return err
				}
				t.Certificate = ce.Got
				err = try()
			}
			if err != nil {
				return err
			}
			t.Driver = s.Driver
			c.Routers[name] = t.profile
			if err := c.save(); err != nil {
				return err
			}
			if err := a.savePassword(cmd.Context(), name, s); err != nil {
				return fmt.Errorf("saved router %s, but not its password, as the system keyring failed: %w\n"+
					"use --password-file, %s or the prompt instead", name, err, envPassword)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Saved. Use it with --router %s", name)
			if name == defaultProfile && os.Getenv(envHost) == "" {
				fmt.Fprint(cmd.ErrOrStderr(), ", or without choosing a router")
			}
			fmt.Fprintln(cmd.ErrOrStderr(), ".")
			return nil
		},
	}
	cmd.Flags().StringVar(&username, "username", "", "user name, if the router has them")
	cmd.Flags().StringVar(&fingerprint, "fingerprint", "", "SHA-256 fingerprint of the certificate to trust, instead of asking")
	return cmd
}

func (a *app) logoutCmd() *cobra.Command {
	return &cobra.Command{
		Use: "logout", Short: "Remove a router's password from the system keyring", Args: cobra.NoArgs,
		Long: "Remove the password of --router, or of \"" + defaultProfile + "\", from the system keyring.\n" +
			"The router stays in the config file.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("host") {
				return errors.New("passwords are saved by name: use --router")
			}
			name := a.profileName()
			if err := checkName(name); err != nil {
				return err
			}
			err := a.forgetPassword(cmd.Context(), name)
			if errors.Is(err, keyring.ErrNotFound) {
				fmt.Fprintf(cmd.ErrOrStderr(), "No password was saved for %s.\n", name)
				return nil
			}
			if err != nil {
				return fmt.Errorf("system keyring: %w", err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Removed the password of %s.\n", name)
			return nil
		},
	}
}

// session logs in, runs f and logs out. The context given to f has the
// command's timeout.
func (a *app) session(cmd *cobra.Command, f func(context.Context, *router.Router) error) error {
	t, err := a.target(cmd)
	if err != nil {
		return err
	}
	saved := false
	err = a.connect(cmd, t, func(id router.Identity) (p string, err error) {
		if t.name != "" && a.passwordFile == "" && os.Getenv(envPassword) == "" {
			p, err = a.savedPassword(cmd, t, id)
			if saved = p != ""; saved || err != nil {
				return p, err
			}
		}
		return a.password(cmd.Context(), cmd.ErrOrStderr())
	}, f)
	err = adviseTrust(t, err)
	if saved && errors.Is(err, router.ErrBadPassword) {
		// Otherwise the next command would try it again.
		if ferr := a.forgetPassword(cmd.Context(), t.name); ferr != nil {
			return fmt.Errorf("%w; run router-admin logout --router %s, as removing the saved one failed: %w", err, t.name, ferr)
		}
		return fmt.Errorf("%w; it was removed from the keyring: run router-admin login --router %s", err, t.name)
	}
	return err
}

// savedPassword returns the password saved for t, or an empty one if there is
// none. It is an error if it was saved for another router than the one that
// answered as id.
func (a *app) savedPassword(cmd *cobra.Command, t target, id router.Identity) (string, error) {
	v, err := a.keyring(cmd.Context(), func() (string, error) { return keyring.Get(keyringService, t.name) })
	switch {
	case errors.Is(err, keyring.ErrNotFound):
		return "", nil
	case cmd.Context().Err() != nil:
		return "", err
	case err != nil:
		fmt.Fprintln(cmd.ErrOrStderr(), "warning: could not use the system keyring:", err)
		return "", nil
	}
	var s secret
	if err := json.Unmarshal([]byte(v), &s); err != nil || s.Password == "" {
		return "", fmt.Errorf("the password saved for %[1]s is not readable: run router-admin login --router %[1]s", t.name)
	}
	if got := bind(t, id); s.binding != got {
		return "", fmt.Errorf("the password saved for %s was not sent, as it is for %s, not %s; "+
			"if you changed the router, run router-admin login --router %[1]s", t.name, s.binding, got)
	}
	return s.Password, nil
}

func (b binding) String() string {
	s := b.Driver
	if b.Model != "" { // some routers do not tell it before the login
		s = fmt.Sprintf("%s (%s)", printable(b.Model), b.Driver)
	}
	s += " at " + b.Address
	if b.Username != "" {
		s += " as " + printable(b.Username)
	}
	return s
}

func (a *app) savePassword(ctx context.Context, name string, s secret) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = a.keyring(ctx, func() (string, error) { return "", keyring.Set(keyringService, name, string(b)) })
	return err
}

func (a *app) forgetPassword(ctx context.Context, name string) error {
	_, err := a.keyring(ctx, func() (string, error) { return "", keyring.Delete(keyringService, name) })
	return err
}

// keyring bounds a call to the system keyring, which may ask to be unlocked
// where nobody can see it.
func (a *app) keyring(ctx context.Context, call func() (string, error)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	return await(ctx, call)
}
