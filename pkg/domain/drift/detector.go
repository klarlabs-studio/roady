package drift

import (
	"fmt"
	"sort"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/policy"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// DriftDetector is a domain service that detects various types of drift
// between spec, plan, code, and policy.
type DriftDetector struct{}

// NewDriftDetector creates a new DriftDetector instance.
func NewDriftDetector() *DriftDetector {
	return &DriftDetector{}
}

// DetectIntentDrift reports how the current spec differs from the locked
// snapshot the plan was made from: one finding per changed spec, feature or
// requirement, naming it and the fields that moved. A change the v1 spec hash
// could not see (a title, priority or dependency edited by hand) says so, so
// a project upgrading to the v2 hash knows why it appears now.
func (d *DriftDetector) DetectIntentDrift(current, locked *spec.ProductSpec) []Issue {
	if locked == nil || current.Hash() == locked.Hash() {
		return nil
	}
	newlyVisible := spec.HashV1(current) == spec.HashV1(locked)
	changes := spec.Diff(locked, current)
	if len(changes) == 0 {
		// Hash and Diff cover the same fields; this is a safety net.
		changes = []spec.IntentChange{{Kind: "spec", ID: current.ID, Title: current.Title, Op: spec.ChangeModified}}
	}
	issues := make([]Issue, 0, len(changes))
	for _, c := range changes {
		msg := describeIntentChange(c)
		if newlyVisible {
			msg += " This edit was not detected before spec hash v2; it was made outside roady."
		}
		issues = append(issues, Issue{
			ID:          fmt.Sprintf("intent-drift-%s-%s", c.Kind, c.ID),
			Type:        DriftTypeSpec,
			Category:    CategoryMismatch,
			Severity:    SeverityMedium,
			ComponentID: c.ID,
			Message:     msg,
			Hint:        "If the change is intended, run `roady drift accept` to adopt it (recorded in the audit log); otherwise restore spec.yaml. Change intent through `roady capture --reason` to keep it recorded.",
		})
	}
	return issues
}

func describeIntentChange(c spec.IntentChange) string {
	what := fmt.Sprintf("%s '%s'", strings.ToUpper(c.Kind[:1])+c.Kind[1:], c.ID)
	if c.Kind == "requirement" && c.Feature != "" {
		what += fmt.Sprintf(" (feature %s)", c.Feature)
	}
	with := ""
	if len(c.Requirements) > 0 {
		with = " with requirements " + strings.Join(c.Requirements, ", ")
	}
	switch c.Op {
	case spec.ChangeAdded:
		return what + " was added to the spec" + with + " since the plan was last updated."
	case spec.ChangeRemoved:
		return what + " was removed from the spec" + with + " since the plan was last updated."
	}
	parts := make([]string, 0, len(c.Fields))
	for _, f := range c.Fields {
		parts = append(parts, fmt.Sprintf("%s %q → %q", f.Name, f.From, f.To))
	}
	if len(parts) == 0 {
		return what + " changed since the plan was last updated."
	}
	return what + " changed since the plan was last updated: " + strings.Join(parts, "; ") + "."
}

// DetectPlanDrift checks for mismatches between the spec and plan.
// Returns issues for missing tasks (requirements without tasks) and orphan tasks
// (tasks without corresponding features/requirements).
func (d *DriftDetector) DetectPlanDrift(s *spec.ProductSpec, plan *planning.Plan) []Issue {
	issues := make([]Issue, 0)

	specRequirementIDs := make(map[string]bool)
	specFeatureIDs := make(map[string]bool)

	// Detect missing tasks for requirements
	for _, f := range s.Features {
		specFeatureIDs[f.ID] = true
		for _, r := range f.Requirements {
			specRequirementIDs[r.ID] = true
			if plan == nil || plan.TaskMadeFrom(planning.FromRequirement+r.ID) < 0 {
				issues = append(issues, Issue{
					ID:          fmt.Sprintf("missing-task-%s", r.ID),
					Type:        DriftTypePlan,
					Category:    CategoryMissing,
					Severity:    SeverityHigh,
					ComponentID: r.ID,
					Message:     fmt.Sprintf("Requirement '%s' (Feature: %s) is missing from Plan.", r.Title, f.Title),
					Hint:        "Run 'roady plan generate' to update your plan.",
				})
			}
		}
	}

	// Two branches that each made the tasks of the spec give one requirement two.
	issues = append(issues, twiceMade(s, plan)...)

	// Detect orphan tasks
	if plan != nil {
		aliases := spec.NewFeatureAliases(s.Features)
		var titleLinked []string
		for _, t := range plan.Tasks {
			// A task with no feature stands on its own, as most do. Triage
			// decided about it, not the spec, so there is nothing to report.
			fromSpec := specRequirementIDs[t.RequirementID()]
			if t.FeatureID == "" && !fromSpec {
				continue
			}
			// A feature named by its title rather than its id is a link to
			// repair, not a feature the spec lost: reporting it as an orphan
			// sent finished work to history under features that exist.
			if !fromSpec && !specFeatureIDs[t.FeatureID] {
				if _, ok := aliases.Resolve(t.FeatureID); ok {
					titleLinked = append(titleLinked, t.ID)
					continue
				}
			}
			// A task is an orphan only if it doesn't match a Requirement AND doesn't match a Feature
			if !fromSpec && !specFeatureIDs[t.FeatureID] {
				issues = append(issues, Issue{
					ID:          fmt.Sprintf("orphan-task-%s", t.ID),
					Type:        DriftTypePlan,
					Category:    CategoryOrphan,
					Severity:    SeverityMedium,
					ComponentID: t.ID,
					Message:     fmt.Sprintf("Task %s exists in Plan but corresponds to no active Feature or Requirement in Spec.", planning.Ref(t.ID, t.TitleRef())),
					Hint:        "Run 'roady plan prune' to remove orphan tasks or update your Spec to include this intent.",
				})
			}
		}
		if len(titleLinked) > 0 {
			issues = append(issues, titleLinkIssue(titleLinked))
		}
	}

	return issues
}

// titleLinkIssue reports tasks whose feature_id holds a feature's title or a
// slug of it: older plan writes stored what an agent sent, and later writes
// repair it, but a stored plan stays as it was until `roady doctor --fix`.
func titleLinkIssue(ids []string) Issue {
	sample := ids
	if len(sample) > 5 {
		sample = sample[:5]
	}
	named := strings.Join(sample, ", ")
	if more := len(ids) - len(sample); more > 0 {
		named += fmt.Sprintf(", … %d more", more)
	}
	return Issue{
		ID:       "title-linked-tasks",
		Type:     DriftTypePlan,
		Category: CategoryLink,
		Severity: SeverityMedium,
		Message:  fmt.Sprintf("%d tasks name their feature by its title instead of its id, so nothing traces them to the spec: %s", len(ids), named),
		Hint:     "Run `roady doctor --fix` to point them at the feature ids. It changes no intent and keeps the plan's approval.",
	}
}

// DetectCodeDrift checks for mismatches between the plan/state and actual code.
// Returns issues for missing files, empty files, and uncommitted changes.
func (d *DriftDetector) DetectCodeDrift(plan *planning.Plan, state *planning.ExecutionState, inspector CodeInspector) []Issue {
	issues := make([]Issue, 0)

	if plan == nil || state == nil {
		return issues
	}

	for _, task := range plan.Tasks {
		result := state.TaskStates[task.ID]
		if result.Path == "" {
			continue
		}

		exists, _ := inspector.FileExists(result.Path)

		if result.Status == planning.StatusDone {
			if !exists {
				issues = append(issues, Issue{
					ID:          fmt.Sprintf("missing-code-%s", task.ID),
					Type:        DriftTypeCode,
					Category:    CategoryImplementation,
					Severity:    SeverityCritical,
					ComponentID: task.ID,
					Message:     fmt.Sprintf("Task %s is DONE but path '%s' is missing.", planning.Ref(task.ID, task.TitleRef()), result.Path),
					Hint:        "Restore the missing file or mark the task as incomplete using 'roady task reopen'.",
				})
			} else {
				// Check if empty
				notEmpty, _ := inspector.FileNotEmpty(result.Path)
				if !notEmpty {
					issues = append(issues, Issue{
						ID:          fmt.Sprintf("empty-code-%s", task.ID),
						Type:        DriftTypeCode,
						Category:    CategoryImplementation,
						Severity:    SeverityHigh,
						ComponentID: task.ID,
						Message:     fmt.Sprintf("Task %s is DONE but file '%s' is empty.", planning.Ref(task.ID, task.TitleRef()), result.Path),
						Hint:        "Ensure the task implementation is committed to the file.",
					})
				}

				// Check Git Status
				gitStatus, _ := inspector.GitStatus(result.Path)
				if gitStatus == "modified" || gitStatus == "untracked" {
					issues = append(issues, Issue{
						ID:          fmt.Sprintf("uncommitted-code-%s", task.ID),
						Type:        DriftTypeCode,
						Category:    CategoryImplementation,
						Severity:    SeverityMedium,
						ComponentID: task.ID,
						Message:     fmt.Sprintf("Task %s is DONE but file '%s' is %s (not committed).", planning.Ref(task.ID, task.TitleRef()), result.Path, gitStatus),
						Hint:        "Commit your changes to verify the task completion.",
					})
				}
			}
		}
	}

	return issues
}

// DetectPolicyDrift converts policy violations to drift issues.
func (d *DriftDetector) DetectPolicyDrift(violations []policy.Violation) []Issue {
	issues := make([]Issue, 0, len(violations))

	for _, v := range violations {
		severity := SeverityHigh
		if v.Level == "warning" {
			severity = SeverityMedium
		}

		issues = append(issues, Issue{
			ID:       fmt.Sprintf("policy-%s", v.RuleID),
			Type:     DriftTypePolicy,
			Category: CategoryViolation,
			Severity: severity,
			Message:  v.Message,
			Hint:     "Adjust your execution state or update policy.yaml to resolve this violation.",
		})
	}

	return issues
}

// SettleFinishedOrphans turns orphan issues for finished tasks into history.
// A task done or verified under a feature the spec has since renamed or
// dropped is a record of work that happened, not intent to reconcile:
// pruning it would throw that record away. It stays reported, at info, so
// it can still be linked to the feature that replaced its old one.
func (d *DriftDetector) SettleFinishedOrphans(issues []Issue, state *planning.ExecutionState) []Issue {
	if state == nil {
		return issues
	}
	for i, is := range issues {
		if is.Category != CategoryOrphan || is.Type != DriftTypePlan {
			continue
		}
		st := state.GetTaskStatus(is.ComponentID)
		if !st.IsComplete() {
			continue
		}
		issues[i].Severity = SeverityInfo
		issues[i].Message = fmt.Sprintf("Task %s is %s under a feature the spec no longer has; kept as history.", is.ComponentID, st)
		issues[i].Hint = fmt.Sprintf("Nothing to do. `roady plan prune` keeps it; to trace it, `roady move %s --feature <feature>`.", is.ComponentID)
	}
	return issues
}

// DetectStaleVerification reports verified tasks whose requirement changed
// after they were verified. Verification proves one revision of the intent;
// when the requirement moves on, "verified" no longer says the work meets it.
// Tasks verified before revisions were recorded are not reported: there is
// nothing to compare.
func (d *DriftDetector) DetectStaleVerification(s *spec.ProductSpec, plan *planning.Plan, state *planning.ExecutionState) []Issue {
	if s == nil || plan == nil || state == nil {
		return nil
	}
	requirement := make(map[string]string, len(plan.Tasks))
	for _, t := range plan.Tasks {
		requirement[t.ID] = t.RequirementID()
	}
	ids := make([]string, 0, len(state.TaskStates))
	for id := range state.TaskStates {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var issues []Issue
	for _, id := range ids {
		r := state.TaskStates[id]
		if r.Status != planning.StatusVerified || r.VerifiedIntent == "" {
			continue
		}
		req, feature, ok := s.FindRequirement(requirement[id])
		if !ok || req.IntentHash() == r.VerifiedIntent {
			continue
		}
		issues = append(issues, Issue{
			ID:          "stale-verification-" + id,
			Type:        DriftTypePlan,
			Category:    CategoryStaleVerification,
			Severity:    SeverityHigh,
			ComponentID: id,
			Message: fmt.Sprintf("%s is verified, but against an earlier revision of requirement '%s' (feature %s): the requirement changed after the verification. Its verified status no longer says the work meets the current intent.",
				id, req.ID, feature),
			Hint: fmt.Sprintf("Reopen it (`roady task reopen %s`), make the work meet the new requirement, then complete and verify it again.", id),
		})
	}
	return issues
}

// twiceMade reports requirements with more than one task made from them.
func twiceMade(s *spec.ProductSpec, plan *planning.Plan) []Issue {
	if plan == nil {
		return nil
	}
	var issues []Issue
	for _, f := range s.Features {
		for _, r := range f.Requirements {
			var ids []string
			for _, t := range plan.Tasks {
				if t.MadeFrom == planning.FromRequirement+r.ID && (t.Triage == nil || t.Triage.Status != planning.TriageCanceled) {
					ids = append(ids, t.ID)
				}
			}
			if len(ids) < 2 {
				continue
			}
			issues = append(issues, Issue{
				ID:          "task-twice-" + r.ID,
				Type:        DriftTypePlan,
				Category:    CategoryOrphan,
				Severity:    SeverityMedium,
				ComponentID: r.ID,
				Message:     fmt.Sprintf("Requirement '%s' has %d tasks made from it: %s", r.Title, len(ids), strings.Join(ids, ", ")),
				Hint:        "Cancel all but one: `roady triage decline <task-id> --reason duplicate`.",
			})
		}
	}
	return issues
}
