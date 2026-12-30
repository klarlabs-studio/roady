package application

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

type AdoptedProject struct {
	Source       string                 `json:"source"`
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Status       planning.ProjectStatus `json:"status"`
	Tasks        map[string]string      `json:"tasks"`
	Features     map[string]string      `json:"features"`
	Requirements map[string]string      `json:"requirements"`
	Goals        map[string]string      `json:"goals"`
	Decisions    map[string]string      `json:"decisions"`
	Constraints  map[string]string      `json:"constraints"`
}

type AdoptionResult struct {
	DryRun   bool             `json:"dry_run"`
	Created  bool             `json:"created_root_plan"`
	Projects []AdoptedProject `json:"projects"`
	Approval string           `json:"approval,omitempty"`
	Warnings []string         `json:"warnings,omitempty"`
}

// AdoptionOptions say which plans to move and how. No name means all of them.
type AdoptionOptions struct {
	Names       []string
	DryRun      bool
	KeepLogGaps bool // keep existing gaps and unhashed entries visible to audit verify
	Actor       string
}

// AdoptProjects plans the whole migration before handing its result to storage.
func AdoptProjects(ctx context.Context, repo *storage.FilesystemRepository, opt AdoptionOptions) (*AdoptionResult, error) {
	input, err := repo.ReadAdoption(ctx, opt.Names)
	if err != nil {
		return nil, err
	}
	report := &AdoptionResult{DryRun: opt.DryRun, Projects: []AdoptedProject{}}
	if len(input.Sources) == 0 {
		return report, nil
	}
	work, err := newProjectAdoption(repo.Root(), input, report, opt.KeepLogGaps)
	if err != nil {
		return nil, err
	}
	if err := work.merge(input, opt.Actor); err != nil {
		return nil, err
	}
	if err := input.Save(ctx, work.root, opt.DryRun); err != nil {
		return nil, err
	}
	return report, nil
}

type projectAdoption struct {
	root               storage.AdoptionPlan
	report             *AdoptionResult
	mappings           map[string]storage.AdoptedLedger
	ids                adoptionIDs
	requirementTargets map[string]bool
	featureTargets     map[string]map[string]string // fallback features in plans moving in this run
	approved           bool
	keepGaps           bool
	gaps               map[string]bool // events whose gap was there before
}

func newProjectAdoption(root string, input *storage.Adoption, report *AdoptionResult, keepGaps bool) (*projectAdoption, error) {
	base := input.Root
	hadPlan := base.Plan != nil
	if base.State.TaskStates == nil {
		base.State.TaskStates = map[string]planning.TaskResult{}
	}
	report.Created = !hadPlan
	if base.Spec == nil {
		title := filepath.Base(root)
		id := shortSlug(title)
		if id == "" {
			id = "repository"
		}
		base.Spec = &spec.ProductSpec{ID: id, Title: title, Version: "0.1.0"}
	}
	if base.Plan == nil {
		now := time.Now()
		base.Plan = &planning.Plan{ID: "plan-" + base.Spec.ID, SpecID: base.Spec.ID, CreatedAt: now, UpdatedAt: now}
	}
	adoption := &projectAdoption{
		root: base, report: report, mappings: map[string]storage.AdoptedLedger{}, ids: newAdoptionIDs(),
		keepGaps: keepGaps, gaps: map[string]bool{},
		approved: !hadPlan || hasAdoptionApproval(base),
	}
	if err := adoption.readRootIDs(); err != nil {
		return nil, err
	}
	if adoption.root.Lock == nil {
		locked := *base.Spec
		adoption.root.Lock = &locked
	}
	return adoption, nil
}

func (a *projectAdoption) readRootIDs() error {
	events, ledgers, err := a.readLog("the root plan", a.root.Log)
	if err != nil {
		return fmt.Errorf("root plan audit log: %w", err)
	}
	for _, ledger := range ledgers {
		a.mappings[ledger.Source] = ledger
	}
	ids, err := collectAdoptionIDs(a.root, events)
	if err != nil {
		return fmt.Errorf("root plan: %w", err)
	}
	for _, ledger := range ledgers {
		for _, id := range ledger.Tasks {
			ids.tasks[id] = true
		}
		for _, id := range ledger.Requirements {
			ids.requirements[id] = true
		}
	}
	for id := range ids.derivedFeatures {
		ids.tasks["task-"+id] = true
	}
	for id := range ids.derivedRequirements {
		ids.tasks["task-"+id] = true
	}
	a.ids = ids
	a.mappings[""] = storage.AdoptedLedger{Tasks: identityMap(ids.tasks), Requirements: identityMap(ids.requirements)}
	return nil
}

func (a *projectAdoption) merge(input *storage.Adoption, actor string) error {
	a.requirementTargets = map[string]bool{}
	a.featureTargets = map[string]map[string]string{}
	a.addRequirementTargets(a.root, AdoptedProject{})
	names := slices.Sorted(maps.Keys(input.Sources))
	for _, name := range names {
		source := input.Sources[name]
		if err := a.mapSource(name, source); err != nil {
			return fmt.Errorf("separate plan %q: %w", name, err)
		}
	}
	if err := a.rewriteRootDependencies(); err != nil {
		return err
	}
	for _, project := range a.report.Projects {
		if err := a.mergeSource(project, input.Sources[project.Source], actor); err != nil {
			return fmt.Errorf("separate plan %q: %w", project.Source, err)
		}
	}
	return a.checkResult()
}

func (a *projectAdoption) mapSource(name string, source storage.AdoptionPlan) error {
	if _, adopted := a.mappings[name]; adopted {
		return fmt.Errorf("a plan with this folder name was already adopted")
	}
	events, _, err := a.readLog(name, source.Log)
	if err != nil {
		return fmt.Errorf("audit log: %w", err)
	}
	ids, err := collectAdoptionIDs(source, events)
	if err != nil {
		return err
	}
	id := planning.NewProjectID()
	for {
		if _, exists := a.root.Catalog.Projects[id]; !exists {
			break
		}
		id = planning.NewProjectID()
	}
	project := AdoptedProject{Source: name, ID: id, Name: source.Spec.Title, Status: adoptionStatus(source)}
	a.root.Catalog.Projects[id] = planning.Project{Name: project.Name, Status: project.Status, Description: source.Spec.Description}
	if err := a.assignIDs(ids, &project); err != nil {
		return err
	}
	a.addRequirementTargets(source, project)
	features := map[string]string{}
	for _, feature := range source.Spec.Features {
		if len(feature.Requirements) == 0 {
			features[feature.ID] = project.Features[feature.ID]
		}
	}
	a.featureTargets[name] = features
	a.mappings[name] = storage.AdoptedLedger{Source: name, Tasks: project.Tasks, Requirements: project.Requirements}
	a.report.Projects = append(a.report.Projects, project)
	return nil
}

func hasAdoptionApproval(plan storage.AdoptionPlan) bool {
	return plan.Plan != nil && plan.Plan.ApprovalStatus == planning.ApprovalApproved &&
		plan.Lock != nil && plan.Spec != nil && specsMatch(plan.Lock, plan.Spec)
}

func adoptionStatus(source storage.AdoptionPlan) planning.ProjectStatus {
	board := planning.NewBoard(source.Plan, source.State)
	allDone, started := true, false
	for _, task := range source.Plan.Tasks {
		status := board.Status(task)
		allDone = allDone && status.Closed()
		result := source.State.TaskStates[task.ID]
		started = started || status == planning.BoardDone || status == planning.BoardInProgress ||
			status == planning.BoardInReview || (status != planning.BoardCanceled && result.StartedAt != nil)
	}
	switch {
	case allDone:
		return "completed"
	case started:
		return "in_progress"
	default:
		return "planned"
	}
}

func (a *projectAdoption) mergeSource(project AdoptedProject, source storage.AdoptionPlan, actor string) error {
	a.approved = a.approved && hasAdoptionApproval(source)
	if !reflect.DeepEqual(source.Policy, a.root.Policy) {
		a.report.Warnings = append(a.report.Warnings, fmt.Sprintf("Policy in %s/policy.yaml differs from the root policy. The root policy applies.", project.Source))
	}
	if len(source.Retired) > 0 {
		a.report.Warnings = append(a.report.Warnings, fmt.Sprintf("Not used by roady any more in %s: %s. Git keeps the committed copy.", project.Source, strings.Join(source.Retired, ", ")))
	}
	if source.Lock == nil {
		a.report.Warnings = append(a.report.Warnings, fmt.Sprintf("No spec lock in %s. The current spec supplies its baseline.", project.Source))
		source.Lock = source.Spec
	}
	current, err := a.translateSpec(source.Spec, source.Plan, project, false)
	if err != nil {
		return err
	}
	baseline, err := a.translateSpec(source.Lock, source.Plan, project, true)
	if err != nil {
		return err
	}
	if err := a.mergeTasks(project, source, current); err != nil {
		return err
	}
	appendSpec(a.root.Spec, current)
	appendSpec(a.root.Lock, baseline)
	if a.root.Log, err = storage.AppendAdoptedLog(a.root.Log, source.Log, a.mappings[project.Source], actor); err != nil {
		return err
	}
	return nil
}

func (a *projectAdoption) checkResult() error {
	if err := errors.Join(a.root.Spec.Validate()...); err != nil {
		return fmt.Errorf("combined spec: %w", err)
	}
	if err := a.root.Plan.CheckMerged(); err != nil {
		return fmt.Errorf("combined plan: %w", err)
	}
	if err := a.root.Catalog.Check(); err != nil {
		return fmt.Errorf("combined projects: %w", err)
	}
	events, _, err := storage.ReadAdoptedLog(a.root.Log)
	if err == nil {
		err = verifyAdoptionLog(domain.VerifyChainDetailed(chainEntries(events)), a.gaps)
	}
	if err != nil {
		return fmt.Errorf("combined audit log: %w", err)
	}
	a.root.Plan.ApprovalStatus = planning.ApprovalPending
	a.report.Approval = "Approval is pending. Every input plan needs a current approval for approval to carry over."
	if a.approved {
		a.root.Plan.ApprovalStatus = planning.ApprovalApproved
		a.report.Approval = "Approval carried over from every input plan."
	}
	a.root.Plan.Version++
	a.root.State.Version++
	a.root.State.ProjectID = a.root.Spec.ID
	return nil
}

// readLog checks a plan's log before the move. The caller may keep known gaps.
func (a *projectAdoption) readLog(name string, data []byte) ([]domain.Event, []storage.AdoptedLedger, error) {
	events, ledgers, err := storage.ReadAdoptedLog(data)
	if err != nil {
		return nil, nil, err
	}
	violations := domain.VerifyChainDetailed(chainEntries(events))
	before := map[string]bool{}
	if a.keepGaps {
		for _, v := range violations {
			if v.ID != "" && isAdoptionLogGap(v.Kind) {
				before[v.ID], a.gaps[v.ID] = true, true
				a.report.Warnings = append(a.report.Warnings, fmt.Sprintf("Kept in the log of %s, and still reported by roady audit verify: %s", name, v.Message))
			}
		}
	}
	return events, ledgers, verifyAdoptionLog(violations, before)
}

func verifyAdoptionLog(violations []domain.ChainViolation, known map[string]bool) error {
	var problems []string
	onlyGaps := true
	for _, v := range violations {
		gap := v.ID != "" && isAdoptionLogGap(v.Kind)
		if gap && known[v.ID] {
			continue
		}
		onlyGaps = onlyGaps && gap
		problems = append(problems, v.Message)
	}
	if len(problems) == 0 {
		return nil
	}
	hint := ""
	if onlyGaps {
		hint = "\nTo move it as it is, use --keep-log-gaps. roady audit verify goes on reporting this."
	}
	return fmt.Errorf("%s%s", strings.Join(problems, "\n"), hint)
}

func isAdoptionLogGap(kind domain.ViolationKind) bool {
	return kind == domain.KindMissingParent || kind == domain.KindLegacyUnverifiable || kind == domain.KindUnhashed
}
