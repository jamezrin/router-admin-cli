package mitrastar

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

// fakeForms imitates pages that show the fields that were last posted to them.
type fakeForms struct {
	pages  map[string]*goquery.Document
	ignore bool // accept writes without applying them
	posted []url.Values
}

func newFakeForms(t testing.TB) *fakeForms {
	f := &fakeForms{pages: map[string]*goquery.Document{}}
	names := []string{remoteSwitchPage, phonePage, speedDialPage, gponPage}
	for _, g := range remotePages {
		names = append(names, g.name)
	}
	for _, name := range names {
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(fixture(t, name+".html")))
		if err != nil {
			t.Fatal(err)
		}
		f.pages["/cgi-bin/"+name] = doc
	}
	return f
}

func (f *fakeForms) serves(path string) bool { return f.pages[path] != nil }

func (f *fakeForms) serve(w http.ResponseWriter, r *http.Request) {
	doc := f.pages[r.URL.Path]
	if r.Method != http.MethodPost {
		html, _ := doc.Html()
		io.WriteString(w, html)
		return
	}
	_ = r.ParseForm()
	f.posted = append(f.posted, r.PostForm)
	if f.ignore {
		return
	}
	for name := range r.PostForm {
		setFormField(doc, name, r.PostForm.Get(name))
	}
}

// setFormField shows a posted value where the page has it, as some fields are
// posted with other names or values.
func setFormField(doc *goquery.Document, name, v string) {
	switch name {
	case "GPONPassword":
		doc.Find("script").SetHtml(`var gponPasswd = "` + v + `"; var xgponProduct = "0";`)
	case "Region_Setting_data":
		setFormField(doc, "Region_Setting", strconv.Itoa(regionIndex(v)))
	case "Call_Service_data":
		setFormField(doc, "Call_Service_Mode", v)
	case "RemoteActiveRadioFlag":
		setRadio(doc, "RemoteActiveRadio", map[string]string{"Yes": "1", "No": "0"}[v])
		return
	case "SNMPv3_enable":
		setRadio(doc, name, map[string]string{"Enable": "Enable", "Disable": "Disabled"}[v])
		return
	}
	for _, g := range remotePages {
		for _, s := range g.services {
			if name == s.mode {
				setRadio(doc, s.choice, v)
			}
		}
	}
	doc.Find(`input[name="`+name+`"]`).SetAttr("value", v)
	choose(doc.Find(`select[name="`+name+`"] option`), "selected", v)
}

func setRadio(doc *goquery.Document, name, v string) {
	choose(doc.Find(`input[name="`+name+`"]`), "checked", v)
}

func choose(options *goquery.Selection, mark, v string) {
	options.RemoveAttr(mark).Filter(`[value="`+v+`"]`).SetAttr(mark, "")
}
