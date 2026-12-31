package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func separatePlan(t *testing.T, dest checkout, title string) checkout {
	t.Helper()
	source := checkout{t, t.TempDir(), dest.user}
	source.roady("init", title, "--non-interactive", "--template", "minimal")
	return source
}

func installSeparatePlan(t *testing.T, dest, source checkout, name string) string {
	t.Helper()
	parent := filepath.Join(dest.dir, ".roady", "projects")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, name)
	if err := os.Rename(filepath.Join(source.dir, ".roady"), dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readAdoptionFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAdoptSeparatePlans(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard review")
	source.add("Inspect tree", "base-one")
	source.roady("task", "start", "base-one")
	source.roady("goal", "add", "Record tree health")
	second := separatePlan(t, c, "Harvest review")
	second.add("Check basket", "basket")
	secondRepo := storage.NewFilesystemRepository(second.dir)
	secondPlan, err := secondRepo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	secondPlan.Tasks[0].DependsOn = []string{"@orchard:base-one"}
	if err := secondRepo.SavePlan(secondPlan); err != nil {
		t.Fatal(err)
	}
	orchard := installSeparatePlan(t, c, source, "orchard")
	installSeparatePlan(t, c, second, "harvest")
	sourceLog := readAdoptionFile(t, filepath.Join(orchard, storage.EventsFile))
	c.commit("Separate plans")

	for _, args := range [][]string{{"status"}, {"project", "list"}} {
		if got := c.roady(args...); !strings.Contains(got, "roady project adopt") {
			t.Errorf("%v omitted the adoption hint:\n%s", args, got)
		}
	}
	before := c.git("status", "--porcelain", "--untracked-files=all")
	if got := c.roady("project", "adopt", "--dry-run", "--json"); !strings.Contains(got, "base-one") || !strings.Contains(got, "orchard") {
		t.Errorf("dry run omitted the old task or plan:\n%s", got)
	}
	if after := c.git("status", "--porcelain", "--untracked-files=all"); before != after || after != "" {
		t.Fatalf("dry run changed the repository: %q", after)
	}
	c.roady("project", "adopt")
	if _, err := os.Stat(orchard); !os.IsNotExist(err) {
		t.Fatalf("old plan still exists: %v", err)
	}
	repo := storage.NewFilesystemRepository(c.dir)
	plan, err := repo.LoadPlan()
	if err != nil || plan == nil {
		t.Fatalf("load adopted plan: %v", err)
	}
	var adopted string
	for _, task := range plan.Tasks {
		if task.Title == "Inspect tree" {
			adopted = task.ID
		}
	}
	if adopted == "" || adopted == "base-one" {
		t.Fatalf("the moved task should have a new id, got %q", adopted)
	}
	for _, task := range plan.Tasks {
		if task.ID == "basket" && (len(task.DependsOn) != 1 || task.DependsOn[0] != adopted) {
			t.Errorf("dependency did not follow moved task: %v", task.DependsOn)
		}
	}
	if got := c.roady("task", "history", adopted); !strings.Contains(got, "Inspect tree") || !strings.Contains(got, "start") {
		t.Errorf("moved task history:\n%s", got)
	}
	if got := c.roady("task", "history", "base-one"); strings.Contains(got, "Inspect tree") {
		t.Errorf("root task includes the moved task's history:\n%s", got)
	}
	if got := c.roady("project", "list"); !strings.Contains(got, "Orchard review") || !strings.Contains(got, "In Progress") || !strings.Contains(got, "Harvest review") {
		t.Errorf("adopted projects:\n%s", got)
	}
	if got := c.roady("goal", "list"); !strings.Contains(got, "Record tree health") {
		t.Errorf("moved goal is missing:\n%s", got)
	}
	// Both state files have the adopted states, the moved one under its new id.
	for what, s := range map[string]stateFile{"the copy": c.copied(), "the shared state": c.shared()} {
		if s.TaskStates[adopted]["status"] != "in_progress" {
			t.Errorf("%s: %v", what, s.TaskStates)
		}
	}
	logPath := filepath.Join(repo.ProjectBase(), storage.EventsFile)
	combined := readAdoptionFile(t, logPath)
	if !bytes.Contains(combined, sourceLog) {
		t.Fatal("the old audit log bytes should be present verbatim")
	}
	c.roady("audit", "verify", "--baseline", "HEAD")
	if got := c.roady("project", "adopt"); !strings.Contains(got, "nothing to do") {
		t.Errorf("second adoption:\n%s", got)
	}
	changed := bytes.Replace(combined, []byte("Inspect tree"), []byte("Ignore tree"), 1)
	if err := os.WriteFile(logPath, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := c.run(builtRoady, "audit", "verify", "--baseline", "HEAD"); err == nil || !strings.Contains(got, "altered") {
		t.Errorf("changed log passed verification: %v\n%s", err, got)
	}
}

func TestAdoptRefusesUncommittedAndMerging(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard")
	old := installSeparatePlan(t, c, source, "orchard")
	if out, err := c.run(builtRoady, "project", "adopt"); err == nil || !strings.Contains(out, "uncommitted") {
		t.Errorf("expected refusal for untracked plans: %v\n%s", err, out)
	}
	c.git("add", ".roady")
	if out, err := c.run(builtRoady, "project", "adopt"); err == nil || !strings.Contains(out, "uncommitted") {
		t.Errorf("expected refusal for staged plans: %v\n%s", err, out)
	}
	c.commit("Keep the separate plan")
	c.git("switch", "-c", "review")
	c.add("Topic task", "topic")
	c.commit("Topic changes")
	c.git("switch", "main")
	c.git("merge", "--no-ff", "--no-commit", "review")
	if out, err := c.run(builtRoady, "project", "adopt"); err == nil || !strings.Contains(out, "merge") {
		t.Errorf("expected refusal during merge: %v\n%s", err, out)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
}

func TestAdoptWithoutRootPlan(t *testing.T) {
	c := checkout{t, t.TempDir(), "ana"}
	c.git("init", "-q")
	source := separatePlan(t, c, "Orchard")
	source.add("Inspect tree", "tree")
	installSeparatePlan(t, c, source, "orchard")
	c.commit("Only a separate plan")
	c.roady("project", "adopt", "orchard")
	if got := c.roady("task", "list"); !strings.Contains(got, "Inspect tree") {
		t.Errorf("root plan has no adopted task:\n%s", got)
	}
	c.roady("audit", "verify")
}

func setAdoptionSpec(t *testing.T, c checkout, approved bool) {
	t.Helper()
	repo := storage.NewFilesystemRepository(c.dir)
	product, err := repo.LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	product.Features = []spec.Feature{{ID: "garden", Title: "Garden", Requirements: []spec.Requirement{
		{ID: "fence", Title: "Inspect fence"},
		{ID: "gate", Title: "Inspect gate", DependsOn: []string{"fence"}},
	}}}
	if err := repo.SaveSpec(product); err != nil {
		t.Fatal(err)
	}
	c.roady("plan", "generate")
	if approved {
		c.roady("plan", "approve")
	}
}

func TestAdoptSpecPolicyAndApproval(t *testing.T) {
	for _, bothApproved := range []bool{false, true} {
		status := planning.ApprovalPending
		if bothApproved {
			status = planning.ApprovalApproved
		}
		t.Run(string(status), func(t *testing.T) {
			c := newCheckout(t)
			source := separatePlan(t, c, "Orchard")
			setAdoptionSpec(t, c, true)
			setAdoptionSpec(t, source, bothApproved)
			old := installSeparatePlan(t, c, source, "orchard")
			if err := os.WriteFile(filepath.Join(old, storage.PolicyFile), []byte("max_wip: 23\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			repo := storage.NewFilesystemRepository(c.dir)
			rootPolicy := readAdoptionFile(t, filepath.Join(repo.ProjectBase(), storage.PolicyFile))
			c.commit("Separate plan with overlapping requirements")
			out := c.roady("project", "adopt")
			if !strings.Contains(out, "orchard/policy.yaml") || !strings.Contains(strings.ToLower(out), "approval") {
				t.Fatalf("missing policy or approval outcome:\n%s", out)
			}
			if got := readAdoptionFile(t, filepath.Join(repo.ProjectBase(), storage.PolicyFile)); !bytes.Equal(got, rootPolicy) {
				t.Fatal("root policy changed")
			}
			product, err := repo.LoadSpec()
			if err != nil {
				t.Fatal(err)
			}
			gate, feature, ok := product.FindRequirement("gate-orchard")
			if !ok || feature != "garden-orchard" || len(gate.DependsOn) != 1 || gate.DependsOn[0] != "fence-orchard" {
				t.Fatalf("moved requirement and dependency: %v, %v", gate, feature)
			}
			plan, err := repo.LoadPlan()
			if err != nil || plan.ApprovalStatus != status {
				t.Fatalf("want %s approval: %v, %v", status, plan, err)
			}
		})
	}
}

func TestAdoptRejectsLegacySelectorsBeforeOpeningRepository(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, args := range [][]string{{"-P", "orchard"}, {"--project=orchard"}, nil} {
		cmd := exec.Command(builtRoady, append([]string{"-C", missing, "status"}, args...)...)
		if args == nil {
			cmd.Env = append(os.Environ(), "ROADY_PROJECT=")
		}
		if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("roady project adopt")) {
			t.Errorf("%v should point to adoption: %v\n%s", args, err, out)
		}
	}
}

func TestAdoptCarriesAuthoritativeSharedState(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard")
	source.add("Inspect tree", "tree")
	mirror := readAdoptionFile(t, filepath.Join(source.dir, storage.RoadyDir, storage.StateFile))
	source.roady("task", "start", "tree")
	state := readAdoptionFile(t, filepath.Join(source.dir, storage.RoadyDir, storage.StateFile))
	old := installSeparatePlan(t, c, source, "orchard")
	if err := os.WriteFile(filepath.Join(old, storage.StateFile), mirror, 0o600); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(c.dir, ".git", storage.SharedStateDir, storage.RoadyDir, storage.ProjectsDir, "orchard", storage.StateFile)
	if err := os.MkdirAll(filepath.Dir(shared), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, state, 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("Separate plan with shared execution state")
	c.roady("project", "adopt", "--dry-run")
	if !bytes.Equal(state, readAdoptionFile(t, shared)) {
		t.Fatal("dry run changed the separate plan's shared state")
	}
	c.roady("project", "adopt")

	plan := storage.NewFilesystemRepository(c.dir)
	merged, err := plan.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	if result := merged.TaskStates["tree"]; result.Status != "in_progress" || result.Lease == nil || result.StartedAt == nil {
		t.Errorf("shared state lost status, claim or start date: %+v", result)
	}
	if _, err := os.Stat(shared); !os.IsNotExist(err) {
		t.Errorf("old shared state still exists: %v", err)
	}
}

func TestSeparatePlanDoesNotChangeNormalCommands(t *testing.T) {
	c := newCheckout(t)
	if err := os.MkdirAll(filepath.Join(c.dir, ".roady", "projects", "orchard"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"doctor"}, {"git", "resolve"}, {"hook", "session-start"}, {"task", "list"}} {
		if out := c.roady(args...); strings.Contains(out, "roady project adopt") {
			t.Errorf("%v unexpectedly mentioned adoption:\n%s", args, out)
		}
	}
}

func TestAdoptPlanOfAnOlderRelease(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard review")
	source.add("Inspect tree", "base-one")
	dir := installSeparatePlan(t, c, source, "orchard")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(c.dir, ".gitignore"), []byte(".roady/projects/*/events.jsonl\nrates.yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	write("usage.json", "{}")
	write("notes.md", "keep me")
	c.commit("A plan of an older release")
	if out := c.refused("project", "adopt"); !strings.Contains(out, "notes.md") {
		t.Errorf("want the unknown file named:\n%s", out)
	}
	c.git("rm", "-q", ".roady/projects/orchard/notes.md")
	c.commit("Move the notes")
	write("rates.yaml", "a: 1")
	if out := c.refused("project", "adopt"); !strings.Contains(out, "rates.yaml") {
		t.Errorf("want the file git does not have named:\n%s", out)
	}
	if err := os.Remove(filepath.Join(dir, "rates.yaml")); err != nil {
		t.Fatal(err)
	}
	log := readAdoptionFile(t, filepath.Join(dir, storage.EventsFile))
	if out := c.roady("project", "adopt"); !strings.Contains(out, "usage.json") {
		t.Errorf("want the retired file named:\n%s", out)
	}
	if got := readAdoptionFile(t, filepath.Join(c.dir, ".roady", storage.EventsFile)); !bytes.Contains(got, log) {
		t.Error("the log git ignored is not in the repository's log")
	}
	c.roady("audit", "verify")
}

func TestAPlanNamedLikeAProjectIDIsNotOpened(t *testing.T) {
	c := newCheckout(t)
	installSeparatePlan(t, c, separatePlan(t, c, "Orchard review"), "project-abcdef01")
	c.commit("Separate plan")
	for _, args := range [][]string{
		{"add", "Inspect tree", "--project", "project-abcdef01"},
		{"task", "list", "--project", "project-abcdef01"},
		{"status", "--figures", "--json", "--project", "project-abcdef01"},
		{"project", "show", "project-abcdef01"},
	} {
		if out := c.refused(args...); !strings.Contains(out, "roady project adopt") {
			t.Errorf("%v: want the way to move it:\n%s", args, out)
		}
	}
}

func TestAdoptKeepsAGapInTheLogOnlyWhenAsked(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard review")
	source.add("Inspect tree", "base-one")
	path := filepath.Join(installSeparatePlan(t, c, source, "orchard"), storage.EventsFile)
	_, rest, _ := bytes.Cut(readAdoptionFile(t, path), []byte("\n"))
	if err := os.WriteFile(path, rest, 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("A log without its first entry")
	if out := c.refused("project", "adopt"); !strings.Contains(out, "--keep-log-gaps") {
		t.Errorf("want the way to move it:\n%s", out)
	}
	c.roady("project", "adopt", "--keep-log-gaps")
	if out := c.refused("audit", "verify"); !strings.Contains(out, "missing parent") {
		t.Errorf("the gap is not reported any more:\n%s", out)
	}
}

func TestAdoptNeverMovesAnAlteredLog(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard review")
	source.add("Inspect tree", "base-one")
	path := filepath.Join(installSeparatePlan(t, c, source, "orchard"), storage.EventsFile)
	altered := bytes.Replace(readAdoptionFile(t, path), []byte("base-one"), []byte("base-two"), 1)
	if err := os.WriteFile(path, altered, 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("An altered log")
	if out := c.refused("project", "adopt", "--keep-log-gaps"); !strings.Contains(out, "altered") || strings.Contains(out, "To move it") {
		t.Errorf("want a refusal without a way round it:\n%s", out)
	}
}

func (c checkout) refused(args ...string) string {
	c.t.Helper()
	out, err := c.run(builtRoady, args...)
	if err == nil {
		c.t.Fatalf("roady %v was not refused:\n%s", args, out)
	}
	return out
}

func TestAdoptKeepsUnhashedEntriesDetectable(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard")
	source.add("Inspect tree", "base-one")
	dir := installSeparatePlan(t, c, source, "orchard")
	path := filepath.Join(dir, storage.EventsFile)
	line := []byte("{\"id\":\"old-inspection\",\"aggregate_type\":\"task\",\"action\":\"task.started\",\"metadata\":{\"task_id\":\"base-one\",\"description\":\"Look at the gate\"}}\n")
	if err := os.WriteFile(path, append(readAdoptionFile(t, path), line...), 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("A log with an unhashed entry")
	if out := c.refused("project", "adopt"); !strings.Contains(out, "--keep-log-gaps") {
		t.Errorf("expected the option to keep the unhashed entry:\n%s", out)
	}
	c.roady("project", "adopt", "--keep-log-gaps")
	if out := c.refused("audit", "verify"); !strings.Contains(out, "no hash") {
		t.Errorf("expected an unhashed finding:\n%s", out)
	}
	log := filepath.Join(c.dir, storage.RoadyDir, storage.EventsFile)
	data := readAdoptionFile(t, log)
	if !bytes.Contains(data, line) {
		t.Fatal("original unhashed entry changed")
	}
	changed := bytes.Replace(data, []byte(`"aggregate_type":"task"`), []byte(`"aggregate_type":"plan"`), 1)
	if err := os.WriteFile(log, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := c.refused("audit", "verify"); !strings.Contains(out, "old-inspection") || !strings.Contains(out, "altered") {
		t.Errorf("expected the edited entry to be identified:\n%s", out)
	}
}

func TestAdoptRefusesUnresolvedLocalTaskDependencies(t *testing.T) {
	for _, where := range []string{"separate plan", "root plan"} {
		t.Run(where, func(t *testing.T) {
			c := newCheckout(t)
			source := separatePlan(t, c, "Orchard")
			source.add("Inspect basket", "basket")
			dest, id, dependency := source, "basket", "base-one"
			if where == "root plan" {
				dest, id, dependency = c, "base-one", "basket"
			}
			repo := storage.NewFilesystemRepository(dest.dir)
			plan, err := repo.LoadPlan()
			if err != nil {
				t.Fatal(err)
			}
			for i := range plan.Tasks {
				if plan.Tasks[i].ID == id {
					plan.Tasks[i].DependsOn = []string{dependency}
				}
			}
			if err := repo.SavePlan(plan); err != nil {
				t.Fatal(err)
			}
			installSeparatePlan(t, c, source, "orchard")
			c.commit("A task with an unresolved local dependency")
			out := c.refused("project", "adopt", "--dry-run")
			if !strings.Contains(out, id) || !strings.Contains(out, dependency) || !strings.Contains(out, "local") {
				t.Errorf("expected both ids and the local dependency problem:\n%s", out)
			}
		})
	}
}

func TestAdoptScopesDecisionsAndReportsRepositoryConstraints(t *testing.T) {
	c := newCheckout(t)
	root := storage.NewFilesystemRepository(c.dir)
	rootSpec, err := root.LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	rootSpec.Decisions = []spec.Decision{{ID: "gates", Title: "Gates", Choice: "Close them"}}
	if err := root.SaveSpec(rootSpec); err != nil {
		t.Fatal(err)
	}
	if err := root.SaveSpecLock(rootSpec); err != nil {
		t.Fatal(err)
	}
	source := separatePlan(t, c, "Orchard")
	source.roady("goal", "add", "Record tree health")
	repo := storage.NewFilesystemRepository(source.dir)
	product, err := repo.LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	product.Features[0].ID = "trees"
	product.Decisions = []spec.Decision{{ID: "tree-layout", Title: "Tree layout", Choice: "Two rows"}}
	product.Constraints = []spec.Constraint{{ID: "daylight", Description: "Work in daylight"}}
	if err := repo.SaveSpec(product); err != nil {
		t.Fatal(err)
	}
	installSeparatePlan(t, c, source, "orchard")
	c.commit("A plan with an unlinked decision and constraint")
	out := c.roady("project", "adopt", "--dry-run")
	if !strings.Contains(out, "daylight") || !strings.Contains(out, "whole repository") {
		t.Errorf("expected the constraint's changed scope in the preview:\n%s", out)
	}
	c.roady("project", "adopt")
	merged, err := storage.NewFilesystemRepository(c.dir).LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := root.LoadSpecLock()
	if err != nil {
		t.Fatal(err)
	}
	for _, product := range []*spec.ProductSpec{merged, baseline} {
		i := product.DecisionIndex("gates")
		if i < 0 {
			t.Fatal("the root decision is missing")
		}
		d := product.Decisions[i]
		if len(d.Features)+len(d.Goals)+len(d.Requirements) != 0 {
			t.Errorf("the root decision should stay unlinked: %+v", d)
		}
	}
	for _, decision := range merged.Decisions {
		if decision.ID != "tree-layout" {
			continue
		}
		if len(decision.Features) != 1 || decision.Features[0] != "trees" || len(decision.Goals) != 1 || decision.Goals[0] != product.Goals[0].ID {
			t.Errorf("decision scope did not follow its plan: %+v", decision)
		}
		return
	}
	t.Fatal("the adopted decision is missing")
}

func TestAdoptRefusesAmbiguousFeatureAndRequirementTask(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard")
	source.add("Inspect shed", "task-shed")
	for _, fixture := range []struct {
		checkout
		features []spec.Feature
	}{
		{c, []spec.Feature{{ID: "shed", Title: "Shed", Requirements: []spec.Requirement{{ID: "roof", Title: "Check roof"}}}}},
		{source, []spec.Feature{{ID: "shed", Title: "Shed"}, {ID: "trees", Title: "Trees", Requirements: []spec.Requirement{{ID: "shed", Title: "Tool storage"}}}}},
	} {
		repo := storage.NewFilesystemRepository(fixture.dir)
		product, err := repo.LoadSpec()
		if err != nil {
			t.Fatal(err)
		}
		product.Features = fixture.features
		if err := repo.SaveSpec(product); err != nil {
			t.Fatal(err)
		}
	}
	installSeparatePlan(t, c, source, "orchard")
	c.commit("A feature and requirement that share an id")
	if out := c.refused("project", "adopt", "--dry-run"); !strings.Contains(out, "shed") || !strings.Contains(out, "feature and requirement") {
		t.Errorf("expected the ambiguous id to be named:\n%s", out)
	}
}

func TestSeparatePlanHintIgnoresLinkedDirectory(t *testing.T) {
	c := newCheckout(t)
	project := c.addProjectID("Garden", "--status", "planned")
	target := t.TempDir()
	if err := os.Mkdir(filepath.Join(target, "orchard"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.dir, storage.RoadyDir, storage.ProjectsDir)
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	c.commit("A link at the old plans location")
	for _, args := range [][]string{{"status"}, {"project", "list"}} {
		if out := c.roady(args...); strings.Contains(out, "roady project adopt") {
			t.Errorf("%v followed the link:\n%s", args, out)
		}
	}
	if out := c.roady("project", "show", project); !strings.Contains(out, "Garden") {
		t.Errorf("the root project was not shown:\n%s", out)
	}
	if out := c.refused("project", "adopt"); !strings.Contains(out, "is not an ordinary directory") {
		t.Errorf("expected a refusal for the link:\n%s", out)
	}
}

func TestAdoptRefusesSpecDependencyThatWouldBindAcrossPlans(t *testing.T) {
	for _, where := range []string{"current spec", "baseline", "unbound baseline"} {
		t.Run(where, func(t *testing.T) {
			c := newCheckout(t)
			source := separatePlan(t, c, "Orchard")
			repo := storage.NewFilesystemRepository(source.dir)
			product, err := repo.LoadSpec()
			if err != nil {
				t.Fatal(err)
			}
			dependency := "core-foundation"
			if where == "unbound baseline" {
				dependency = "unlisted-task"
			}
			product.Features = []spec.Feature{{ID: "gate", Title: "Gate", Requirements: []spec.Requirement{
				{ID: "inspect-gate", Title: "Inspect gate", DependsOn: []string{dependency}},
			}}}
			save := repo.SaveSpec
			if where != "current spec" {
				save = repo.SaveSpecLock
			}
			if err := save(product); err != nil {
				t.Fatal(err)
			}
			installSeparatePlan(t, c, source, "orchard")
			c.commit("A spec dependency without a local target")
			if where == "unbound baseline" {
				c.roady("project", "adopt", "--dry-run")
				return
			}
			out := c.refused("project", "adopt", "--dry-run")
			if !strings.Contains(out, "inspect-gate") || !strings.Contains(out, dependency) || !strings.Contains(out, "local") {
				t.Errorf("expected both ids and the local dependency problem:\n%s", out)
			}
		})
	}
}

func TestCapturePreservesStoredSeparatePlanDependency(t *testing.T) {
	c := newCheckout(t)
	repo := storage.NewFilesystemRepository(c.dir)
	plan, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	for i := range plan.Tasks {
		if plan.Tasks[i].ID == "base-one" {
			plan.Tasks[i].DependsOn = []string{"@orchard:check-gate"}
		}
	}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	out := c.roady("task", "ready", "--json")
	if strings.Contains(out, "base-one") || !strings.Contains(out, "base-two") {
		t.Errorf("the old dependency should still block just its task:\n%s", out)
	}
	c.add("Check basket", "basket")
	c.roady("edit", "base-one", "--title", "Check soil")
	c.roady("edit", "base-one", "--depends-on", "@orchard:check-gate,base-two")
	for _, id := range []string{"base-one", "base-two"} {
		out := c.refused("edit", id, "--depends-on", "@orchard:check-trees")
		if !strings.Contains(out, "roady project adopt") {
			t.Errorf("expected a refusal with adoption guidance for %s:\n%s", id, out)
		}
	}
	plan, err = repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range plan.Tasks {
		if task.ID == "base-one" && strings.Join(task.DependsOn, ",") != "@orchard:check-gate,base-two" {
			t.Errorf("the stored dependency changed: %v", task.DependsOn)
		}
	}
	c.roady("edit", "base-one", "--depends-on", "base-two")
}

func TestAdoptRejectsUnknownNames(t *testing.T) {
	c := newCheckout(t)
	if out := c.roady("project", "adopt"); !strings.Contains(out, "nothing to do") {
		t.Errorf("expected an empty adoption:\n%s", out)
	}
	check := func(args ...string) {
		t.Helper()
		out := c.refused(append([]string{"project", "adopt"}, args...)...)
		if !strings.Contains(out, "missing") || !strings.Contains(out, "separate plan") {
			t.Errorf("expected the missing plan to be named:\n%s", out)
		}
	}
	check("missing")
	dir := installSeparatePlan(t, c, separatePlan(t, c, "Orchard"), "orchard")
	c.commit("Separate plan")
	check("orchard", "missing")
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	c.roady("project", "adopt", "orchard")
	check("missing")
}

func TestAdoptScopedFeatureDependency(t *testing.T) {
	c := newCheckout(t)
	source := separatePlan(t, c, "Orchard")
	source.roady("plan", "generate")
	target := separatePlan(t, c, "Harvest")
	target.add("Check basket", "basket")
	repo := storage.NewFilesystemRepository(target.dir)
	plan, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	ref := "@orchard:core-foundation"
	plan.Tasks[0].DependsOn = []string{ref}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	product, err := repo.LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	product.Features = []spec.Feature{{ID: "harvest", Title: "Harvest", Requirements: []spec.Requirement{
		{ID: "inspect-basket", Title: "Inspect basket", DependsOn: []string{ref}},
	}}}
	if err := repo.SaveSpec(product); err != nil {
		t.Fatal(err)
	}
	target.roady("plan", "generate")
	installSeparatePlan(t, c, source, "orchard")
	installSeparatePlan(t, c, target, "harvest")
	c.commit("A task and a requirement depend on another plan's feature")
	c.roady("project", "adopt")
	repo = storage.NewFilesystemRepository(c.dir)
	plan, err = repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"basket", "task-inspect-basket"} {
		index := slices.IndexFunc(plan.Tasks, func(task planning.Task) bool { return task.ID == id })
		if index < 0 {
			t.Fatalf("missing adopted task %s", id)
		}
		if deps := plan.Tasks[index].DependsOn; !slices.Equal(deps, []string{"task-core-foundation-orchard"}) {
			t.Errorf("%s dependency did not follow the feature: %v", id, deps)
		}
	}
	product, err = repo.LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	requirement, _, found := product.FindRequirement("inspect-basket")
	if !found || strings.Join(requirement.DependsOn, ",") != "core-foundation-orchard" {
		t.Fatalf("requirement dependency did not follow the feature: %+v", requirement)
	}
}

func TestCaptureTakesATaskWhoseOwnIDHasAColon(t *testing.T) {
	c := newCheckout(t)
	c.capture(`{"tasks":[{"id":"ops:review","title":"Look at the logs"}]}`)
	c.capture(`{"tasks":[{"id":"next-step","title":"Write it down","depends_on":["ops:review"]}]}`)
}

func (c checkout) capture(doc string) {
	c.t.Helper()
	path := filepath.Join(c.t.TempDir(), "capture.json")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		c.t.Fatal(err)
	}
	c.roady("capture", "--file", path)
}
