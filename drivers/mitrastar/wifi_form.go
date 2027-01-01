package mitrastar

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jamezrin/router-admin-cli/router"
)

// securityMode is one entry of the list that the pages have in JavaScript.
// Those with a key come in three ciphers, with consecutive codes.
type securityMode struct {
	name   string // for users
	code   int    // of its first cipher
	mode   string // as the pages show it, and the 2.4GHz forms take it
	mode5  string // as the 5GHz forms take it
	beacon string // only for 5GHz
}

var securityModes = []securityMode{
	{router.SecurityOpen, 1, "OPEN", "open", "Basic"},
	{router.SecurityWPA, 4, "WPAPSK", "psk", "psk"},
	{router.SecurityWPA2, 7, "WPA2PSK", "psk2", "11i"},
	{router.SecurityWPAWPA2, 10, "WPAPSKWPA2PSK", "pskpsk2", "WPAand11i"},
	{router.SecurityOpenOWE, 13, "Open/EnhancedOpen", "Open/EnhancedOpen", "Open/EnhancedOpen"},
	{router.SecurityOWE, 14, "EnhancedOpen", "EnhancedOpen", "EnhancedOpen"},
	{router.SecurityWPA2WPA3, 15, "WPA2/WPA3", "WPA2/WPA3", "WPA2/WPA3"},
	{router.SecurityWPA3, 16, "WPA3", "WPA3", "WPA3"},
}

const aes = "AESEncryption"

func (m securityMode) hasCipher() bool { return m.code >= 4 && m.code <= 12 }

func (m securityMode) hasKey() bool { return m.hasCipher() || m.code >= 15 }

// allowed reports whether a page offers m, with AES if it has a choice.
func (m securityMode) allowed(list int) bool { return list&(1<<(m.code-1)) != 0 }

// networkPage is the page that edits one network. The router has no way to
// change one field: the page posts all of them.
type networkPage struct {
	*page
	router.WiFiNetwork
	band  band
	index int
	form  url.Values // as it is now, without the key and security
	// key is the stored one, even if the security mode does not use it.
	key          string
	securityList int
	known        bool // whether the security mode can be written back
	radioOn      bool // only on the page of the main network
}

func networkID(b band, index int) string { return fmt.Sprintf("%s-%d", b.radio, index) }

// networkPage reads the main network of a band, 0, or one of the guest ones.
func (d device) networkPage(ctx context.Context, b band, index int) (*networkPage, error) {
	name := b.radio + "_general.cgi"
	if index > 0 {
		name = fmt.Sprintf("%s_moreap_edit.cgi?EditSSIDIdx=%d", b.radio, index)
	}
	p, err := d.recentPage(ctx, name)
	if err != nil {
		return nil, err
	}
	n := &networkPage{page: p, band: b, index: index}
	n.ID, n.Radio, n.Band = networkID(b, index), b.radio, b.name
	n.securityList = p.atoi("PossibleSecurityList", p.jsVar("PossibleSecurityList"))
	mode := p.input("SecMode")
	n.Security = strings.ToLower(mode)
	i := slices.IndexFunc(securityModes, func(m securityMode) bool { return m.mode == mode })
	if i >= 0 {
		n.Security = securityModes[i].name
		// Any other cipher would be lost.
		n.known = !securityModes[i].hasCipher() || p.input("EncrypTypeMode") == "AES"
	} else if strings.HasPrefix(mode, "WEP") {
		n.Security = router.SecurityWEP
	}
	if index == 0 {
		n.readMain()
	} else {
		n.readGuest()
	}
	if i >= 0 && securityModes[i].hasKey() {
		n.Key = router.NewSecret(n.key)
	}
	if n.SSID == "" {
		p.fail("the network has no name")
	}
	return n, p.err
}

// The forms below have every field that the page posts, except those set by
// submit.

func (n *networkPage) readMain() {
	p := n.page
	n.SSID, n.key = p.script("SSID"), p.script("PreSharedKey")
	n.Hidden = p.checked("HideSSID")
	if n.band.name == router.Band24 {
		n.radioOn = p.checked("wlRadio")
		n.form = url.Values{
			"saveflag":               {"1"},
			"APOn":                   {bit(p.checked("APOn"))},
			"wlRadio":                {bit(n.radioOn)},
			"SSID_INDEX":             {p.input("SSID_INDEX")},
			"HideSSID":               {bit(n.Hidden)},
			"WEP_Key1":               {p.input("WEP_Key1")},
			"DefWEPKey":              {"1"},
			"AutoWepKey":             {bit(p.checked("Auto_Password"))},
			"Group_Key_Update_Timer": {p.input("Group_Key_Update_Timer")},
		}
		if n.jsVar("WPS_Enable") != "0" { // the page lacks them while WPS is off
			n.form.Set("WPSConfStatus", p.input("WPSConfStatus"))
			// The page sets it unless the encrypted key is the stored one,
			// which cannot happen.
			n.form.Set("WPSIsConfigured", "1")
		}
		n.Enabled = n.radioOn && p.checked("APOn")
	} else {
		n.radioOn = p.checked("wlRadio_5G")
		n.form = url.Values{
			"sysSubmit":                     {"Apply"},
			"WlEnbl":                        {bit(p.checked("WlEnbl"))},
			"wlRadio":                       {bit(n.radioOn)},
			"SSID_INDEX":                    {p.input("SSID_INDEX")},
			"EnableHideSsid":                {bit(n.Hidden)},
			"EnblAutoGenerateKeyPassphrase": {bit(p.checked("AutoGenerateKey"))},
			"WPSActiveFlag":                 {p.optionalInput("WPSActiveFlag")},
			"EnableSDfs":                    {p.input("EnableSDfs")},
			"EnableScs":                     {p.input("EnableScs")},
			"Group_Key_Update_Timer":        {p.input("Group_Key_Update_Timer")},
		}
		n.Enabled = n.radioOn && p.checked("WlEnbl")
	}
	n.setChannel(n.channel())
}

func (n *networkPage) readGuest() {
	p := n.page
	n.SSID, n.key = p.script("OldSSID"), p.script("wlWpaPsk")
	if got := p.input("CurSSIDIdx"); got != strconv.Itoa(n.index) {
		p.fail("asked for network %d but got %q", n.index, got)
	}
	if n.band.name == router.Band24 {
		n.Hidden, n.Isolated, n.Enabled = p.checked("wl_hide_More"), p.checked("Isolation_CheckBox"), p.checked("APOn_More")
		_, preauth := p.doc.Find(`input[name="wlPreauth"]`).First().Attr("checked")
		n.form = url.Values{
			"IsDelSSID":               {"0"},
			"saveflag":                {"1"},
			"APOn":                    {bit(n.Enabled)},
			"HideSSID":                {bit(n.Hidden)},
			"WEP_Key1":                {p.input("wlKeys1")},
			"DefWEPKey":               {"1"},
			"AutoWepKey":              {bit(p.checked("Auto_Password"))},
			"CurSSIDIdx":              {p.input("CurSSIDIdx")},
			"BssidNum":                {p.input("BssidNum")},
			"WPA2_Pre_Authentication": {bit(preauth)},
			"IoT":                     {bit(p.checked("IoT_CheckBox"))},
			"Isolation":               {bit(n.Isolated)},
			"Group_Key_Update_Timer":  {p.input("wlWpaGtkRekey")},
		}
		// Only the first guest network has a time limit.
		if p.doc.Find("#time_limit").Length() != 0 {
			limit := p.jsVar("assoc_time_limit")
			if limit != "0" {
				limit = p.selectedByName("time_limit")
			}
			n.form.Set("timeLimit", limit)
		}
		return
	}
	n.Hidden, n.Isolated, n.Enabled = p.checked("wl_hide_5GMore"), p.checked("Isolation_CheckBox_5G"), p.checked("WlEnable_5GMore")
	n.form = url.Values{
		"IsDelSSID":                     {"0"},
		"saveflag":                      {"1"},
		"WlEnable":                      {bit(n.Enabled)},
		"EnableHideSsid":                {bit(n.Hidden)},
		"Isolation":                     {bit(n.Isolated)},
		"MaxAssoc":                      {p.input("MaxAssoc")},
		"WEP_Key1":                      {p.input("wlKeys1")},
		"CurSSIDIdx":                    {p.input("CurSSIDIdx")},
		"MbssMaxNum":                    {p.input("MbssMaxNum")},
		"EnblAutoGenerateKeyPassphrase": {bit(p.checked("Auto_Password"))},
		"Group_Key_Update_Timer":        {p.input("wlWpaGtkRekey")},
	}
}

// channel returns the configured channel, or 0 if the router chooses it.
func (n *networkPage) channel() int { return n.atoi("Channel", n.jsVar("Channel")) }

// setChannel puts a channel in the form of a main network, with the fields that
// depend on it.
func (n *networkPage) setChannel(c int) {
	n.form.Set("Channel", strconv.Itoa(c))
	if n.band.name == router.Band24 {
		// Which side the second half of a 40MHz channel is on.
		last := 8
		if n.input("CountryRegion") == "0" {
			last = 7
		}
		n.form.Set("HtExtcha", bit(c < last))
	} else if c != 0 {
		n.form.Set("EnableSDfs", "0")
		n.form.Set("EnableScs", "false")
	}
}

// submit returns the form that gives the network the settings of v.
func (n *networkPage) submit(v router.WiFiNetwork) (url.Values, error) {
	i := slices.IndexFunc(securityModes, func(m securityMode) bool { return m.name == v.Security })
	if !n.known || i < 0 {
		return nil, fmt.Errorf("its security mode, %s, cannot be written back", n.Security)
	}
	key := n.key
	if k, known := v.Key.Reveal(); known && k != "" {
		key = k
	}
	encrypted, err := encryptKey(n.input("PublicKey"), key)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", n.name, err)
	}

	form := url.Values{}
	for k, val := range n.form {
		form[k] = val
	}
	m := securityModes[i]
	form.Set("SSID", v.SSID)
	form.Set("PreSharedKey", encrypted)

	cipher := n.input("EncrypTypeMode")
	level := "3"
	switch {
	case m.code == 1:
		cipher, level = "NONE", "1"
	case m.hasCipher():
		cipher = aes
	}
	on, hidden := "APOn", "HideSSID"
	if n.band.name == router.Band5 {
		on, hidden = "WlEnable", "EnableHideSsid"
		if n.index == 0 {
			on = "WlEnbl"
		}
		form.Set("WpaAuthMode", m.mode5)
		form.Set("BeaconType", m.beacon)
		if m.hasCipher() {
			form.Set("WpaEncryMode", aes)
		} else if n.index == 0 {
			form.Set("WpaEncryMode", "")
		}
	} else {
		form.Set("AuthMode", m.mode)
	}
	if n.band.name == router.Band24 || n.index > 0 {
		form.Set("EncrypTypeMode", cipher)
		form.Set("CurSecurityMode", level)
	}
	// While the radio is off, Enabled does not tell if the network is on.
	if v.Enabled != n.Enabled {
		form.Set(on, bit(v.Enabled))
	}
	form.Set(hidden, bit(v.Hidden))
	if n.index > 0 {
		form.Set("Isolation", bit(v.Isolated))
	}
	return form, n.err
}

// action is the path that the page posts to.
func (n *networkPage) action() string {
	if n.index > 0 {
		return "/cgi-bin/" + n.band.morePage
	}
	return "/cgi-bin/" + n.name
}

// taken returns the names of the other networks that this one cannot have.
func (n *networkPage) taken() []string {
	own, other, value := "SSID", "BAND5_SSID", n.input
	if n.band.name == router.Band5 {
		other = "BAND24_SSID"
	}
	if n.index > 0 {
		value = n.script
	}
	// The same network may have one name on both bands.
	shared := n.sharesSettings() ||
		n.index > 0 && strings.Contains(n.raw, fmt.Sprintf("uniqSSIDEnableIdxs.push(%d)", n.index))
	var out []string
	for i := range 4 { // the last one is not in the panel
		if i != n.index {
			out = append(out, value(fmt.Sprintf("%s_%d", own, i)))
		}
		if i != n.index || !shared {
			out = append(out, value(fmt.Sprintf("%s_%d", other, i)))
		}
	}
	return out
}

// script returns the value that the page gives to a field when it loads.
func (p *page) script(field string) string {
	re := regexp.MustCompile(`\.` + regexp.QuoteMeta(field) + `\.(?:value\s*=|setAttribute\('value',)\s*decodeURIComponent\("([^"\n]*)"\)`)
	s, err := url.PathUnescape(p.find(re, field))
	if err != nil {
		p.fail("%s is not readable", field)
	}
	return s
}

// optionalInput is like input for a field that may have no value.
func (p *page) optionalInput(name string) string {
	s := p.doc.Find(`input[name="` + name + `"]`).First()
	if s.Length() == 0 {
		p.fail("field %s not found", name)
	}
	return s.AttrOr("value", "")
}

// selectedByName returns the value of the chosen option of a list, by id.
func (p *page) selectedByName(id string) string {
	v, ok := p.byID(id).Find("option[selected]").Last().Attr("value")
	if !ok {
		v, ok = p.byID(id).Find("option").First().Attr("value")
	}
	if !ok {
		p.fail("%s has no options", id)
	}
	return v
}

// encryptKey does as the pages: PKCS #1 v1.5 with the public key they come
// with, in base64. The router accepts nothing better.
func encryptKey(public, key string) (string, error) {
	public = strings.NewReplacer("-----BEGIN PUBLIC KEY-----", "", "-----END PUBLIC KEY-----", "").Replace(public)
	der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(public), ""))
	if err != nil {
		return "", errors.New("the public key is not readable")
	}
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", errors.New("the public key is not readable")
	}
	pub, ok := k.(*rsa.PublicKey)
	if !ok {
		return "", errors.New("the public key is not RSA")
	}
	out, err := rsa.EncryptPKCS1v15(rand.Reader, pub, []byte(key)) //nolint:staticcheck // what the router takes
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

// interfaceMACs returns the addresses of this computer. Tests replace it.
var interfaceMACs = func() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if len(i.HardwareAddr) > 0 {
			out = append(out, i.HardwareAddr.String())
		}
	}
	return out
}

// ownStations returns the WiFi connections of this computer to the router.
func (d device) ownStations(ctx context.Context) ([]router.Station, error) {
	macs := interfaceMACs()
	if len(macs) == 0 {
		return nil, nil
	}
	all, err := d.stations(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not tell if this computer is on WiFi: %w", err)
	}
	return slices.DeleteFunc(all, func(s router.Station) bool { return !slices.Contains(macs, s.MAC) }), nil
}
