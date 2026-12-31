package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	cmd := New(nil)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--version"})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v, ok := strings.CutPrefix(out.String(), "router-admin version "); !ok || strings.TrimSpace(v) == "" {
		t.Errorf("got %q", out.String())
	}
}
