package mitrastar

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"

	"github.com/jamezrin/router-admin-cli/router"
	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

// fakePanel is a fakeRouter whose other pages can be written.
type fakePanel struct {
	*fakeRouter
	// pages override the saved ones and files are outside of cgi-bin, both by
	// path.
	pages map[string]string
	files map[string]string
	// next are the pages that take the place of one, each when it is read.
	next map[string][]string
	// onPost applies a write and returns the answer.
	onPost func(path string, form url.Values) string
	ignore bool     // accept writes without applying them
	posts  []string // path and body of each write
}

func newFakePanel(t testing.TB) *fakePanel {
	return &fakePanel{fakeRouter: newFakeRouter(t), pages: map[string]string{}, files: map[string]string{}}
}

func (f *fakePanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ck, _ := r.Cookie(sessionCookie)
	alive := ck != nil && ck.Value == strconv.Itoa(f.session) && !f.expired && r.Referer() != ""
	if next := f.next[r.URL.Path]; alive && len(next) > 0 {
		f.pages[r.URL.Path], f.next[r.URL.Path] = next[0], next[1:]
	}
	page, saved := f.pages[r.URL.Path]
	file, exists := f.files[r.URL.Path]
	switch {
	case alive && kind(r) == drivertest.Write:
		body, _ := io.ReadAll(r.Body)
		f.posts = append(f.posts, r.URL.Path+"?"+string(body))
		r.Body = io.NopCloser(bytes.NewReader(body))
		if f.onPost != nil && !f.ignore {
			_ = r.ParseForm()
			fmt.Fprint(w, f.onPost(r.URL.Path, r.PostForm))
		}
	case alive && saved:
		fmt.Fprint(w, page)
	case alive && exists:
		fmt.Fprint(w, file)
	case alive && !strings.HasPrefix(r.URL.Path, "/cgi-bin/") && r.URL.Path != loginPath:
		http.NotFound(w, r)
	default:
		f.fakeRouter.ServeHTTP(w, r)
	}
}

func (f *fakePanel) open(t *testing.T) *router.Router {
	t.Helper()
	return openAt(t, f)
}

// panelSuite tests a feature whose fake is set up by prepare.
func panelSuite(prepare func(*fakePanel)) drivertest.Suite {
	s := suite
	s.New = func(t testing.TB) drivertest.Fake {
		f := newFakePanel(t)
		prepare(f)
		return drivertest.Fake{
			Handler:      f,
			Kind:         kind,
			Expire:       func() { f.expired = true },
			EndSession:   func() { f.session = 0 },
			IgnoreWrites: func() { f.ignore = true },
		}
	}
	return s
}

func wantPosts(t *testing.T, f *fakePanel, want ...string) {
	t.Helper()
	equal(t, f.posts, want)
}

// fill returns a page after setting the values of some of its fields.
func fill(t testing.TB, page string, values map[string]string) string {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range values {
		field := doc.Find(`[name="` + name + `"]`)
		if field.Length() == 0 {
			t.Fatalf("the page has no field %s", name)
		}
		if goquery.NodeName(field) == "select" {
			field.Find("option").RemoveAttr("selected")
			field.Find(`option[value="`+v+`"]`).SetAttr("selected", "")
			continue
		}
		field.SetAttr("value", v)
	}
	out, err := doc.Html()
	if err != nil {
		t.Fatal(err)
	}
	return out
}
