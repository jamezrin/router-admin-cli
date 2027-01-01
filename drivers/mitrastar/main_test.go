package mitrastar

import (
	"os"
	"testing"

	"github.com/jamezrin/router-admin-cli/internal/wait"
)

func TestMain(m *testing.M) {
	wait.Sleep = wait.NoSleep
	wifiSettle = 0
	os.Exit(m.Run())
}
