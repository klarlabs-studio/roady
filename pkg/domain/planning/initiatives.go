package planning

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// An initiative collects projects across repositories and says how they are
// going. It is kept in the user's data directory, never in a repository, and it
// holds projects picked by hand, never tasks (docs/adr/0005).

var initiativeID = regexp.MustCompile(`^initiative-[0-9a-f]{8}$`)

func IsInitiativeID(id string) bool { return initiativeID.MatchString(id) }
func NewInitiativeID() string       { return randomID("initiative-") }

type InitiativeStatus string

func ParseInitiativeStatus(value string) (InitiativeStatus, error) {
	status := InitiativeStatus(strings.ToLower(strings.TrimSpace(value)))
	switch status {
	case "proposed", "planned", "active", "completed", "canceled":
		return status, nil
	}
	return "", fmt.Errorf("initiative status must be Proposed, Planned, Active, Completed or Canceled")
}

func (s InitiativeStatus) Word() string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(string(s[:1])) + string(s[1:])
}

// InitiativeProject names one project of one repository, and where this machine
// last found it. Nothing of the project's health or progress is kept: what
// cannot be read is not shown.
type InitiativeProject struct {
	Project string `json:"project"`
	// Remote is the repository, as storage.RemoteKey writes it: without a
	// scheme, a user or a password. "" is a repository without a remote.
	Remote string `json:"remote,omitempty"`
	// Formerly are the remotes it had before. Updates of then name them, and
	// are not rewritten.
	Formerly []string `json:"formerly,omitempty"`
	// Path is the folder it was read from last, Main the main checkout when
	// that was a linked worktree.
	Path     string    `json:"path"`
	Main     string    `json:"main,omitempty"`
	Name     string    `json:"name"`
	Added    time.Time `json:"added"`
	LastRead time.Time `json:"last_read"`
}

// Is reports whether it is this project of this repository.
func (p InitiativeProject) Is(remote, project string) bool {
	return p.Project == project && p.Remote == remote
}

// Follow says that p is the project that was old, whose remotes stay its own.
func (p *InitiativeProject) Follow(old InitiativeProject) {
	p.Formerly = slices.Clone(old.Formerly)
	if old.Remote != p.Remote && !slices.Contains(p.Formerly, old.Remote) {
		p.Formerly = append(p.Formerly, old.Remote)
	}
}

// WasAt reports whether the project has or had this remote.
func (p InitiativeProject) WasAt(remote string) bool {
	return p.Remote == remote || slices.Contains(p.Formerly, remote)
}

// InitiativeUpdate is what somebody said about an initiative. It is never
// changed; a correction is a new one.
type InitiativeUpdate struct {
	Health    Health                   `json:"health"`
	Text      string                   `json:"text"`
	At        time.Time                `json:"at"`
	By        string                   `json:"by"`
	Agent     string                   `json:"agent,omitempty"`
	SessionID string                   `json:"session_id,omitempty"`
	Projects  []InitiativeProjectFacts `json:"projects"`
}

// InitiativeProjectFacts is what roady found in one project's audit log since
// an earlier update. A nil list is unknown, and Unknown says why.
type InitiativeProjectFacts struct {
	Project string `json:"project"`
	Remote  string `json:"remote,omitempty"`
	Name    string `json:"name"`
	// Since and Until are the window; the next one starts at Until. Both are
	// nil for a project that could not be read.
	Since      *time.Time    `json:"since,omitempty"`
	Until      *time.Time    `json:"until,omitempty"`
	Done       []string      `json:"done"`
	Added      []string      `json:"added"`
	Canceled   []string      `json:"canceled"`
	DatesMoved []MovedDate   `json:"dates_moved"`
	Unknown    []FactUnknown `json:"unknown"`
}

// MovedDate is a start or target date of a project or one of its milestones
// that is no longer what it was. An empty value is no date.
type MovedDate struct {
	Milestone string `json:"milestone_id,omitempty"`
	Name      string `json:"milestone_name,omitempty"`
	Field     string `json:"field"`
	From      string `json:"from"`
	To        string `json:"to"`
}

// FactUnknown says why a fact is not known.
type FactUnknown struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

type Initiative struct {
	Name        string              `json:"name"`
	Status      InitiativeStatus    `json:"status"`
	Description string              `json:"description,omitempty"`
	Owner       string              `json:"owner,omitempty"`
	Target      string              `json:"target,omitempty"`
	Added       time.Time           `json:"added"`
	Projects    []InitiativeProject `json:"projects,omitempty"`
	Updates     []InitiativeUpdate  `json:"updates,omitempty"`
}

// Initiatives are all of a user's, by id.
type Initiatives struct {
	Initiatives map[string]Initiative
}

func NewInitiatives() *Initiatives {
	return &Initiatives{Initiatives: map[string]Initiative{}}
}

func (i Initiative) check() error {
	if strings.TrimSpace(i.Name) == "" {
		return fmt.Errorf("initiative name is required")
	}
	if status, err := ParseInitiativeStatus(string(i.Status)); err != nil || status != i.Status {
		return fmt.Errorf("invalid initiative status %q", i.Status)
	}
	if err := checkProjectDate("target", i.Target); err != nil {
		return err
	}
	for _, p := range i.Projects {
		if !IsProjectID(p.Project) {
			return fmt.Errorf("invalid project id %q", p.Project)
		}
	}
	return nil
}

func (c *Initiatives) Check() error {
	for _, id := range slices.Sorted(maps.Keys(c.Initiatives)) {
		if !IsInitiativeID(id) {
			return fmt.Errorf("invalid initiative id %q", id)
		}
		if err := c.Initiatives[id].check(); err != nil {
			return fmt.Errorf("initiative %q: %w", id, err)
		}
	}
	return nil
}
