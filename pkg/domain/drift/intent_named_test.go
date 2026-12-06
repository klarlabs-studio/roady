package drift_test

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/drift"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

func greeting() *spec.ProductSpec {
	return &spec.ProductSpec{ID: "s", Title: "S", Features: []spec.Feature{{ID: "greet", Title: "Greeting",
		Requirements: []spec.Requirement{
			{ID: "hello", Title: "hello.txt contains hello", Check: &spec.Check{Run: "grep -qx hello hello.txt"}},
			{ID: "bye", Title: "bye.txt contains bye", Check: &spec.Check{Run: "grep -qx bye bye.txt"}},
		}}}}
}

// A finding names the requirement that changed and what changed in it, so
// the reader knows where to look instead of "the specification has changed".
func TestIntentDriftNamesTheRequirement(t *testing.T) {
	locked, current := greeting(), greeting()
	current.Features[0].Requirements[1].Check = &spec.Check{Run: "true"}

	issues := drift.NewDriftDetector().DetectIntentDrift(current, locked)
	if len(issues) != 1 {
		t.Fatalf("want 1 issue, got %+v", issues)
	}
	is := issues[0]
	if is.ComponentID != "bye" || is.Type != drift.DriftTypeSpec || is.Category != drift.CategoryMismatch {
		t.Errorf("issue %+v", is)
	}
	for _, want := range []string{"bye", "check", "grep -qx bye bye.txt", "true"} {
		if !strings.Contains(is.Message, want) {
			t.Errorf("message lacks %q: %s", want, is.Message)
		}
	}
	if strings.Contains(is.Message, "spec hash v2") {
		t.Errorf("a check change was visible before v2: %s", is.Message)
	}
}

// A hand edit of a title is intent drift. It was invisible before hash v2,
// and the finding says so, so a project upgrading sees why it appeared now.
func TestTitleEditIsIntentDriftAndMarkedAsNewlyVisible(t *testing.T) {
	locked, current := greeting(), greeting()
	current.Features[0].Requirements[1].Title = "bye.txt contains goodbye"

	issues := drift.NewDriftDetector().DetectIntentDrift(current, locked)
	if len(issues) != 1 || issues[0].ComponentID != "bye" {
		t.Fatalf("issues %+v", issues)
	}
	if !strings.Contains(issues[0].Message, "spec hash v2") {
		t.Errorf("the migration is not explained: %s", issues[0].Message)
	}
	if !strings.Contains(issues[0].Hint, "roady drift accept") {
		t.Errorf("hint: %s", issues[0].Hint)
	}
}
