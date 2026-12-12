package cli

import (
	"os"
	"testing"

	"github.com/kushal1o1/bunker/internal/notify"
)

// TestMain clears the notify URL, so tests that run agent commands never
// send a real message from a developer's shell.
func TestMain(m *testing.M) {
	os.Unsetenv(notify.EnvURL)
	os.Exit(m.Run())
}
