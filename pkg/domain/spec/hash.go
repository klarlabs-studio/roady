package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// HashVersion is the version of Hash's encoding. It is the prefix of every
// hash ("v2:…"), so a stored hash says which fields it covers.
//
// v1 hashed the spec ID, version and title, feature IDs and descriptions,
// requirement IDs and descriptions and checks, concatenated without
// separators. It left out feature and requirement titles, priority and
// dependencies, so a requirement written as a title alone (the common case)
// could be rewritten by hand with no drift finding (G3). v2 covers every
// intent field in an unambiguous encoding. See docs/adr/0002-spec-hash-v2.md.
const HashVersion = 2

// intent is the part of a spec that a plan is approved for: what drift
// compares and what Hash covers. Goals, decisions, estimates and sources
// order or annotate the work; they are not intent.
type intent struct {
	ID       string          `json:"id"`
	Version  string          `json:"version"`
	Title    string          `json:"title"`
	Features []featureIntent `json:"features"`
}

type featureIntent struct {
	ID           string              `json:"id"`
	Title        string              `json:"title"`
	Description  string              `json:"description"`
	Requirements []requirementIntent `json:"requirements"`
}

type requirementIntent struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Priority    string   `json:"priority"`
	DependsOn   []string `json:"depends_on"`
	CheckRun    string   `json:"check_run,omitempty"`
	CheckManual string   `json:"check_manual,omitempty"`
}

func intentOf(s *ProductSpec) intent {
	in := intent{ID: s.ID, Version: s.Version, Title: s.Title, Features: []featureIntent{}}
	for _, f := range s.Features {
		fi := featureIntent{ID: f.ID, Title: f.Title, Description: f.Description, Requirements: []requirementIntent{}}
		for _, r := range f.Requirements {
			fi.Requirements = append(fi.Requirements, requirementIntentOf(r))
		}
		in.Features = append(in.Features, fi)
	}
	return in
}

func requirementIntentOf(r Requirement) requirementIntent {
	deps := append([]string{}, r.DependsOn...)
	sort.Strings(deps) // the order of dependencies carries no meaning
	ri := requirementIntent{ID: r.ID, Title: r.Title, Description: r.Description, Priority: r.Priority, DependsOn: deps}
	if r.Check != nil {
		ri.CheckRun, ri.CheckManual = r.Check.Run, r.Check.Manual
	}
	return ri
}

// Hash returns a deterministic hash of the spec's intent for drift
// detection, prefixed with its version: "v2:<sha256 hex>". The fields are
// JSON-encoded, so no two different intents share an encoding.
func (s *ProductSpec) Hash() string {
	data, _ := json.Marshal(intentOf(s)) // a struct of strings cannot fail to encode
	sum := sha256.Sum256(data)
	return fmt.Sprintf("v%d:%s", HashVersion, hex.EncodeToString(sum[:]))
}

// IntentHash identifies one revision of a requirement's intent: the fields
// Hash covers for it, in the same versioned form. A task records it when it
// is verified, so a later change to the requirement shows the verification
// was of an older intent.
func (r Requirement) IntentHash() string {
	data, _ := json.Marshal(requirementIntentOf(r))
	sum := sha256.Sum256(data)
	return fmt.Sprintf("v%d:%s", HashVersion, hex.EncodeToString(sum[:]))
}

// FindRequirement returns the requirement with id and its feature's ID.
func (s *ProductSpec) FindRequirement(id string) (*Requirement, string, bool) {
	for fi := range s.Features {
		for ri := range s.Features[fi].Requirements {
			if s.Features[fi].Requirements[ri].ID == id {
				return &s.Features[fi].Requirements[ri], s.Features[fi].ID, true
			}
		}
	}
	return nil, "", false
}

// HashV1 is the hash before v2. It exists only so drift can tell a change
// v1 could not see from a new one; nothing stores or compares it otherwise.
func HashV1(s *ProductSpec) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s:%s:%s", s.ID, s.Version, s.Title)
	for _, f := range s.Features {
		h.Write([]byte(f.ID))
		h.Write([]byte(f.Description))
		for _, r := range f.Requirements {
			h.Write([]byte(r.ID))
			h.Write([]byte(r.Description))
			if r.Check != nil {
				_, _ = fmt.Fprintf(h, "check:%s|%s", r.Check.Run, r.Check.Manual)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ChangeOp says how an element of the intent changed.
type ChangeOp string

const (
	ChangeAdded    ChangeOp = "added"
	ChangeRemoved  ChangeOp = "removed"
	ChangeModified ChangeOp = "modified"
)

// FieldChange is one field's value before and after.
type FieldChange struct {
	Name string
	From string
	To   string
}

// IntentChange is one element of the intent that differs between two specs:
// the spec itself, a feature or a requirement.
type IntentChange struct {
	Kind    string // "spec", "feature" or "requirement"
	ID      string
	Feature string // the requirement's feature
	Title   string // the current title, or the old one when removed
	Op      ChangeOp
	Fields  []FieldChange
	// Requirements lists the requirements of a feature that was added or
	// removed with them; they are not reported again on their own.
	Requirements []string
}

// Diff lists what changed in the intent from locked to current, over exactly
// the fields Hash covers: two specs with the same hash have no changes. Order
// follows current, with removed elements after.
func Diff(locked, current *ProductSpec) []IntentChange {
	was, now := intentOf(locked), intentOf(current)
	var out []IntentChange
	if fields := diffFields([][3]string{{"id", was.ID, now.ID}, {"version", was.Version, now.Version}, {"title", was.Title, now.Title}}); len(fields) > 0 {
		out = append(out, IntentChange{Kind: "spec", ID: now.ID, Title: now.Title, Op: ChangeModified, Fields: fields})
	}

	oldFeatures := map[string]featureIntent{}
	oldReqs := map[string]requirementIntent{}
	oldReqFeature := map[string]string{}
	for _, f := range was.Features {
		oldFeatures[f.ID] = f
		for _, r := range f.Requirements {
			oldReqs[r.ID], oldReqFeature[r.ID] = r, f.ID
		}
	}
	seenF, seenR := map[string]bool{}, map[string]bool{}
	for _, f := range now.Features {
		seenF[f.ID] = true
		old, existed := oldFeatures[f.ID]
		switch {
		case !existed:
			added := IntentChange{Kind: "feature", ID: f.ID, Title: f.Title, Op: ChangeAdded}
			for _, r := range f.Requirements {
				if _, moved := oldReqs[r.ID]; !moved {
					seenR[r.ID] = true
					added.Requirements = append(added.Requirements, r.ID)
				}
			}
			out = append(out, added)
		default:
			if fields := diffFields([][3]string{{"title", old.Title, f.Title}, {"description", old.Description, f.Description}}); len(fields) > 0 {
				out = append(out, IntentChange{Kind: "feature", ID: f.ID, Title: f.Title, Op: ChangeModified, Fields: fields})
			}
		}
		for _, r := range f.Requirements {
			if seenR[r.ID] {
				continue // reported with its new feature
			}
			seenR[r.ID] = true
			old, ok := oldReqs[r.ID]
			if !ok {
				out = append(out, IntentChange{Kind: "requirement", ID: r.ID, Feature: f.ID, Title: r.Title, Op: ChangeAdded})
				continue
			}
			fields := diffFields([][3]string{
				{"feature", oldReqFeature[r.ID], f.ID},
				{"title", old.Title, r.Title},
				{"description", old.Description, r.Description},
				{"priority", old.Priority, r.Priority},
				{"depends_on", strings.Join(old.DependsOn, ", "), strings.Join(r.DependsOn, ", ")},
				{"check", checkText(old), checkText(r)},
			})
			if len(fields) > 0 {
				out = append(out, IntentChange{Kind: "requirement", ID: r.ID, Feature: f.ID, Title: r.Title, Op: ChangeModified, Fields: fields})
			}
		}
	}
	for _, f := range was.Features {
		removed := IntentChange{Kind: "feature", ID: f.ID, Title: f.Title, Op: ChangeRemoved}
		for _, r := range f.Requirements {
			switch {
			case seenR[r.ID]:
			case !seenF[f.ID]:
				removed.Requirements = append(removed.Requirements, r.ID)
			default:
				out = append(out, IntentChange{Kind: "requirement", ID: r.ID, Feature: f.ID, Title: r.Title, Op: ChangeRemoved})
			}
		}
		if !seenF[f.ID] {
			out = append(out, removed)
		}
	}
	return out
}

func checkText(r requirementIntent) string {
	switch {
	case r.CheckRun != "":
		return "run: " + r.CheckRun
	case r.CheckManual != "":
		return "manual: " + r.CheckManual
	}
	return ""
}

func diffFields(pairs [][3]string) []FieldChange {
	var out []FieldChange
	for _, p := range pairs {
		if p[1] != p[2] {
			out = append(out, FieldChange{Name: p[0], From: p[1], To: p[2]})
		}
	}
	return out
}
