package router

import (
	"context"
	"errors"
	"testing"
)

type stubDriver struct {
	Driver
	name string
	err  error
}

func (d stubDriver) Name() string { return d.name }

func (d stubDriver) Detect(context.Context, Endpoint) (Identity, error) {
	return Identity{Driver: d.name}, d.err
}

func TestDetectTriesAll(t *testing.T) {
	slow, tls := stubDriver{name: "slow", err: context.DeadlineExceeded}, stubDriver{name: "tls", err: errors.New("bad certificate")}
	other, good := stubDriver{name: "other", err: ErrNotDetected}, stubDriver{name: "good"}
	if d, id, err := Detect(t.Context(), []Driver{slow, other, good}, Endpoint{}); err != nil || d.Name() != "good" || id.Driver != "good" {
		t.Errorf("got %+v, %v", id, err)
	}
	if _, _, err := Detect(t.Context(), []Driver{slow, other, tls}, Endpoint{}); !errors.Is(err, slow.err) || !errors.Is(err, tls.err) {
		t.Errorf("got %v, want both errors", err)
	}
	if _, _, err := Detect(t.Context(), []Driver{other}, Endpoint{}); !errors.Is(err, ErrNotDetected) {
		t.Errorf("got %v, want ErrNotDetected", err)
	}
}
