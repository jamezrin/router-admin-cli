package mitrastar

import (
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

var secret = router.NewSecret

var savedSNMP = snmp{
	ReadCommunity: secret("reader"), WriteCommunity: secret("writer"), TrapCommunity: secret("traps"),
	User: "user", Access: "RW", Auth: "SHA", AuthPassword: secret("authpass1"), Privacy: "DES", PrivacyPassword: secret("privpass1"),
}

// snmpForm is what the page sends if nothing changes, but for the access.
const snmpForm = commonRemoteForm + `RemMagSNMP_H=1 PageNum=4 Application_H=SNMP SNMPservicePort=161 btnsnmp1=all radioFlag=1
	txtsnmpip1=0.0.0.0 txtsnmpip2=0.0.0.0 txtsnmpip3=0.0.0.0 txtsnmpip4=0.0.0.0 txtsnmpip5=0.0.0.0 txtsnmpip6=0.0.0.0
	txtsnmpip7=0.0.0.0 txtsnmpip8=0.0.0.0 SNMP_active=Yes SNMP_deactive=No SNMP_get=reader SNMP_set=writer SNMP_trapcommunity=traps
	SNMP_trapdestination=0.0.0.0 SNMP_trapdestination_IPv6=none SNMPv3_enable=Disable SNMPv3_User=user Access_Permissions=RW
	Auth_Proto=SHA Auth_Passwd=authpass1 Privacy_Proto=DES Privacy_Passwd=privpass1 `

func editSNMP(change func(*snmp)) router.Edit[snmp] {
	before, after := savedSNMP, savedSNMP
	change(&after)
	return router.Edit[snmp]{Before: &before, After: &after}
}

func TestSNMP(t *testing.T) {
	t.Parallel()
	pick := drivertest.Extension[router.Reader[snmp]]("snmp")
	equal(t, get(t, pick(saved(t, nil))), savedSNMP)

	all := editSNMP(func(s *snmp) {
		*s = snmp{
			ReadCommunity: secret("r2"), WriteCommunity: secret("w2"), TrapIPv4: ip("192.168.1.9"), TrapIPv6: ip("2001:db8::9"),
			V3: true, User: "me", Access: "RO", Auth: "MD5", AuthPassword: secret("auth12345"), Privacy: "AES", PrivacyPassword: secret("priv12345"),
		}
	})
	refuse := func(change func(*snmp), want string) drivertest.Refusal[snmp] {
		return drivertest.Refusal[snmp]{Edit: editSNMP(change), Want: want}
	}
	drivertest.RunSetting(t, suite, pick, drivertest.Edits[snmp]{
		Valid: map[string]router.Edit[snmp]{
			"all":           all,
			"one community": editSNMP(func(s *snmp) { s.ReadCommunity = secret("r2") }),
		},
		Stale: router.Edit[snmp]{Before: &snmp{User: "other"}, After: &savedSNMP},
		Refused: map[string]drivertest.Refusal[snmp]{
			"empty":                {Want: "empty edit"},
			"no community":         refuse(func(s *snmp) { s.WriteCommunity = router.Secret{} }, "write_community"),
			"quotes":               refuse(func(s *snmp) { s.ReadCommunity = secret(`"""""`) }, "read_community"),
			"trap to IPv6":         refuse(func(s *snmp) { s.TrapIPv4 = ip("2001:db8::1") }, "trap_ipv4"),
			"trap to IPv4":         refuse(func(s *snmp) { s.TrapIPv6 = ip("192.168.1.9") }, "trap_ipv6"),
			"trap to a network":    refuse(func(s *snmp) { s.TrapIPv4 = ip("192.168.1.0") }, "trap_ipv4"),
			"v3 without user":      refuse(func(s *snmp) { s.V3, s.User = true, "" }, "user must"),
			"user while v3 is off": refuse(func(s *snmp) { s.User = "me" }, "v3=yes"),
			"short v3 password":    refuse(func(s *snmp) { s.V3, s.AuthPassword = true, secret("short") }, "auth_password"),
			"symbol in password":   refuse(func(s *snmp) { s.V3, s.PrivacyPassword = true, secret("not-valid-1") }, "privacy_password"),
		},
	})

	form := saveForm(t, func(r *router.Router) error {
		return router.SaveSetting(t.Context(), pick(r).(router.Setting[snmp]), all)
	})
	want := fields(t, snmpForm+`SNMPAccessInterface=Disable`)
	for name, v := range fields(t, `SNMP_get=r2 SNMP_set=w2 SNMP_trapcommunity= SNMP_trapdestination=192.168.1.9
		SNMP_trapdestination_IPv6=2001:db8::9 SNMPv3_enable=Enable SNMPv3_User=me Access_Permissions=RO Auth_Proto=MD5
		Auth_Passwd=auth12345 Privacy_Proto=AES Privacy_Passwd=priv12345`) {
		want[name] = v
	}
	equal(t, form, want)
}
