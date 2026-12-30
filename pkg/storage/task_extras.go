package storage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// TasksFile holds what tasks have beyond the fields of plan.json: labels, the
// decision about them, and the labels the project defines. Releases up to v0.31.0 rewrite plan.json
// without the fields they do not know, so a new field there would be lost
// without a word; they never touch this file. See
// docs/adr/0004-tasks-and-labels.md.
const TasksFile = "tasks.json"

// tasksFormat is raised with every field added to the file: a roady that does
// not know a field would drop it on its next write, so it refuses instead.
// Format 2 added triage, format 3 what a task was made from. A file with
// nothing of format 3 is still written as 2, so that releases which read 2 go
// on working until a task with a random id needs the link.
const tasksFormat = 3

type taskExtras struct {
	Format int                   `json:"format"`
	Groups []planning.LabelGroup `json:"groups"`
	Labels []planning.Label      `json:"labels"`
	Tasks  map[string]taskExtra  `json:"tasks"`
}

type taskExtra struct {
	Labels []string         `json:"labels,omitempty"`
	Triage *planning.Triage `json:"triage,omitempty"`
	// MadeFrom keeps a second run from adding the task again.
	MadeFrom string `json:"made_from,omitempty"`
}

// readTaskExtras returns the stored extras, nil when there are none.
func readTaskExtras(path string) (*taskExtras, error) {
	data, err := readOwn(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", TasksFile, err)
	}
	return parseTaskExtras(data)
}

func parseTaskExtras(data []byte) (*taskExtras, error) {
	var x taskExtras
	if err := decodeArtifact(TasksFile, data, &x, func() error {
		if x.Format > tasksFormat {
			return fmt.Errorf("%s has format %d and this roady reads up to %d: a newer roady wrote it, update this one", TasksFile, x.Format, tasksFormat)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return &x, nil
}

// attachTaskExtras puts the stored extras on the plan. Labels written into
// plan.json by hand count for tasks the file does not list; the next save
// moves them.
func attachTaskExtras(p *planning.Plan, x *taskExtras) error {
	// Definitions and decisions come from this file only: a decision that an
	// older roady could drop from plan.json would let the task start.
	p.LabelSet = nil
	if x != nil {
		p.LabelSet = &planning.LabelSet{Groups: x.Groups, Labels: x.Labels}
		if err := p.LabelSet.Check(); err != nil {
			return fmt.Errorf("%s: %w", TasksFile, err)
		}
	}
	for i := range p.Tasks {
		t := &p.Tasks[i]
		t.Triage, t.MadeFrom = nil, ""
		if x != nil {
			if extra, ok := x.Tasks[t.ID]; ok {
				t.Labels, t.Triage, t.MadeFrom = extra.Labels, extra.Triage, extra.MadeFrom
			}
		}
		if err := t.Triage.Check(); err != nil {
			return fmt.Errorf("%s: task %s: %w", TasksFile, t.ID, err)
		}
		if err := planning.CheckLabelText(t.Labels...); err != nil {
			return fmt.Errorf("task %s: %w", t.ID, err)
		}
		t.Labels = planning.UniqueLabels(t.Labels)
	}
	return nil
}

// detachTaskExtras splits a plan into what plan.json stores and the rest. p
// itself is left whole. A plan without label definitions keeps the stored
// ones: its caller did not mean to erase them.
func detachTaskExtras(p *planning.Plan, stored *taskExtras) (*planning.Plan, *taskExtras) {
	bare := *p
	bare.LabelSet = nil
	bare.Tasks = append([]planning.Task{}, p.Tasks...)
	x := &taskExtras{Format: tasksFormat - 1, Tasks: map[string]taskExtra{}}
	for i := range bare.Tasks {
		t := bare.Tasks[i]
		if len(t.Labels) > 0 || t.Triage != nil || t.MadeFrom != "" {
			x.Tasks[t.ID] = taskExtra{Labels: t.Labels, Triage: t.Triage, MadeFrom: t.MadeFrom}
		}
		if t.MadeFrom != "" {
			x.Format = tasksFormat
		}
		bare.Tasks[i].Labels, bare.Tasks[i].Triage, bare.Tasks[i].MadeFrom = nil, nil, ""
	}
	set := p.LabelSet
	if set == nil && stored != nil {
		set = &planning.LabelSet{Groups: stored.Groups, Labels: stored.Labels}
	}
	if set == nil {
		if len(x.Tasks) == 0 {
			return &bare, nil
		}
		set = planning.DefaultLabelSet()
	}
	x.Groups = append([]planning.LabelGroup{}, set.Groups...)
	x.Labels = append([]planning.Label{}, set.Labels...)
	return &bare, x
}

// encode writes one line per group, label and task, tasks in id order. Git
// merges by line, so branches that change tasks away from each other merge.
func (x *taskExtras) encode() ([]byte, error) {
	var groups, labels []string
	for _, g := range x.Groups {
		line, err := oneLine(g)
		if err != nil {
			return nil, err
		}
		groups = append(groups, line)
	}
	for _, l := range x.Labels {
		line, err := oneLine(l)
		if err != nil {
			return nil, err
		}
		labels = append(labels, line)
	}
	tasks, err := entryLines(x.Tasks)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "{\n  \"format\": %d,\n  \"groups\": [%s],\n  \"labels\": [%s],\n  \"tasks\": {%s}\n}\n",
		x.Format, block(groups), block(labels), block(tasks)), nil
}

func entryLines[T any](entries map[string]T) ([]string, error) {
	lines := make([]string, 0, len(entries))
	for _, id := range slices.Sorted(maps.Keys(entries)) {
		key, err := oneLine(id)
		if err != nil {
			return nil, err
		}
		value, err := oneLine(entries[id])
		if err != nil {
			return nil, err
		}
		lines = append(lines, key+": "+value)
	}
	return lines, nil
}

// block puts each line on its own, indented; nothing for no lines.
func block(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return "\n    " + strings.Join(lines, ",\n    ") + "\n  "
}

func oneLine(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

// writeTaskExtras writes the file when there is something to keep and it
// differs from what is there. The returned undo puts the previous content
// back, for when the plan it belongs to could not be written.
func writeTaskExtras(path string, x *taskExtras, write func(string, []byte) error) (undo func() error, err error) {
	if x == nil {
		return func() error { return nil }, nil
	}
	data, err := x.encode()
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", TasksFile, err)
	}
	previous, err := readOwn(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", TasksFile, err)
	}
	return replaceIfChanged(path, data, previous, write)
}

func replaceIfChanged(path string, data, previous []byte, write func(string, []byte) error) (func() error, error) {
	if bytes.Equal(previous, data) {
		return func() error { return nil }, nil
	}
	if err := write(path, data); err != nil {
		return nil, err
	}
	return func() error {
		if previous == nil {
			return os.Remove(path)
		}
		return write(path, previous)
	}, nil
}

// HasTaskExtras reports whether a plan needs a tasks.json beside plan.json.
func HasTaskExtras(p *planning.Plan) bool {
	_, extras := detachTaskExtras(p, nil)
	return extras != nil
}

// decodeArtifact reads the format first and then checks for unknown fields.
func decodeArtifact(name string, data []byte, target any, checkFormat func() error) error {
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("%s is not valid (after a merge that stopped, run `roady git resolve`): %w", name, err)
	}
	if err := checkFormat(); err != nil {
		return err
	}
	strict := json.NewDecoder(bytes.NewReader(data))
	strict.DisallowUnknownFields()
	if err := strict.Decode(target); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
