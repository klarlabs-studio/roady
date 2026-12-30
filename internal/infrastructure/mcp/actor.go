package mcp

import (
	"os"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// actingAs is who a call is recorded under: the first name the call gives,
// else ROADY_USER of the server, else the anonymous agent. Never the person of
// the git config, who did not make the call.
func actingAs(given ...string) string {
	for _, name := range append(given, os.Getenv("ROADY_USER")) {
		if name = strings.TrimSpace(name); name != "" {
			return name
		}
	}
	return planning.AnonymousHolder
}
