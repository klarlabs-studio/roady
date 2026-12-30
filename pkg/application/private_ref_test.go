package application_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

const privateRef = "private-0a1b2c3d"

// publicProject is a project on disk with one task, and how to tell that none
// of the words of a private task reached any of its files.
func publicProject(t *testing.T) (*application.CaptureService, *storage.FilesystemRepository, func()) {
	t.Helper()
	root := t.TempDir()
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveSpec(guardRepo(planning.StatusPending).Spec); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(&planning.Plan{ID: "p", SpecID: "s", Tasks: []planning.Task{{ID: "task-here", Title: "Here"}}}); err != nil {
		t.Fatal(err)
	}
	clean := func() {
		t.Helper()
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			for _, word := range []string{"Sealed", "private-0a1b2c3d", "PRIVATE-0A1B2C3D"} {
				if strings.Contains(string(data), word) {
					t.Errorf("%s holds %q", path, word)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return application.NewCaptureService(repo, application.NewAuditService(repo)), repo, clean
}

// A private id the plan does not have is never a name of the caller's: it is
// somebody's private task, and the words that come with it are that task's.
func TestAPrivateIDThatIsNotInThePlanIsRefused(t *testing.T) {
	randomIDs(t)
	sealed := func(id string) application.CaptureTask {
		return application.CaptureTask{ID: id, Title: str("Sealed title"), Description: str("Sealed text")}
	}
	project := "project-0a0a0a0a"
	for name, c := range map[string]struct {
		tasks  []application.CaptureTask
		assign *application.ProjectAssignmentEdit
	}{
		"id":              {tasks: []application.CaptureTask{sealed(privateRef)}},
		"id in capitals":  {tasks: []application.CaptureTask{sealed("PRIVATE-0A1B2C3D")}},
		"id within":       {tasks: []application.CaptureTask{sealed("x-" + privateRef)}},
		"dependency":      {tasks: []application.CaptureTask{{ID: "n", Title: str("Sealed title"), DependsOn: &[]string{privateRef}}}},
		"dependency name": {tasks: []application.CaptureTask{sealed(privateRef), {ID: "n", Title: str("Sealed too"), DependsOn: &[]string{privateRef}}}},
		"assignment": {tasks: []application.CaptureTask{sealed("n")},
			assign: &application.ProjectAssignmentEdit{Task: privateRef, Project: &project}},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _, clean := publicProject(t)
			res, err := svc.Capture(application.CaptureDoc{Tasks: c.tasks}, application.CaptureOptions{Actor: "ana", ProjectAssignment: c.assign})
			if err == nil || !strings.Contains(err.Error(), "private task") {
				t.Errorf("%v %+v", err, res)
			}
			clean()
		})
	}
	for name, add := range map[string]application.AddTask{
		"add --id":    {Title: "Sealed title", ID: privateRef, Description: "Sealed text"},
		"add --after": {Title: "Sealed title", After: []string{privateRef}},
	} {
		t.Run(name, func(t *testing.T) {
			svc, repo, clean := publicProject(t)
			plan, err := repo.LoadPlan()
			if err != nil {
				t.Fatal(err)
			}
			doc, _, err := application.AddTaskDoc(plan, add)
			if err == nil {
				_, err = svc.Capture(doc, application.CaptureOptions{Actor: "ana"})
			}
			if err == nil {
				t.Error("not refused")
			}
			clean()
		})
	}
	t.Run("split", func(t *testing.T) {
		svc, _, clean := publicProject(t)
		for _, args := range [][]string{{privateRef, "Sealed one", "Sealed two"}, {"task-here", "Sealed " + privateRef, "Sealed two"}} {
			if res, _, err := svc.Split(args[0], args[1:], false, application.CaptureOptions{Actor: "ana"}); err == nil {
				t.Errorf("%+v", res)
			}
		}
		clean()
	})
	// What names one in its words was refused before, and still is.
	t.Run("words", func(t *testing.T) {
		svc, _, clean := publicProject(t)
		for _, task := range []application.CaptureTask{
			{ID: "n", Title: str("Sealed " + privateRef)},
			{ID: "task-here", Description: str("Sealed, see " + privateRef)},
		} {
			if res, err := svc.Capture(application.CaptureDoc{Tasks: []application.CaptureTask{task}}, application.CaptureOptions{Actor: "ana"}); err == nil {
				t.Errorf("%+v", res)
			}
		}
		clean()
	})
}

// A requirement waiting for one that has a task is no new task, so a dry run
// that adds none says nothing of new ids.
func TestADryRunWithoutNewTasksSaysNothingOfIDs(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	capture(t, repo, newRequirements())
	res, err := application.NewCaptureService(repo, application.NewAuditService(repo)).Capture(application.CaptureDoc{
		Features: []application.CaptureFeature{{ID: "f2", Requirements: []application.CaptureRequirement{{ID: "one", Title: str("First, reworded")}}}},
	}, application.CaptureOptions{Actor: "ana", DryRun: true})
	if err != nil || !res.Changed() || res.Note != "" {
		t.Errorf("%v %+v", err, res)
	}
}
