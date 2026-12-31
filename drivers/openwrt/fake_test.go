package openwrt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"sync"
	"testing"

	"github.com/jamezrin/router-admin-cli/router/drivertest"
)

const (
	password  = "s3cret"
	sessionID = "0123456789abcdef0123456789abcdef"
)

// options is a section as the router sends it.
type options = map[string]any

// fakeRouter imitates the ubus service of OpenWrt 25.12. It keeps uci
// configurations with the changes staged by the session apart, and its other
// answers are those of a real one.
type fakeRouter struct {
	// mu is held while serving: a request that lost its connection may still
	// be running when the next one arrives.
	mu      sync.Mutex
	t       testing.TB
	answers map[string]json.RawMessage
	replace map[string]any // used instead of answers
	missing string         // a service that is not installed

	saved, staged, previous map[string][]options // staged is nil if there is nothing
	pending                 bool                 // a change waits for confirmation

	expired, ignore bool
	calls           []string
	// intercept may answer a call itself.
	intercept func(name string) (handled bool, status int)
}

func newFakeRouter(t testing.TB) *fakeRouter {
	f := &fakeRouter{t: t, replace: map[string]any{}, saved: map[string][]options{}}
	b, err := os.ReadFile("testdata/openwrt-25.12.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &f.answers); err != nil {
		t.Fatal(err)
	}
	f.fixture("uci", &f.saved)
	return f
}

func (f *fakeRouter) fixture(name string, v any) {
	if err := json.Unmarshal(f.answers[name], v); err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
}

type fakeCall struct {
	session, name string
	args          map[string]any
}

func parseCalls(r *http.Request) []fakeCall {
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	var reqs []struct {
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	if json.Unmarshal(b, &reqs) != nil {
		return nil
	}
	var out []fakeCall
	for _, q := range reqs {
		var c fakeCall
		var object, method string
		if q.Method != "call" || len(q.Params) != 4 {
			return nil
		}
		for i, v := range []any{&c.session, &object, &method, &c.args} {
			if json.Unmarshal(q.Params[i], v) != nil {
				return nil
			}
		}
		c.name = object + " " + method
		out = append(out, c)
	}
	return out
}

func kind(r *http.Request) drivertest.Kind {
	k := drivertest.Write
	for i, c := range parseCalls(r) {
		var this drivertest.Kind
		switch c.name {
		case "session login":
			this = drivertest.Login
		case "session destroy":
			this = drivertest.Logout
		case "uci add", "uci set", "uci delete", "uci confirm":
			this = drivertest.Stage
		case "session access", "system board", "system info", "network.interface dump", "iwinfo info", "iwinfo assoclist",
			"luci-rpc getBoardJSON", "luci-rpc getHostHints", "luci-rpc getNetworkDevices", "uci get", "uci changes":
			this = drivertest.Read
		}
		if i > 0 && this != k {
			return drivertest.Write // do not mix
		}
		k = this
	}
	return k
}

func (f *fakeRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	calls := parseCalls(r)
	if r.URL.Path != "/ubus" || r.Method != http.MethodPost || calls == nil {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for i, c := range calls {
		f.calls = append(f.calls, c.name)
		a := map[string]any{"jsonrpc": "2.0", "id": i}
		status, data := f.serve(c)
		switch {
		case status == codeAccessDenied:
			a["error"] = map[string]any{"code": status, "message": "Access denied"}
		case status == codeObjectNotFound:
			a["error"] = map[string]any{"code": status, "message": "Object not found"}
		case data == nil:
			a["result"] = []any{status}
		default:
			a["result"] = []any{status, data}
		}
		out = append(out, a)
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (f *fakeRouter) serve(c fakeCall) (status int, data any) {
	if f.intercept != nil {
		if handled, status := f.intercept(c.name); handled {
			if status < 0 {
				panic(http.ErrAbortHandler)
			}
			return status, nil
		}
	}
	switch {
	case c.name == "session access" && c.session == anonymous:
	case c.name == "session login" && c.session == anonymous:
		if c.args["username"] != "root" || c.args["password"] != password {
			return int(statusPermissionDenied), nil
		}
		return 0, map[string]any{"ubus_rpc_session": sessionID, "timeout": 300}
	case c.session != sessionID || f.expired, c.name == "session destroy": // denied by the stock permissions
		return codeAccessDenied, nil
	}
	if f.missing != "" && len(c.name) > len(f.missing) && c.name[:len(f.missing)] == f.missing {
		return codeObjectNotFound, nil
	}
	if len(c.name) > 4 && c.name[:4] == "uci " {
		return f.uci(c.name[4:], c.args)
	}
	name := c.name
	if d, ok := c.args["device"].(string); ok {
		name += " " + d
	}
	if v, ok := f.replace[name]; ok {
		return 0, v
	}
	if v, ok := f.answers[name]; ok {
		return 0, v
	}
	return int(statusNotFound), nil
}

// view is what the session sees: the changes that it staged look applied.
func (f *fakeRouter) view() map[string][]options {
	if f.staged != nil {
		return f.staged
	}
	return f.saved
}

func (f *fakeRouter) uci(method string, args map[string]any) (status int, data any) {
	config, _ := args["config"].(string)
	name, _ := args["section"].(string)
	values, _ := args["values"].(map[string]any)
	switch method {
	case "get":
		if _, ok := f.view()[config]; !ok {
			return int(statusNotFound), nil
		}
		if name == "" {
			if args["type"] == "wifi-iface" || args["type"] == nil {
				f.t.Errorf("asked for all of %s, which has WiFi keys", args)
			}
			out := map[string]any{}
			for i, s := range f.view()[config] {
				if s[".type"] == args["type"] {
					s = maps.Clone(s)
					s[".index"], s[".name"] = i, nameOf(s, i)
					out[s[".name"].(string)] = s
				}
			}
			return 0, map[string]any{"values": out}
		}
		option, _ := args["option"].(string)
		if option == "" || option == "key" {
			f.t.Errorf("asked for a WiFi key: %v", args)
		}
		if s := f.find(config, name); s != nil && s[option] != nil {
			return 0, map[string]any{"value": s[option]}
		}
		return 0, nil // also if there is no such section
	case "changes":
		if f.staged == nil {
			return 0, map[string]any{"changes": map[string]any{}}
		}
		return 0, map[string]any{"changes": map[string]any{"firewall": []any{[]any{"set"}}}}
	case "add", "set", "delete":
		if method != "add" && f.find(config, name) == nil {
			return int(statusNotFound), nil
		}
		f.stage()
		switch method {
		case "add":
			s := options{".type": args["type"], ".anonymous": true}
			maps.Copy(s, values)
			f.staged[config] = append(f.staged[config], s)
		case "set":
			maps.Copy(f.find(config, name), values)
		case "delete":
			for i, s := range f.staged[config] {
				if nameOf(s, i) == name {
					f.staged[config] = append(f.staged[config][:i:i], f.staged[config][i+1:]...)
					break
				}
			}
		}
		return 0, nil
	case "apply":
		if args["rollback"] != true {
			f.t.Error("applied without a rollback")
		}
		if f.pending {
			return int(statusPermissionDenied), nil
		}
		if f.staged == nil {
			return int(statusNoData), nil
		}
		f.previous, f.pending = f.saved, true
		if !f.ignore {
			f.saved = f.staged
		}
		f.staged = nil
		return 0, nil
	case "confirm":
		if !f.pending {
			return int(statusNoData), nil
		}
		f.pending = false
		return 0, nil
	}
	return codeAccessDenied, nil
}

// undo is what the router does if nobody confirms a change.
func (f *fakeRouter) undo() {
	f.staged, f.saved, f.pending = f.saved, f.previous, false
}

// stage copies the configuration to change the copy.
func (f *fakeRouter) stage() {
	if f.staged != nil {
		return
	}
	f.staged = map[string][]options{}
	for config, sections := range f.saved {
		for _, s := range sections {
			f.staged[config] = append(f.staged[config], maps.Clone(s))
		}
	}
}

// nameOf returns the name of a section. Those without one are named by
// position, so they change when another is removed.
func nameOf(s options, i int) string {
	if s[".anonymous"] == true {
		return fmt.Sprintf("cfg%02x3837", i+1)
	}
	return s[".name"].(string)
}

var positionRe = regexp.MustCompile(`^@(.+)\[(\d+)\]$`)

func (f *fakeRouter) find(config, name string) options {
	kind, position := "", -1
	if m := positionRe.FindStringSubmatch(name); m != nil {
		kind = m[1]
		position, _ = strconv.Atoi(m[2])
	}
	n := 0
	for i, s := range f.view()[config] {
		if position < 0 && nameOf(s, i) == name {
			return s
		}
		if s[".type"] == kind {
			if n == position {
				return s
			}
			n++
		}
	}
	return nil
}

// section returns a section that the test can change.
func (f *fakeRouter) section(config, name string) options {
	for i, s := range f.saved[config] {
		if s["name"] == name || nameOf(s, i) == name {
			return s
		}
	}
	f.t.Fatalf("no section %s in %s", name, config)
	return nil
}
