package spec_test

import (
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// A plan can hold a feature's title in feature_id, as agents wrote it, or a
// slug from an older roady. Both name a real feature (#73).
func TestFeatureAliases(t *testing.T) {
	aliases := spec.NewFeatureAliases([]spec.Feature{
		{ID: "phase-a-pilot-finalization-2-weeks", Title: "Phase A — Pilot Finalization (2 weeks)"},
		{ID: "user-authentication", Title: "User Authentication"},
	})
	for name, want := range map[string]string{
		"Phase A — Pilot Finalization (2 weeks)": "phase-a-pilot-finalization-2-weeks",
		"phase-a-—-pilot-finalization-(2-weeks)": "phase-a-pilot-finalization-2-weeks",
		"User Authentication":                    "user-authentication",
		"  user authentication  ":                "user-authentication",
		"USER-AUTHENTICATION":                    "user-authentication",
		"no-such-feature":                        "",
	} {
		if got, ok := aliases.Resolve(name); got != want || ok != (want != "") {
			t.Errorf("%q resolves to %q %v, want %q", name, got, ok, want)
		}
	}
	if !aliases.IsID("user-authentication") || aliases.IsID("User Authentication") {
		t.Error("an id is an id, a title is not")
	}
	if got, ok := spec.NewFeatureAliases(nil).Resolve("anything"); ok {
		t.Errorf("without features it resolved to %q", got)
	}
}
