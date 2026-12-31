package openwrt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/router"
)

const (
	ubusPath       = "/ubus"
	maxAnswerSize  = 16 << 20
	defaultUser    = "root"
	anonymous      = "00000000000000000000000000000000"
	requestTimeout = 20 * time.Second

	codeObjectNotFound = -32000
	codeAccessDenied   = -32002
)

var (
	errStatus     = errors.New("unexpected HTTP status")
	errUnexpected = errors.New("the router did not answer as OpenWrt does")
	// errDenied is also the answer to every call once the session has expired.
	errDenied = errors.New("the router denied access; the session may have expired, or the user lacks permission")
)

// ubusStatus is the first element of every answer. Zero is success.
type ubusStatus int

const (
	statusNotFound         ubusStatus = 4
	statusNoData           ubusStatus = 5
	statusPermissionDenied ubusStatus = 6
)

func (s ubusStatus) Error() string {
	switch s {
	case statusNotFound:
		return "not found"
	case statusNoData:
		return "no data"
	case statusPermissionDenied:
		return "permission denied"
	}
	return fmt.Sprintf("ubus error %d", int(s))
}

// call is one ubus method call.
type call struct {
	object, method string
	args           any // nil for none
}

func (c call) String() string { return c.object + " " + c.method }

// client speaks ubus JSON-RPC over HTTP.
type client struct {
	url     string
	http    *http.Client
	session string
}

func newClient(e router.Endpoint) (*client, error) {
	u, err := url.Parse(e.URL)
	if err != nil {
		return nil, err
	}
	t, err := e.Transport()
	if err != nil {
		return nil, err
	}
	return &client{
		url:     u.JoinPath(ubusPath).String(),
		session: anonymous,
		http: &http.Client{
			Transport:     t,
			Timeout:       requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type rpcRequest struct {
	Version string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  [4]any `json:"params"`
}

// answer is the result of one call.
type answer struct {
	data json.RawMessage
	err  error
}

// decode stores the data of a successful answer in v, unless it is nil.
func (a answer) decode(v any) error {
	if a.err != nil || v == nil {
		return a.err
	}
	if a.data == nil {
		return fmt.Errorf("%w: it has no data", errUnexpected)
	}
	if err := json.Unmarshal(a.data, v); err != nil {
		return fmt.Errorf("%w: %w", errUnexpected, err)
	}
	return nil
}

// batch makes several calls in one request, and returns their answers in the
// same order.
func (c *client) batch(ctx context.Context, calls ...call) ([]answer, error) {
	reqs := make([]rpcRequest, len(calls))
	for i, k := range calls {
		if k.args == nil {
			k.args = struct{}{}
		}
		reqs[i] = rpcRequest{"2.0", i, "call", [4]any{c.session, k.object, k.method, k.args}}
	}
	body, err := json.Marshal(reqs)
	if err != nil {
		return nil, err
	}
	b, err := c.post(ctx, body)
	if err != nil {
		return nil, err
	}
	var resps []struct {
		Result []json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &resps); err != nil || len(resps) != len(calls) {
		return nil, errUnexpected
	}
	out := make([]answer, len(calls))
	for i, r := range resps {
		var status ubusStatus
		switch {
		case r.Error != nil && r.Error.Code == codeAccessDenied:
			out[i].err = errDenied
		case r.Error != nil && r.Error.Code == codeObjectNotFound:
			out[i].err = fmt.Errorf("%w: it has no %q service, which comes with LuCI", router.ErrUnsupported, calls[i].object)
		case r.Error != nil:
			out[i].err = errors.New(r.Error.Message)
		case len(r.Result) == 0 || json.Unmarshal(r.Result[0], &status) != nil:
			out[i].err = errUnexpected
		case status != 0:
			out[i].err = status
		case len(r.Result) > 1:
			out[i].data = r.Result[1]
		}
		if out[i].err != nil {
			out[i].err = fmt.Errorf("%s: %w", calls[i], out[i].err)
		}
	}
	return out, nil
}

// call makes one call and stores its data in v, unless it is nil.
func (c *client) call(ctx context.Context, object, method string, args, v any) error {
	as, err := c.batch(ctx, call{object, method, args})
	if err != nil {
		return err
	}
	return as[0].decode(v)
}

func (c *client) post(ctx context.Context, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	// Otherwise Go sends the request again if a kept connection was closed.
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s", errStatus, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxAnswerSize))
}

// login never retries, so a wrong password costs exactly one attempt.
func (c *client) login(ctx context.Context, cr router.Credentials) error {
	user := cr.Username
	if user == "" {
		user = defaultUser
	}
	var s struct {
		ID string `json:"ubus_rpc_session"`
	}
	err := c.call(ctx, "session", "login", map[string]string{"username": user, "password": cr.Password}, &s)
	if errors.Is(err, statusPermissionDenied) {
		return router.ErrBadPassword
	}
	if err != nil {
		return err
	}
	if s.ID == "" || strings.Trim(s.ID, "0") == "" {
		return fmt.Errorf("%w: it did not start a session", errUnexpected)
	}
	c.session = s.ID
	return nil
}

// Close logs out if the router allows it. By default it does not, and forgets
// the session after five idle minutes. Close has its own deadline so that it
// still runs when the command's context was cancelled.
func (c *client) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	defer c.http.CloseIdleConnections()
	err := c.call(ctx, "session", "destroy", map[string]string{"ubus_rpc_session": c.session}, nil)
	if errors.Is(err, errDenied) || errors.Is(err, statusNotFound) {
		return nil
	}
	return err
}
