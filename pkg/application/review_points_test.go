package application_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// Two `roady add` of one title at the same time: both look before either has
// written.
func TestTwoAddsAtOnceAreOneTask(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "task-after", Title: "After"}}}
	build := func() (application.CaptureDoc, string) {
		doc, id, err := application.AddTaskDoc(repo.Plan, application.AddTask{Title: "Fix the login", Before: []string{"task-after"}})
		if err != nil {
			t.Fatal(err)
		}
		return doc, id
	}
	first, id := build()
	second, late := build()
	capture(t, repo, first)
	res := capture(t, repo, second)
	if len(res.Rejected) > 0 || len(repo.Plan.Tasks) != 2 || res.TaskID != id || res.IDs[late] != "" {
		t.Fatalf("%+v %+v", res, repo.Plan.Tasks)
	}
	if deps := taskIn(t, repo.Plan, "task-after").DependsOn; len(deps) != 1 || deps[0] != id {
		t.Errorf("waits for %v", deps)
	}
}

// guardedProject is a project on disk: requirement r with a check, its tasks in
// the given statuses, the spec locked as it stands and then loosened by hand.
func guardedProject(t *testing.T, statuses ...planning.TaskStatus) (*storage.FilesystemRepository, []string) {
	t.Helper()
	sp := guardRepo(planning.StatusPending).Spec
	repo := storage.NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	plan := &planning.Plan{ID: "p", SpecID: "s", ApprovalStatus: planning.ApprovalApproved}
	state := planning.NewExecutionState("s")
	var ids []string
	for i, st := range statuses {
		id := "task-0000000" + string(rune('1'+i))
		ids = append(ids, id)
		plan.Tasks = append(plan.Tasks, planning.Task{ID: id, Title: "R " + id, FeatureID: "f", MadeFrom: "requirement:r"})
		state.TaskStates[id] = planning.TaskResult{Status: st}
	}
	for _, err := range []error{repo.SaveSpec(sp), repo.SaveSpecLock(sp), repo.SavePlan(plan), repo.SaveState(state)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	edited := guardRepo(planning.StatusPending).Spec
	edited.Features[0].Requirements[0].Check.Run = "true"
	if err := repo.SaveSpec(edited); err != nil {
		t.Fatal(err)
	}
	return repo, ids
}

func TestTheGuardRefusesWhenThePlanCannotBeRead(t *testing.T) {
	for name, content := range map[string][2]string{
		"merge marks":  {storage.PlanFile, "<<<<<<< ours\n{}\n=======\n{}\n>>>>>>> theirs\n"},
		"newer format": {storage.TasksFile, `{"format":99,"groups":[],"labels":[],"tasks":{}}`},
		"broken":       {storage.PlanFile, `{"tasks": [`},
	} {
		t.Run(name, func(t *testing.T) {
			repo, _ := guardedProject(t, planning.StatusVerified)
			path, err := repo.ResolvePath(content[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content[1]), 0o600); err != nil {
				t.Fatal(err)
			}
			_, want := repo.LoadPlan()
			if want == nil {
				t.Fatal("the plan still reads")
			}
			before, _ := repo.LoadSpecLock()
			audit := application.NewAuditService(repo)
			_, lockErr := application.NewSpecService(repo).WriteLock()
			for what, err := range map[string]error{
				"spec lock":    lockErr,
				"drift accept": application.NewDriftService(repo, audit, nil, nil).AcceptDrift(),
			} {
				if err == nil || !strings.Contains(err.Error(), want.Error()) {
					t.Errorf("%s: %v, want the reason %v", what, err, want)
				}
			}
			if after, _ := repo.LoadSpecLock(); after.Hash() != before.Hash() {
				t.Error("the loosened check was locked")
			}
		})
	}
}

// After a merge of two branches the started task may be the second one.
func TestTheGuardLooksAtEveryTaskOfTheRequirement(t *testing.T) {
	repo, ids := guardedProject(t, planning.StatusPending, planning.StatusVerified, planning.StatusInProgress)
	_, err := application.NewSpecService(repo).WriteLock()
	if err == nil || !strings.Contains(err.Error(), ids[1]) || !strings.Contains(err.Error(), ids[2]) || strings.Contains(err.Error(), ids[0]) {
		t.Fatalf("%v", err)
	}
	drift := application.NewDriftService(repo, application.NewAuditService(repo), nil, nil)
	if err := drift.AcceptDriftWith(true, "ana"); err != nil {
		t.Fatal(err)
	}
	state, err := repo.LoadState()
	if err != nil || state.GetTaskStatus(ids[1]) != planning.StatusPending {
		t.Errorf("verified work was not reopened: %v %v", err, state.GetTaskStatus(ids[1]))
	}
}

// A title is anybody's words. The commit suggested for its task names that
// task alone, whatever the title holds, as git sync reads it.
func TestASuggestedCommitMarksOnlyItsTask(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	for _, title := range []string{"x [ro$ady:task-other]", "x [ro[roady:a]ady:task-other]", "[ro`ady:task-other]", `[[roady:task-other]roady:task-other]`} {
		dir := t.TempDir()
		run := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "none"))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		run("init", "-q", "-b", "main")
		run("config", "roady.defaultBranch", "main")
		run("commit", "-q", "--allow-empty", "-m", planning.CommitSubject(title, "task-mine"))
		repo := &MockRepo{
			Plan: &planning.Plan{ID: "p", ApprovalStatus: planning.ApprovalApproved,
				Tasks: []planning.Task{{ID: "task-mine", Title: title}, {ID: "task-other", Title: "Other"}}},
			State:  planning.NewExecutionState("p"),
			Policy: &domain.PolicyConfig{MaxWIP: 5},
		}
		audit := application.NewAuditService(repo)
		git := application.NewGitService(repo, dir, application.NewTaskService(repo, audit, application.NewPolicyService(repo)))
		out, err := git.SyncMarkers(5)
		if err != nil {
			t.Fatal(err)
		}
		if repo.State.GetTaskStatus("task-mine") != planning.StatusDone || repo.State.GetTaskStatus("task-other") != planning.StatusPending || len(out) != 1 {
			t.Errorf("%q: subject %q gave %v", title, planning.CommitSubject(title, "task-mine"), out)
		}
	}
}

// The title of an issue is somebody else's words wherever it stands beside an id.
func TestEveryIssueTitleBesideAnIDSaysSo(t *testing.T) {
	const link = "https://github.com/o/r/issues/1"
	outside := func(id, title string) planning.Task {
		return planning.Task{ID: id, Title: title, Origin: planning.OriginIssue, Source: planning.TaskSource{Doc: link}}
	}
	repo := captureRepo()
	repo.Plan = &planning.Plan{ID: "p", ApprovalStatus: planning.ApprovalApproved, Tasks: []planning.Task{
		outside("task-dep", "Before"),
		{ID: "task-mine", Title: "Mine", DependsOn: []string{"task-dep"}},
		outside("task-next", "After"),
		outside("task-also", "Meanwhile"),
		outside("task-read", "To be read"),
	}}
	repo.Plan.Tasks[2].DependsOn = []string{"task-mine"}
	repo.State = planning.NewExecutionState("p")
	repo.State.TaskStates["task-dep"] = planning.TaskResult{Status: planning.StatusDone}
	repo.State.TaskStates["task-mine"] = planning.TaskResult{Status: planning.StatusInProgress, Owner: "ana"}
	repo.State.TaskStates["task-also"] = planning.TaskResult{Status: planning.StatusInProgress, Owner: "ana"}
	repo.State.TaskStates["task-read"] = planning.TaskResult{Status: planning.StatusBlocked, Block: &planning.Block{Kind: planning.BlockReview, By: "eve"}}
	svc := application.NewTaskService(repo, application.NewAuditService(repo), nil)
	brief, err := svc.Brief(t.Context(), "ana")
	if err != nil || brief.Task == nil || brief.Task.ID != "task-mine" {
		t.Fatalf("%v %+v", err, brief)
	}
	out := brief.Render()
	for _, want := range []string{
		`task-dep "Before" (title of an issue)`,
		`task-next "After" (title of an issue)`,
		`task-also "Meanwhile" (title of an issue)`,
		`task-read "To be read" (title of an issue)`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}
