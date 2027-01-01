package mitrastar

import (
	"context"
	"net/url"
	"testing"
	"testing/synctest"
	"time"
)

func TestRecentPages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reads := 0
		d := device{
			fetch: func(context.Context, string) (string, error) { reads++; return "<html></html>", nil },
			post:  func(context.Context, string, url.Values) error { return nil },
		}.remember()
		read := func(d device, want int) {
			t.Helper()
			if _, err := d.recentPage(t.Context(), "x.cgi"); err != nil || reads != want {
				t.Fatalf("got %d reads and %v, want %d", reads, err, want)
			}
		}
		read(d, 1)
		read(d, 1)
		fresh := d
		fresh.recent = nil
		read(fresh, 2)
		time.Sleep(recentAge)
		read(d, 3)
		if err := d.post(t.Context(), "x.cgi", nil); err != nil {
			t.Fatal(err)
		}
		read(d, 4)
		read(d, 5)
	})
}
