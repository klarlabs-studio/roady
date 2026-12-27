package application_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// driftedRepo is an approved project whose spec.yaml was edited by hand after
// the lock was taken.
func driftedRepo(t *testing.T, edit bool) *storage.FilesystemRepository {
	t.Helper()
	repo := storage.NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	sp := &spec.ProductSpec{ID: "s", Title: "S", Features: []spec.Feature{{ID: "base", Title: "Agreed"}}}
	steps := []error{
		repo.SaveSpec(sp), repo.SaveSpecLock(sp), repo.SaveState(planning.NewExecutionState("s")),
		repo.SavePlan(&planning.Plan{ID: "p", SpecID: "s", ApprovalStatus: planning.ApprovalApproved,
			Tasks: []planning.Task{{ID: "a", Title: "A", FeatureID: "base"}}}),
	}
	if edit {
		sp.Features[0].Title = "Edited by hand"
		steps = append(steps, repo.SaveSpec(sp))
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// Only the user accepts drift. A capture that replaced the lock accepted
// every hand edit of the spec without asking and without a word.
func TestACaptureDoesNotAcceptOutstandingDrift(t *testing.T) {
	docs := map[string]application.CaptureDoc{
		"task":    {Tasks: []application.CaptureTask{{ID: "b", Title: str("B")}}},
		"goal":    {Goals: []application.CaptureGoal{{ID: "g", Title: str("G")}}},
		"feature": {Features: []application.CaptureFeature{{ID: "new", Title: str("New")}}},
	}
	for name, doc := range docs {
		t.Run(name, func(t *testing.T) {
			repo := driftedRepo(t, true)
			res, err := application.NewCaptureService(repo, application.NewAuditService(repo)).Capture(doc, application.CaptureOptions{Actor: "agent"})
			if err != nil || !res.Applied {
				t.Fatalf("capture %+v (%v)", res, err)
			}
			lock, err := repo.LoadSpecLock()
			if err != nil {
				t.Fatal(err)
			}
			if got := lock.Features[0].Title; got != "Agreed" {
				t.Fatalf("the lock now holds the hand edit: %q", got)
			}
		})
	}
}

func TestACaptureWithoutDriftStillMovesTheLock(t *testing.T) {
	repo := driftedRepo(t, false)
	doc := application.CaptureDoc{Features: []application.CaptureFeature{{ID: "new", Title: str("New")}}}
	if _, err := application.NewCaptureService(repo, application.NewAuditService(repo)).Capture(doc, application.CaptureOptions{Actor: "agent"}); err != nil {
		t.Fatal(err)
	}
	lock, err := repo.LoadSpecLock()
	if err != nil || len(lock.Features) != 2 {
		t.Fatalf("lock %+v (%v)", lock, err)
	}
}

func TestACaptureWithAnUnreadableLockIsRefused(t *testing.T) {
	repo := driftedRepo(t, false)
	path := filepath.Join(repo.Root(), ".roady", "spec.lock.json")
	if err := os.WriteFile(path, []byte("<<<<<<<"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "b", Title: str("B")}}}
	_, err := application.NewCaptureService(repo, application.NewAuditService(repo)).Capture(doc, application.CaptureOptions{Actor: "agent"})
	if err == nil || !strings.Contains(err.Error(), "roady spec lock") {
		t.Fatalf("err = %v", err)
	}
	if plan, err := repo.LoadPlan(); err != nil || len(plan.Tasks) != 1 {
		t.Fatalf("something was written: %+v (%v)", plan, err)
	}
}

func TestALabelDoesNotTakeAMissingLock(t *testing.T) {
	repo := driftedRepo(t, true)
	path := filepath.Join(repo.Root(), ".roady", "spec.lock.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	doc := application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "a", AddLabels: &[]string{"bug"}}}}
	if _, err := application.NewCaptureService(repo, application.NewAuditService(repo)).Capture(doc, application.CaptureOptions{Actor: "agent"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a label made the edited spec the agreed one: %v", err)
	}
}

func TestSplitNeverWritesIntoAnExistingTask(t *testing.T) {
	repo := labelledRepo(t)
	split := func() (application.CaptureDoc, []string, error) {
		return application.SplitTaskDoc(repo.Plan, "task-a", []string{"First", "Second"}, false)
	}
	doc, _, err := split()
	if err != nil {
		t.Fatal(err)
	}
	if res := capture(t, repo, doc); !res.Applied {
		t.Fatalf("split: %+v", res)
	}
	if _, _, err := split(); err == nil || !strings.Contains(err.Error(), "task-a-first") {
		t.Fatalf("splitting into a part that exists: %v", err)
	}
}
