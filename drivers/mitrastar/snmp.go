package mitrastar

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// snmp are the settings of the router's SNMP agent. Its port and who can reach
// it are those of the "snmp" remote service.
type snmp struct {
	ReadCommunity  router.Secret `json:"read_community" help:"password to read"`
	WriteCommunity router.Secret `json:"write_community" help:"password to change settings"`
	TrapCommunity  router.Secret `json:"trap_community" help:"password sent with traps"`
	TrapIPv4       netip.Addr    `json:"trap_ipv4,omitzero" help:"where traps are sent, or empty"`
	TrapIPv6       netip.Addr    `json:"trap_ipv6,omitzero" help:"where traps are sent, or empty"`

	V3              bool          `json:"v3" help:"allow SNMPv3"`
	User            string        `json:"user" help:"SNMPv3 user"`
	Access          string        `json:"access" help:"what the SNMPv3 user may do: read only, or also write" enum:"RO,RW"`
	Auth            string        `json:"auth" help:"SNMPv3 authentication" enum:"MD5,SHA"`
	AuthPassword    router.Secret `json:"auth_password" help:"8 to 31 letters and digits"`
	Privacy         string        `json:"privacy" help:"SNMPv3 encryption" enum:"DES,AES"`
	PrivacyPassword router.Secret `json:"privacy_password" help:"8 to 31 letters and digits"`
}

// snmpFields are those of the page, besides the ones that all services have.
// SNMPv3_enable is missing because the script sends other values for it.
var snmpFields = []string{
	"SNMP_active", "SNMP_deactive",
	"SNMP_get", "SNMP_set", "SNMP_trapcommunity", "SNMP_trapdestination", "SNMP_trapdestination_IPv6",
	"SNMPv3_User", "Access_Permissions", "Auth_Proto", "Auth_Passwd", "Privacy_Proto", "Privacy_Passwd",
}

func snmpV3On(p *page) bool { return p.chosen("SNMPv3_enable") == "Enable" }

func snmpV3Value(on bool) string {
	if on {
		return "Enable"
	}
	return "Disable"
}

func readSNMP(p *page) snmp {
	secret := func(name string) router.Secret { return router.NewSecret(p.input(name)) }
	return snmp{
		ReadCommunity:  secret("SNMP_get"),
		WriteCommunity: secret("SNMP_set"),
		TrapCommunity:  secret("SNMP_trapcommunity"),
		// The page has several ways to say that there is no address.
		TrapIPv4:        optionalAddr(p.input("SNMP_trapdestination")),
		TrapIPv6:        optionalAddr(p.input("SNMP_trapdestination_IPv6")),
		V3:              snmpV3On(p),
		User:            p.input("SNMPv3_User"),
		Access:          p.option("Access_Permissions"),
		Auth:            p.option("Auth_Proto"),
		AuthPassword:    secret("Auth_Passwd"),
		Privacy:         p.option("Privacy_Proto"),
		PrivacyPassword: secret("Privacy_Passwd"),
	}
}

// snmpSetting implements router.Setting.
type snmpSetting struct{ writer }

func (s snmpSetting) Get(ctx context.Context) (snmp, error) {
	p, err := s.page(ctx, snmpPage)
	if err != nil {
		return snmp{}, err
	}
	return readSNMP(p), p.err
}

func (s snmpSetting) Check(ctx context.Context, e router.Edit[snmp]) error {
	if err := checkSetting(ctx, s, e); err != nil {
		return err
	}
	return e.After.check(*e.Before)
}

func (s snmpSetting) Apply(ctx context.Context, e router.Edit[snmp]) error {
	if err := s.Check(ctx, e); err != nil {
		return err
	}
	p, err := s.page(ctx, snmpPage)
	if err != nil {
		return err
	}
	g, _, _ := findRemote("snmp")
	form := g.form(p)
	if p.err != nil {
		return p.err
	}
	b, a := *e.Before, *e.After
	for name, secret := range map[string]router.Secret{
		"SNMP_get":           a.ReadCommunity,
		"SNMP_set":           a.WriteCommunity,
		"SNMP_trapcommunity": a.TrapCommunity,
		"Auth_Passwd":        a.AuthPassword,
		"Privacy_Passwd":     a.PrivacyPassword,
	} {
		if text, known := secret.Reveal(); known {
			form.Set(name, text)
		}
	}
	for name, x := range map[string]struct{ before, after netip.Addr }{
		"SNMP_trapdestination":      {b.TrapIPv4, a.TrapIPv4},
		"SNMP_trapdestination_IPv6": {b.TrapIPv6, a.TrapIPv6},
	} {
		switch {
		case x.before == x.after:
		case x.after.IsValid():
			form.Set(name, x.after.String())
		default:
			form.Set(name, noAddr)
		}
	}
	form.Set("SNMPv3_enable", snmpV3Value(a.V3))
	form.Set("SNMPv3_User", a.User)
	form.Set("Access_Permissions", a.Access)
	form.Set("Auth_Proto", a.Auth)
	form.Set("Privacy_Proto", a.Privacy)
	return s.post(ctx, "/cgi-bin/"+snmpPage, form)
}

var _ router.Impacter[router.Edit[snmp]] = snmpSetting{}

// Impact implements router.Impacter. The page says that it resets the session.
func (s snmpSetting) Impact(context.Context, router.Edit[snmp]) (router.Impact, error) {
	return router.Impact{Reconnect: &router.Reconnect{}}, nil
}

// check applies the limits of the page to what changes from before.
func (v snmp) check(before snmp) error {
	for _, c := range []struct {
		name          string
		before, after router.Secret
		optional      bool
	}{
		{"read_community", before.ReadCommunity, v.ReadCommunity, false},
		{"write_community", before.WriteCommunity, v.WriteCommunity, false},
		{"trap_community", before.TrapCommunity, v.TrapCommunity, true},
	} {
		text, known := c.after.Reveal()
		if !known || c.before == c.after {
			continue
		}
		// The router stores a quote as &quot;
		if n := len(strings.ReplaceAll(text, `"`, "&quot;")); n > 29 || (n == 0 && !c.optional) {
			return fmt.Errorf("%s must have 1 to 29 characters, and each quote counts as 6", c.name)
		}
	}
	if a := v.TrapIPv4; a != before.TrapIPv4 && a.IsValid() && (!a.Is4() || !hostAddr(a)) {
		return fmt.Errorf("trap_ipv4: %s is not the IPv4 address of a device", a)
	}
	if a := v.TrapIPv6; a != before.TrapIPv6 && a.IsValid() && (!a.Is6() || !hostAddr(a)) {
		return fmt.Errorf("trap_ipv6: %s is not the IPv6 address of a device", a)
	}
	if !v.V3 {
		// The router ignores the rest of the form of SNMPv3 when it is off.
		old := before
		old.ReadCommunity, old.WriteCommunity, old.TrapCommunity = v.ReadCommunity, v.WriteCommunity, v.TrapCommunity
		old.TrapIPv4, old.TrapIPv6, old.V3 = v.TrapIPv4, v.TrapIPv6, false
		if old != v {
			return errors.New("the router only saves the SNMPv3 user and its fields while v3 is on: change them with v3=yes, and then turn it off")
		}
		return nil
	}
	// The page has room for 30 characters, although its script allows 31.
	if len(v.User) == 0 || len(v.User) > 30 {
		return errors.New("user must have 1 to 30 characters")
	}
	for name, s := range map[string]router.Secret{"auth_password": v.AuthPassword, "privacy_password": v.PrivacyPassword} {
		if text, known := s.Reveal(); known && !validSNMPPassword(text) {
			return fmt.Errorf("%s must have 8 to 31 letters and digits", name)
		}
	}
	return nil
}

func validSNMPPassword(s string) bool {
	return len(s) >= 8 && len(s) <= 31 && !strings.ContainsFunc(s, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
	})
}
