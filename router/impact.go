package router

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"time"

	"github.com/jamezrin/router-admin-cli/internal/wait"
)

var (
	// ErrInterrupted means that a write was sent but no answer arrived, so the
	// router may have applied it. Drivers wrap the cause with it.
	ErrInterrupted = errors.New("the connection was lost before the router answered")
	// ErrReverting means that a change was not confirmed, so the router undoes it.
	ErrReverting = errors.New("the change was not confirmed, so the router will undo it by itself")
	// ErrDisconnected means that a write was sent, but the router did
	// not come back.
	ErrDisconnected = errors.New("the change was sent, but the connection to the router was not recovered. Do not repeat it: reconnect and check the setting first")
)

// Impact is what a change does besides changing a setting. The zero value is
// nothing worth telling, and a session that goes on.
type Impact struct {
	// Warning tells the user what happens, such as "Internet and phone are cut
	// for a minute" or "every port of the device is exposed".
	Warning string `json:"warning,omitempty"`
	// Lockout means the user may be unable to reach the router afterwards.
	Lockout bool `json:"lockout,omitempty"`
	// Reconnect is set if the change ends the session, by restarting the router
	// or the network that leads to it, or by moving the router. Leave it nil if
	// the change can be read back in the same session.
	Reconnect *Reconnect `json:"reconnect,omitempty"`
	// Settle is how long the router may take to show the change in the same
	// session, or 0 for the usual time.
	Settle time.Duration `json:"-"`
	// Reverts means that the router undoes the change by itself unless it is
	// confirmed, so a Lockout is only temporary. The writer must be a Confirmer.
	Reverts bool `json:"reverts,omitempty"`
	// Final means that there is no router to come back to, as after a factory
	// reset. Only for actions and uploads.
	Final bool `json:"final,omitempty"`
}

// Reconnect tells how to log in again after a change.
type Reconnect struct {
	// Address is where the router answers afterwards, if it moves.
	Address netip.Addr `json:"address,omitzero"`
	// Delay is the time the router takes to go down, 5 seconds by default.
	// Checking earlier could find it still up and unchanged.
	Delay time.Duration `json:"-"`
	// Timeout is how long to wait for the router, 3 minutes by default.
	Timeout time.Duration `json:"-"`
}

// Impacter is implemented by writers whose changes have an impact. C is Edit[T]
// for settings and lists, the input for actions and File for uploads. Add
//
//	var _ router.Impacter[router.Edit[T]] = editor{}
//
// next to an implementation.
type Impacter[C any] interface {
	// Impact describes the effects of a change that passed Check. It never
	// writes.
	Impact(ctx context.Context, change C) (Impact, error)
}

// Reopener is implemented by writers whose changes need to Reconnect. A driver should
// implement it once, on the type that its writers embed.
type Reopener interface {
	// Reopen makes all features of the router work again, at addr if it is
	// valid. It logs in, trying the password once, unless the last session is
	// still alive and worth keeping.
	Reopen(ctx context.Context, addr netip.Addr) error
}

// Confirmer is implemented by writers whose router undoes a change unless it is
// told to keep it. Confirm is called once the change was verified, and never if
// that failed.
type Confirmer interface {
	Confirm(ctx context.Context) error
}

func impactOf[C any](ctx context.Context, w any, change C) (Impact, error) {
	if i, ok := w.(Impacter[C]); ok {
		return i.Impact(ctx, change)
	}
	// A wrong signature must not hide an impact.
	if _, ok := reflect.TypeOf(w).MethodByName("Impact"); ok {
		return Impact{}, fmt.Errorf("driver bug: %T does not implement Impacter[%v]", w, reflect.TypeFor[C]())
	}
	return Impact{}, nil
}

const (
	defaultDelay      = 5 * time.Second
	defaultReturn     = 3 * time.Minute
	reconnectInterval = 5 * time.Second
)

// verifyFunc reports whether the router has the expected settings.
type verifyFunc func(context.Context) (bool, error)

// reconnect waits until the router is back, logs in and runs verify,
// if any. A rejected password is not tried again. The user can stop the wait by
// cancelling user, whose deadline is ignored.
func reconnect(user context.Context, s Reopener, d Reconnect, verify verifyFunc) error {
	if d.Delay == 0 {
		d.Delay = defaultDelay
	}
	if d.Timeout == 0 {
		d.Timeout = defaultReturn
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(user), d.Delay+d.Timeout)
	defer cancel()
	defer context.AfterFunc(user, func() {
		if errors.Is(user.Err(), context.Canceled) {
			cancel()
		}
	})()

	var (
		open bool
		last error
	)
	pause := d.Delay
	for waited := time.Duration(0); waited < d.Timeout; waited += reconnectInterval {
		if wait.Sleep(ctx, pause) != nil {
			break
		}
		pause = reconnectInterval
		if !open {
			last = s.Reopen(ctx, d.Address)
			if errors.Is(last, ErrBadPassword) {
				break
			}
			open = last == nil
		}
		if !open {
			continue
		}
		if verify == nil {
			return nil
		}
		ok, err := verify(ctx)
		if ok && err == nil {
			return nil
		}
		open, last = err == nil, err
	}
	switch {
	case open:
		return ErrUnverified
	case errors.Is(user.Err(), context.Canceled):
		last = context.Canceled
	case last == nil:
		last = ctx.Err()
	}
	if d.Address.IsValid() {
		return fmt.Errorf("%w (expected at %s): %w", ErrDisconnected, d.Address, last)
	}
	return fmt.Errorf("%w: %w", ErrDisconnected, last)
}
