package spec

import (
	"strings"
	"testing"
)

func intentSpec() *ProductSpec {
	return &ProductSpec{ID: "s", Title: "S", Version: "1", Features: []Feature{{
		ID: "f", Title: "Greeting", Description: "say things",
		Requirements: []Requirement{
			{ID: "hello", Title: "hello.txt contains hello", Priority: "high"},
			{ID: "bye", Title: "bye.txt contains bye", Priority: "medium", DependsOn: []string{"hello"}},
		},
	}}}
}

// Every field that states intent is in the hash: a hand edit of any of them
// is intent drift. Titles, priority and dependencies were left out, so the
// common requirement (title only) could be rewritten with no finding.
func TestHashV2CoversEveryIntentField(t *testing.T) {
	edits := map[string]func(*ProductSpec){
		"spec title":              func(s *ProductSpec) { s.Title = "T" },
		"feature title":           func(s *ProductSpec) { s.Features[0].Title = "Farewell" },
		"feature description":     func(s *ProductSpec) { s.Features[0].Description = "x" },
		"requirement title":       func(s *ProductSpec) { s.Features[0].Requirements[1].Title = "bye.txt contains goodbye" },
		"requirement description": func(s *ProductSpec) { s.Features[0].Requirements[1].Description = "x" },
		"requirement priority":    func(s *ProductSpec) { s.Features[0].Requirements[1].Priority = "low" },
		"requirement depends_on":  func(s *ProductSpec) { s.Features[0].Requirements[1].DependsOn = nil },
		"requirement check":       func(s *ProductSpec) { s.Features[0].Requirements[1].Check = &Check{Run: "true"} },
	}
	base := intentSpec().Hash()
	if !strings.HasPrefix(base, "v2:") {
		t.Fatalf("the hash names its version: %q", base)
	}
	for name, edit := range edits {
		s := intentSpec()
		edit(s)
		if s.Hash() == base {
			t.Errorf("%s: a change did not change the hash", name)
		}
	}
}

// Fields are separated: moving text from one field to the next is a change.
// v1 concatenated ID and description with nothing between them.
func TestHashV2SeparatesFields(t *testing.T) {
	a, b := intentSpec(), intentSpec()
	a.Features[0].Requirements[0].ID, a.Features[0].Requirements[0].Description = "hel", "lox"
	b.Features[0].Requirements[0].ID, b.Features[0].Requirements[0].Description = "hello", "x"
	if a.Hash() == b.Hash() {
		t.Error("field boundaries are not part of the hash")
	}
}

// What does not change the intent leaves the hash alone: the order of
// dependencies, an empty list against none, goals and estimates.
func TestHashV2IgnoresWhatIsNotIntent(t *testing.T) {
	base := intentSpec().Hash()
	same := map[string]func(*ProductSpec){
		"dependency order": func(s *ProductSpec) {
			s.Features[0].Requirements[1].DependsOn = []string{"a", "hello"}
		},
		"empty depends_on": func(s *ProductSpec) { s.Features[0].Requirements[0].DependsOn = []string{} },
		"goal link":        func(s *ProductSpec) { s.Features[0].Goal = "g" },
		"estimate":         func(s *ProductSpec) { s.Features[0].Requirements[0].Estimate = "4h" },
	}
	for name, edit := range same {
		s := intentSpec()
		edit(s)
		want := base
		if name == "dependency order" {
			o := intentSpec()
			o.Features[0].Requirements[1].DependsOn = []string{"hello", "a"}
			want = o.Hash()
		}
		if s.Hash() != want {
			t.Errorf("%s changed the hash", name)
		}
	}
}

// Diff names what changed, by requirement and field, so a finding can say
// which requirement moved instead of "the specification has changed".
func TestDiffNamesTheChangedRequirement(t *testing.T) {
	locked, current := intentSpec(), intentSpec()
	current.Features[0].Requirements[1].Title = "bye.txt contains goodbye"
	current.Features[0].Requirements = append(current.Features[0].Requirements, Requirement{ID: "wave", Title: "wave"})
	locked.Features[0].Requirements[0].Check = &Check{Run: "grep -qx hello hello.txt"}

	changes := Diff(locked, current)
	got := map[string]IntentChange{}
	for _, c := range changes {
		got[c.Kind+":"+c.ID] = c
	}
	bye, ok := got["requirement:bye"]
	if !ok || bye.Op != ChangeModified || bye.Feature != "f" {
		t.Fatalf("bye: %+v (all %+v)", bye, changes)
	}
	if len(bye.Fields) != 1 || bye.Fields[0].Name != "title" || bye.Fields[0].From != "bye.txt contains bye" || bye.Fields[0].To != "bye.txt contains goodbye" {
		t.Errorf("bye fields %+v", bye.Fields)
	}
	if got["requirement:wave"].Op != ChangeAdded {
		t.Errorf("wave: %+v", got["requirement:wave"])
	}
	if c := got["requirement:hello"]; c.Op != ChangeModified || c.Fields[0].Name != "check" {
		t.Errorf("hello: %+v", c)
	}
	if len(changes) != 3 {
		t.Errorf("want 3 changes, got %d: %+v", len(changes), changes)
	}
	if len(Diff(intentSpec(), intentSpec())) != 0 {
		t.Error("identical specs differ")
	}
}

// A change v1 could not see is told apart, so drift can say it surfaced
// with the stricter hash rather than just now.
func TestChangeInvisibleToV1(t *testing.T) {
	locked, current := intentSpec(), intentSpec()
	current.Features[0].Requirements[1].Title = "bye.txt contains goodbye"
	if HashV1(locked) != HashV1(current) {
		t.Fatal("v1 hash covered a title")
	}
	if locked.Hash() == current.Hash() {
		t.Fatal("v2 hash missed a title")
	}
}
