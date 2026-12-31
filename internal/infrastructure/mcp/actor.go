package mcp

import (
	"fmt"
	"os"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	mcpserver "go.klarlabs.de/mcp/server"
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

// refuseIdentity checks the names a call gives for who is acting. They go into
// the log that is committed, so they are held to what a text there is held to.
// nil means they are fine.
func refuseIdentity(names ...string) *mcpserver.StructuredResult {
	for _, name := range names {
		err := planning.RefusePrivateText(name)
		if err == nil && (application.PlainText(name) != name || strings.ContainsAny(name, "\n\t")) {
			err = fmt.Errorf("it has control characters or invisible formatting: nothing was written")
		}
		if err != nil {
			return mcpErr("actor, agent, owner or session_id refused: " + err.Error())
		}
	}
	return nil
}
