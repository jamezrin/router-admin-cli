package router

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Endpoint is where a router answers, and how to know that it is the right one.
type Endpoint struct {
	URL string
	// Certificate is the one that the user trusts, if any. Routers sign their
	// own, so the system does not know them.
	Certificate Fingerprint
}

// Transport returns a new transport for e, which every driver must use. It only
// accepts the certificate of e, or one that the system trusts for its host, and
// otherwise fails with a CertificateError before sending any request.
func (e Endpoint) Transport() (*http.Transport, error) {
	return e.transport(nil)
}

// transport takes the authorities to trust, or nil for those of the system.
func (e Endpoint) transport(roots *x509.CertPool) (*http.Transport, error) {
	u, err := url.Parse(e.URL)
	if err != nil {
		return nil, err
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{
		// VerifyConnection replaces the usual check, which would refuse a
		// certificate for its name or issuer before it can be compared.
		InsecureSkipVerify: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			return e.verify(u.Hostname(), s.PeerCertificates, roots)
		},
	}
	return t, nil
}

func (e Endpoint) verify(host string, certs []*x509.Certificate, roots *x509.CertPool) error {
	if len(certs) == 0 {
		return errors.New("the router presents no certificate")
	}
	got := FingerprintOf(certs[0])
	if got == e.Certificate {
		return nil
	}
	others := x509.NewCertPool()
	for _, c := range certs[1:] {
		others.AddCert(c)
	}
	if _, err := certs[0].Verify(x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: others}); err != nil {
		return &CertificateError{Got: got, Want: e.Certificate, Err: err}
	}
	return nil
}

// CertificateError means that the certificate of a router is not trusted, so
// nothing was sent to it.
type CertificateError struct {
	Got  Fingerprint
	Want Fingerprint // zero if no certificate was trusted
	Err  error       // why the system does not trust it
}

func (e *CertificateError) Error() string {
	if e.Want.IsZero() {
		return fmt.Sprintf("the certificate of the router is not trusted: its SHA-256 fingerprint is %v", e.Got)
	}
	return fmt.Sprintf("the router presents another certificate than the trusted one: its SHA-256 fingerprint is %v, not %v", e.Got, e.Want)
}

func (e *CertificateError) Unwrap() error { return e.Err }

// Fingerprint is the SHA-256 hash of a certificate, or zero for none.
type Fingerprint [sha256.Size]byte

func FingerprintOf(c *x509.Certificate) Fingerprint { return sha256.Sum256(c.Raw) }

// ParseFingerprint reads 64 hexadecimal digits, with or without colons.
func ParseFingerprint(s string) (f Fingerprint, err error) {
	b, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(s), ":", ""))
	if err != nil || len(b) != len(f) || bytes.Equal(b, f[:]) {
		return f, fmt.Errorf("%q is not a SHA-256 fingerprint, which has 64 hexadecimal digits", s)
	}
	return Fingerprint(b), nil
}

func (f Fingerprint) IsZero() bool { return f == Fingerprint{} }

// String formats f as browsers and openssl do.
func (f Fingerprint) String() string {
	return strings.ReplaceAll(fmt.Sprintf("% X", f[:]), " ", ":")
}

func (f Fingerprint) MarshalText() ([]byte, error) { return []byte(f.String()), nil }

func (f *Fingerprint) UnmarshalText(b []byte) (err error) {
	*f, err = ParseFingerprint(string(b))
	return err
}
