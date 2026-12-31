package router

import (
	"context"
	"io"
)

// Action does something once, such as a reboot or a ping, and is never retried.
// Use Run rather than calling its method.
//
// Actions are confirmed by the user unless they implement Harmless. They may
// also implement Tester, Impacter and Reopener.
type Action[In, Out any] interface {
	// Check reports why the router would refuse in. It never writes.
	Check(ctx context.Context, in In) error
	// Run does it, and calls emit with each result as soon as it arrives: once
	// per reply for a ping, never if there is nothing to tell.
	Run(ctx context.Context, in In, emit func(Out)) error
}

// None is the input or the results of an action that has none.
type None struct{}

// Harmless is implemented by actions that change nothing, such as a ping.
type Harmless interface{ Harmless() }

// Runnable returns a, or ErrUnsupported if it is nil. With ErrUntested it
// returns the action too, for users who accept the risk.
func Runnable[In, Out any](a Action[In, Out]) (Action[In, Out], error) {
	return writable[Action[In, Out]](a)
}

// Run checks in and runs a once. If a ends the session, it waits until the
// router is back. Cancelling ctx only stops actions that are harmless.
func Run[In, Out any](ctx context.Context, a Action[In, Out], in In, emit func(Out)) error {
	if err := a.Check(ctx, in); err != nil {
		return err
	}
	if _, ok := a.(Harmless); ok {
		return a.Run(ctx, in, emit)
	}
	return write(ctx, a, in, func(ctx context.Context) error { return a.Run(ctx, in, emit) }, nil)
}

// Downloader gives a file, such as a backup, which may contain secrets.
type Downloader interface {
	Download(ctx context.Context, w io.Writer) error
}

// File is a file to upload.
type File struct {
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	io.ReadSeeker `json:"-"`
}

// Uploader takes a file, such as a backup to restore or a firmware. Use Upload
// rather than calling its method. It may also implement Tester, Impacter and
// Reopener.
type Uploader interface {
	// Check reports why the router would refuse f, by its size and header. It
	// never writes, and may leave f at any position.
	Check(ctx context.Context, f File) error
	// Upload sends f, from its start, once.
	Upload(ctx context.Context, f File) error
}

// Uploadable is like Runnable for an Uploader.
func Uploadable(u Uploader) (Uploader, error) { return writable[Uploader](u) }

// Upload checks f and sends it once. If that ends the session, it waits until
// the router is back.
func Upload(ctx context.Context, u Uploader, f File) error {
	if err := checkFile(ctx, u, f); err != nil {
		return err
	}
	return write(ctx, u, f, func(ctx context.Context) error { return u.Upload(ctx, f) }, nil)
}

// checkFile leaves f at its start.
func checkFile(ctx context.Context, u Uploader, f File) error {
	if err := u.Check(ctx, f); err != nil {
		return err
	}
	_, err := f.Seek(0, io.SeekStart)
	return err
}
