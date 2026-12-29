package mcp

import (
	"os"
	"testing"
)

// The tests do not depend on who the developer's shell says they are.
func TestMain(m *testing.M) {
	_ = os.Unsetenv("ROADY_USER")
	os.Exit(m.Run())
}
