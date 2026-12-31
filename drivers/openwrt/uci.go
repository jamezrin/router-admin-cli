package openwrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jamezrin/router-admin-cli/internal/wait"
	"github.com/jamezrin/router-admin-cli/router"
)

// text is the value of a uci option: one string, or a list of them.
type text struct {
	items  []string
	isList bool
}

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*t = text{items: []string{s}}
		return nil
	}
	t.isList = true
	return json.Unmarshal(b, &t.items)
}

func (t text) String() string { return strings.Join(t.items, " ") }

// words splits t the way OpenWrt does, as many options accept both a list and
// words in a string.
func (t text) words() []string { return strings.Fields(t.String()) }

// section is a section of a uci configuration file.
type section struct {
	name, kind string
	index      int
	options    map[string]text
}

func (s *section) UnmarshalJSON(b []byte) error {
	var meta struct {
		Name  string `json:".name"`
		Type  string `json:".type"`
		Index int    `json:".index"`
	}
	if err := json.Unmarshal(b, &meta); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*s = section{name: meta.Name, kind: meta.Type, index: meta.Index, options: map[string]text{}}
	for k, v := range raw {
		if strings.HasPrefix(k, ".") {
			continue
		}
		var t text
		if err := json.Unmarshal(v, &t); err != nil {
			return err
		}
		s.options[k] = t
	}
	return nil
}

func (s section) get(option string) string { return s.options[option].String() }

// on reads a yes or no option as OpenWrt does.
func (s section) on(option string, byDefault bool) bool {
	switch s.get(option) {
	case "1", "on", "true", "yes", "enabled":
		return true
	case "0", "off", "false", "no", "disabled":
		return false
	}
	return byDefault
}

// sections returns those of a type, in the order of the file.
func (d device) sections(ctx context.Context, config, kind string) ([]section, error) {
	var v struct {
		Values map[string]section `json:"values"`
	}
	err := d.call(ctx, "uci", "get", map[string]string{"config": config, "type": kind}, &v)
	if err != nil {
		return nil, fmt.Errorf("%s configuration: %w", config, err)
	}
	if v.Values == nil {
		return nil, fmt.Errorf("%s configuration: %w", config, errUnexpected)
	}
	out := make([]section, 0, len(v.Values))
	for _, s := range v.Values {
		if s.name == "" || s.kind != kind {
			return nil, fmt.Errorf("%s configuration: %w", config, errUnexpected)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b section) int { return a.index - b.index })
	return out, nil
}

// change is one operation on a section. Options that it does not name keep
// their value.
type change struct {
	method string // add, set or delete
	args   map[string]any
}

func addSection(config, kind string, values map[string]any) change {
	return change{"add", map[string]any{"config": config, "type": kind, "values": values}}
}

func setOptions(config, section string, values map[string]any) change {
	return change{"set", map[string]any{"config": config, "section": section, "values": values}}
}

func deleteSection(config, section string) change {
	return change{"delete", map[string]any{"config": config, "section": section}}
}

var (
	// holdoff is how long to wait before checking that the router can still be
	// reached, as it takes a while to act on a change. LuCI waits as long.
	holdoff = 4 * time.Second
	// confirmInterval is the wait between attempts to confirm a change.
	confirmInterval = time.Second
)

// rollbackSeconds is how long the router waits for a confirmation before it
// undoes a change.
const rollbackSeconds = 30

// nothingStaged returns an error if the session has changes that are not
// applied. They would be read as if they were, and applied with the next one.
func (d device) nothingStaged(ctx context.Context) error {
	var staged struct {
		Changes map[string]json.RawMessage `json:"changes"`
	}
	if err := d.call(ctx, "uci", "changes", nil, &staged); err != nil {
		return err
	}
	if len(staged.Changes) > 0 {
		return errors.New("this session has changes that were not applied; try again in a new one")
	}
	return nil
}

// commit writes a change. The change is staged in the session first, and then
// applied on condition that Confirm follows. If the change cuts the connection,
// the router undoes it.
func (d device) commit(ctx context.Context, c change) error {
	if err := d.nothingStaged(ctx); err != nil {
		return err
	}
	if err := d.call(ctx, "uci", c.method, c.args, nil); err != nil {
		return err
	}
	err := d.call(ctx, "uci", "apply", map[string]any{"rollback": true, "timeout": rollbackSeconds}, nil)
	var refused ubusStatus
	switch {
	case errors.Is(err, statusPermissionDenied):
		return errors.New("the router is waiting for another change to be confirmed; nothing was written")
	case errors.As(err, &refused), errors.Is(err, errDenied):
		return fmt.Errorf("the router refused the change: %w", err)
	case err != nil:
		return fmt.Errorf("%w: %w", router.ErrInterrupted, err)
	}
	return nil
}

// editor is embedded by the features that edit a list of T.
type editor[T any] struct{ writer }

// Impact implements router.Impacter.
func (editor[T]) Impact(context.Context, router.Edit[T]) (router.Impact, error) {
	return router.Impact{Reverts: true}, nil
}

// Confirm implements router.Confirmer. It uses a new connection, as one that is
// already open may outlive a change that lets no more in.
func (w writer) Confirm(ctx context.Context) error {
	if err := wait.Sleep(ctx, holdoff); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, rollbackSeconds*time.Second-holdoff)
	defer cancel()
	for {
		w.http.CloseIdleConnections()
		err := w.call(ctx, "uci", "confirm", nil, nil)
		var refused ubusStatus
		switch {
		case err == nil:
			return nil
		case errors.Is(err, statusNoData):
			// Either an earlier attempt worked and its answer was lost, or it is
			// too late. The router stages the change again when it undoes it.
			if err := w.nothingStaged(ctx); err != nil {
				return errors.New("the router undid the change")
			}
			return nil
		case errors.As(err, &refused), errors.Is(err, errDenied):
			return err
		}
		if wait.Sleep(ctx, confirmInterval) != nil {
			return err
		}
	}
}
