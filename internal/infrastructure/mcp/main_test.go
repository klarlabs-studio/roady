package mcp

import (
	"os"
	"testing"
)

// The tests do not depend on who the developer's shell says they are, and they
// never read or write the developer's own data directory.
func TestMain(m *testing.M) {
	_ = os.Unsetenv("ROADY_USER")
	data, err := os.MkdirTemp("", "roady-data-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_DATA_HOME", data)
	_ = os.Setenv("LOCALAPPDATA", data)
	code := m.Run()
	_ = os.RemoveAll(data)
	os.Exit(code)
}
