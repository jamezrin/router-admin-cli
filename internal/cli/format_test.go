package cli

import (
	"testing"

	"github.com/jamezrin/router-admin-cli/router"
)

func TestOptionalColumns(t *testing.T) {
	open, limited := router.PortForward{Name: "a"}, router.PortForward{Name: "b", Restriction: "only from 198.51.100.0/24"}
	last := func(rows [][]string, i int) string { return rows[i][len(rows[i])-1] }
	if rows := forwardTable([]router.PortForward{open}); last(rows, 0) != "ENABLED" {
		t.Errorf("got %v", rows)
	}
	if rows := forwardTable([]router.PortForward{open, limited}); last(rows, 0) != "RESTRICTION" || last(rows, 1) != "-" || last(rows, 2) != limited.Restriction {
		t.Errorf("got %v", rows)
	}
	if rows := leaseTable([]router.StaticLease{{Name: "nas"}}); last(rows, 0) != "NAME" || last(rows, 1) != "nas" {
		t.Errorf("got %v", rows)
	}
}
