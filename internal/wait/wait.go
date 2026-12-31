// Package wait pauses in a way that tests can skip.
package wait

import (
	"context"
	"time"
)

// Sleep waits for d or until ctx is done, and returns its error. Tests of a
// whole package may replace it with NoSleep in TestMain.
var Sleep = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NoSleep returns at once.
func NoSleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }
