package application

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Issue is what roady takes over from an issue in another tracker. Anybody can
// write one, so its fields are data: they become a task's title, text, labels,
// priority and link, and nothing that roady runs or that orders its work.
type Issue struct {
	Number int
	Title  string
	Body   string
	URL    string
	Labels []string
}

// IssueImportOptions controls one import.
type IssueImportOptions struct {
	Actor  string
	DryRun bool
	// Update takes over the title and text of issues that differ from their
	// task. Everything else about a task that is there stays as it is.
	Update bool
	// CreateLabels defines labels the project does not have.
	CreateLabels bool
	// Elsewhere are links of issues that are tasks in the project's other
	// place, public or private, and are not imported twice.
	Elsewhere map[string]bool
	// Note says in words what the import was; recorded with the event.
	Note string
}

// IssueImport reports what an import did.
type IssueImport struct {
	Added []int `json:"added"`
	// Accepted is how many of the added issues had a priority and a type; the
	// others wait in triage.
	Accepted int   `json:"accepted"`
	Updated  []int `json:"updated,omitempty"`
	// Differs are issues whose title or text is not that of their task.
	Differs   []int `json:"differs,omitempty"`
	Present   int   `json:"present"`
	Elsewhere int   `json:"elsewhere,omitempty"`
	// LabelsLeftOut counts the labels that were not taken over.
	LabelsLeftOut map[string]int `json:"labels_left_out,omitempty"`
	Skipped       []SkippedIssue `json:"skipped,omitempty"`
	Result        *CaptureResult `json:"result"`
}

// SkippedIssue is an issue that cannot be a task, and why.
type SkippedIssue struct {
	Number int    `json:"number"`
	Reason string `json:"reason"`
}

// ViaIssueImport is recorded as "via" on the event of an import.
const ViaIssueImport = "issue-import"

// issueTypes are the usual names on GitHub for what roady calls a type.
var issueTypes = map[string]string{"bug": "Bug", "enhancement": "Feature", "documentation": "Maintenance"}

var issuePriorities = map[string]string{"p1": "high", "p2": "medium", "p3": "low"}

// ImportIssues adds issues as tasks. An issue is known by its link: one that is
// a task already stays as it is, so a second import changes nothing. One with
// a priority and a type counts as accepted; every other one waits in triage.
// People outside a project cannot set labels, but an issue template that sets
// both accepts issues by itself.
func (s *CaptureService) ImportIssues(issues []Issue, opts IssueImportOptions) (*IssueImport, error) {
	var out *IssueImport
	result, err := s.captureFrom(func() (CaptureDoc, string, error) {
		plan, err := s.repo.LoadPlan()
		if err != nil {
			return CaptureDoc{}, "", fmt.Errorf("load plan: %w", err)
		}
		im := issueImporter{plan: orEmptyPlan(plan), opts: opts, private: isPrivate(s.repo), taken: map[string]bool{}, seen: map[string]bool{},
			out: &IssueImport{Added: []int{}, LabelsLeftOut: map[string]int{}}}
		for _, t := range im.plan.Tasks {
			im.taken[t.ID] = true
		}
		var doc CaptureDoc
		for _, issue := range issues {
			if ct := im.task(issue); ct != nil {
				doc.Tasks = append(doc.Tasks, *ct)
			}
		}
		out = im.out // of the last try: the plan may have changed before
		return doc, opts.Note, nil
	}, CaptureOptions{Actor: opts.Actor, DryRun: opts.DryRun, Origin: planning.OriginIssue, CreateLabels: opts.CreateLabels, Via: ViaIssueImport})
	if err != nil {
		return nil, err
	}
	out.Result = result
	return out, nil
}

type issueImporter struct {
	plan    *planning.Plan
	opts    IssueImportOptions
	private bool
	taken   map[string]bool // ids
	seen    map[string]bool // links of this import
	out     *IssueImport
}

// task is the capture for one issue, or nil when there is nothing to write.
func (im *issueImporter) task(issue Issue) *CaptureTask {
	title := strings.Join(strings.Fields(PlainText(issue.Title)), " ")
	text := strings.TrimSpace(PlainText(issue.Body))
	if reason := im.refuse(issue, title, text); reason != "" {
		im.out.Skipped = append(im.out.Skipped, SkippedIssue{Number: issue.Number, Reason: reason})
		return nil
	}
	if im.seen[issue.URL] {
		return nil
	}
	im.seen[issue.URL] = true
	if i := slices.IndexFunc(im.plan.Tasks, func(t planning.Task) bool { return t.Source.Doc == issue.URL }); i >= 0 {
		return im.present(im.plan.Tasks[i], issue, title, text)
	}
	if im.opts.Elsewhere[issue.URL] {
		im.out.Elsewhere++
		return nil
	}

	priority, names := im.priority(issue.Labels)
	labels, leftOut := im.plan.LabelsFor(names, issueTypes, im.opts.CreateLabels)
	for _, l := range leftOut {
		im.out.LabelsLeftOut[PlainText(l)]++
	}
	ct := &CaptureTask{ID: im.newID(issue.Number), Title: &title, Description: &text, Source: &planning.TaskSource{Doc: issue.URL}}
	if len(labels) > 0 {
		ct.AddLabels = &labels
	}
	if priority != "" {
		ct.Priority = &priority
		ct.Accept = len(im.plan.TriageNeeds(planning.Task{Labels: labels})) == 0
	}
	if ct.Accept {
		im.out.Accepted++
	}
	im.out.Added = append(im.out.Added, issue.Number)
	return ct
}

// refuse says why an issue cannot be a task. Anybody can open an issue, so one
// that roady would refuse must not stop the others.
func (im *issueImporter) refuse(issue Issue, title, text string) string {
	switch {
	case issue.Number <= 0 || !strings.HasPrefix(issue.URL, "https://") || strings.ContainsFunc(issue.URL, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }):
		return "it has no number or link"
	case title == "":
		return "it has no title"
	case planning.IsStatusTitle(title):
		return "its title is a status, not work"
	case !im.private && planning.RefusePrivateText(title, text, issue.URL) != nil:
		return "it names a private task"
	}
	return ""
}

func (im *issueImporter) present(t planning.Task, issue Issue, title, text string) *CaptureTask {
	// One that only cites the issue is somebody's own words.
	if t.ImportedFrom() == "" || (t.Title == title && t.Description == text) {
		im.out.Present++
		return nil
	}
	if !im.opts.Update {
		im.out.Present++
		im.out.Differs = append(im.out.Differs, issue.Number)
		return nil
	}
	im.out.Updated = append(im.out.Updated, issue.Number)
	return &CaptureTask{ID: t.ID, Title: &title, Description: &text}
}

// priority takes P1, P2 or P3 out of the labels. An issue with two of them has
// none: which one is meant is for a person to say.
func (im *issueImporter) priority(labels []string) (priority string, rest []string) {
	var given []string
	for _, l := range labels {
		if p, ok := issuePriorities[strings.ToLower(strings.TrimSpace(l))]; ok {
			given = append(given, l)
			priority = p
		} else {
			rest = append(rest, l)
		}
	}
	if len(given) > 1 {
		for _, l := range given {
			im.out.LabelsLeftOut[l]++
		}
		return "", rest
	}
	return priority, rest
}

func (im *issueImporter) newID(number int) string {
	base := fmt.Sprintf("task-gh-%d", number)
	id := base
	for n := 2; im.private || im.taken[id]; n++ {
		if im.private { // its id must not say which issue it is
			if id = planning.NewPrivateID(); !im.taken[id] {
				break
			}
			continue
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
	im.taken[id] = true
	return id
}

// PlainText drops what a reader of the issue would not see but a terminal or
// an agent would: control characters and invisible formatting. Line breaks and
// tabs stay, and so do the joiners that emoji and some scripts need.
func PlainText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n', r == '\t', r == '\u200c', r == '\u200d':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, s)
}
