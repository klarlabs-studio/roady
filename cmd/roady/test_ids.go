//go:build roadytest

// Only in the binary the end-to-end tests build: it gives tasks ids a test can
// name, those its `--id` asks for or ones made of what the task is made for.

package main

import (
	"os"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

func init() {
	application.MakeTaskID = func(madeFor string) string {
		if id := os.Getenv("ROADY_TEST_ID"); id != "" {
			return id
		}
		if name, ok := strings.CutPrefix(madeFor, "name:"); ok && name != "" {
			return name
		}
		if _, what, ok := strings.Cut(madeFor, ":"); ok {
			madeFor = what
		}
		if madeFor == "" {
			return planning.NewTaskID()
		}
		return "task-" + spec.Slugify(strings.TrimPrefix(madeFor, "task-"))
	}
}
