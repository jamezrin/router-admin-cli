package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// certificateError returns the certificate refused in err, or nil.
func certificateError(err error) *router.CertificateError {
	var ce *router.CertificateError
	errors.As(err, &ce)
	return ce
}

// adviseTrust adds to err how to trust a certificate that was refused.
func adviseTrust(t target, err error) error {
	ce := certificateError(err)
	switch {
	case ce == nil:
		return err
	case t.name == "":
		return fmt.Errorf("%w\nto check and trust it, save the router with router-admin login --router <name> --host %s, "+
			"and then use --router <name>", err, t.Address)
	case ce.Want.IsZero():
		return fmt.Errorf("%w\nto check and trust it, run router-admin login --router %s", err, t.name)
	}
	return fmt.Errorf("%w\nanother device may be imitating the router; if you reset it or changed its certificate, "+
		"run router-admin login --router %s to trust the new one", err, t.name)
}

// askTrust asks whether to trust the certificate that t presents.
func askTrust(cmd *cobra.Command, t target, ce *router.CertificateError) error {
	if !interactive() {
		return fmt.Errorf("%s: %w\nthere is no terminal to ask whether to trust it: "+
			"get the fingerprint from the router, and give it with --fingerprint", t.Address, ce)
	}
	msg := cmd.ErrOrStderr()
	if ce.Want.IsZero() {
		fmt.Fprintf(msg, "Your system does not trust the certificate of %s, as is usual with routers.\n", t.Address)
	} else {
		fmt.Fprintf(msg, "Warning: the certificate of %s is not the one that you trusted for %s.\n"+
			"If you did not reset the router or change it, another device may be imitating the router.\n"+
			"Trusted:     %v\n", t.Address, t.name, ce.Want)
	}
	fmt.Fprintf(msg, "Fingerprint: %v (SHA-256)\n", ce.Got)
	ok, err := ask(cmd.Context(), msg, cmd.InOrStdin(), "Trust this certificate from now on? [y/N] ", "y", "yes")
	if err == nil && !ok {
		err = errors.New("the certificate was not trusted; no password was sent and nothing was saved")
	}
	return err
}
