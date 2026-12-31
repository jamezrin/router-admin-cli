package router

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEndpointTrust(t *testing.T) {
	asked := 0
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	s.Config.ErrorLog = log.New(io.Discard, "", 0) // refused certificates are expected
	s.StartTLS()
	defer s.Close()
	known := x509.NewCertPool()
	known.AddCert(s.Certificate())
	right, wrong := FingerprintOf(s.Certificate()), Fingerprint{1}
	// The certificate is for 127.0.0.1, and not for localhost.
	other := strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
	for name, c := range map[string]struct {
		url    string
		pin    Fingerprint
		roots  *x509.CertPool
		accept bool
	}{
		"unknown":                 {s.URL, Fingerprint{}, x509.NewCertPool(), false},
		"trusted by the user":     {s.URL, right, x509.NewCertPool(), true},
		"trusted, other name":     {other, right, x509.NewCertPool(), true},
		"changed":                 {s.URL, wrong, x509.NewCertPool(), false},
		"trusted by the system":   {s.URL, Fingerprint{}, known, true},
		"changed to a known one":  {s.URL, wrong, known, true},
		"known, for another name": {other, Fingerprint{}, known, false},
	} {
		t.Run(name, func(t *testing.T) {
			tr, err := Endpoint{c.url, c.pin}.transport(c.roots)
			if err != nil {
				t.Fatal(err)
			}
			defer tr.CloseIdleConnections()
			asked = 0
			resp, err := (&http.Client{Transport: tr}).Get(c.url)
			if err == nil {
				resp.Body.Close()
			}
			var ce *CertificateError
			switch {
			case c.accept && (err != nil || asked != 1):
				t.Errorf("got %v after %d requests, want one accepted", err, asked)
			case !c.accept && (!errors.As(err, &ce) || ce.Got != right || ce.Want != c.pin || asked != 0):
				t.Errorf("got %v after %d requests, want a CertificateError and none", err, asked)
			}
		})
	}
}

func TestFingerprint(t *testing.T) {
	plain := strings.Repeat("0a", 31) + "ff"
	f, err := ParseFingerprint(plain)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(f)
	if want := `"` + strings.Repeat("0A:", 31) + `FF"`; err != nil || string(b) != want {
		t.Errorf("got %s, %v, want %s", b, err, want)
	}
	var back Fingerprint
	if err := json.Unmarshal(b, &back); err != nil || back != f {
		t.Errorf("got %v, %v", back, err)
	}
	for _, s := range []string{"", "0a", plain + "00", strings.Repeat("zz", 32), strings.Repeat("00", 32)} {
		if f, err := ParseFingerprint(s); err == nil {
			t.Errorf("%q became %v", s, f)
		}
	}
}
