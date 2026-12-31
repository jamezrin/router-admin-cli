package drivertest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

// Inputs are examples of the input of an action.
type Inputs[In any] struct {
	Valid   map[string]In
	Refused map[string]RefusedInput[In]
}

// RefusedInput is an invalid input and a part of the error it should give.
type RefusedInput[In any] struct {
	In   In
	Want string
}

// RunAction checks the promises about an action. One that is not harmless must
// send exactly one write.
func RunAction[In, Out any](t *testing.T, s Suite, pick func(*router.Router) router.Action[In, Out], in Inputs[In]) {
	if len(in.Valid) == 0 {
		t.Fatal("no valid inputs to test")
	}
	for name, v := range in.Valid {
		t.Run("runs/"+name, func(t *testing.T) { checkRun(t, s, pick, v) })
		t.Run("does not repeat a failed run/"+name, func(t *testing.T) { checkFailedRun(t, s, pick, v) })
	}
	for name, r := range in.Refused {
		t.Run("refuses/"+name, func(t *testing.T) { checkRefusedInput(t, s, pick, r) })
	}
}

func openAction[In, Out any](t testing.TB, s Suite, pick func(*router.Router) router.Action[In, Out]) (*server, router.Action[In, Out]) {
	t.Helper()
	srv, r := s.open(t)
	a, err := router.Runnable(pick(r))
	if err := untestedIsFine(err); err != nil {
		t.Fatal(err)
	}
	return srv, a
}

func checkRun[In, Out any](t testing.TB, s Suite, pick func(*router.Router) router.Action[In, Out], in In) {
	srv, a := openAction(t, s, pick)
	if err := a.Check(t.Context(), in); err != nil {
		t.Errorf("check: %v", err)
	}
	srv.wantWrites(t, 0)
	if err := router.Run(t.Context(), a, in, func(Out) {}); err != nil {
		t.Errorf("run: %v", err)
	}
	if _, ok := a.(router.Harmless); !ok {
		srv.wantWrites(t, 1)
	}
}

func checkFailedRun[In, Out any](t testing.TB, s Suite, pick func(*router.Router) router.Action[In, Out], in In) {
	srv, a := openAction(t, s, pick)
	srv.answer(Write, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	err := a.Run(t.Context(), in, func(Out) {})
	if n := srv.count(Write); n > 1 || (n == 1 && err == nil) {
		t.Errorf("wrote %d times and got %v, want one write and an error", n, err)
	}
}

func checkRefusedInput[In, Out any](t testing.TB, s Suite, pick func(*router.Router) router.Action[In, Out], r RefusedInput[In]) {
	srv, a := openAction(t, s, pick)
	if err := router.Run(t.Context(), a, r.In, func(Out) {}); err == nil || !strings.Contains(err.Error(), r.Want) {
		t.Errorf("got %v, want %q", err, r.Want)
	}
	srv.wantWrites(t, 0)
}
