package planning

import (
	"strings"
	"testing"
)

func TestProjectCatalogRules(t *testing.T) {
	for _, tt := range []struct {
		name, status, start, target, want string
	}{
		{"Summer", "backlog", "", "", ""},
		{"Summer", "planned", "2028-02-29", "2028-02-29", ""},
		{"Summer", "in_progress", "", "", ""},
		{"Summer", "completed", "", "", ""},
		{"Summer", "canceled", "", "", ""},
		{"Summer", "active", "", "", "status"},
		{"Summer", "", "", "", "status"},
		{" ", "planned", "", "", "name"},
		{"Summer", "planned", "2027-1-01", "", "YYYY-MM-DD"},
		{"Summer", "planned", "", "2027-02-29", "YYYY-MM-DD"},
		{"Summer", "planned", "2027-02-02", "2027-02-01", "before"},
	} {
		c := NewProjectCatalog()
		c.Projects["project-abcdef01"] = Project{Name: tt.name, Status: ProjectStatus(tt.status), Start: tt.start, Target: tt.target}
		if err := c.Check(); (tt.want == "" && err != nil) || (tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want))) {
			t.Errorf("%+v: %v", tt, err)
		}
	}
}

func TestChangeProjectAssignment(t *testing.T) {
	c := NewProjectCatalog()
	summer, autumn, review, empty := "project-abcdef01", "project-abcdef02", "milestone-abcdef01", ""
	c.Projects[summer] = Project{Name: "Summer", Status: "planned"}
	c.Projects[autumn] = Project{Name: "Autumn", Status: "backlog"}
	c.Milestones[review] = Milestone{Project: summer, Name: "Review"}
	for _, tt := range []struct {
		project, milestone *string
		want               Assignment
		refuse             bool
	}{
		{nil, &review, Assignment{Project: summer, Milestone: review}, false},
		{&summer, &review, Assignment{Project: summer, Milestone: review}, false},
		{&autumn, &review, Assignment{Project: summer, Milestone: review}, true},
		{&autumn, nil, Assignment{Project: autumn}, false},
		{nil, &review, Assignment{Project: summer, Milestone: review}, false},
		{&empty, &review, Assignment{Project: summer, Milestone: review}, true},
		{&summer, &review, Assignment{Project: summer, Milestone: review}, false},
		{nil, &empty, Assignment{Project: summer}, false},
		{&empty, nil, Assignment{}, false},
	} {
		err := c.Assign("task-notes", tt.project, tt.milestone)
		if (err != nil) != tt.refuse || c.Tasks["task-notes"] != tt.want {
			t.Errorf("assign got %+v and %v, want %+v and refusal=%v", c.Tasks["task-notes"], err, tt.want, tt.refuse)
		}
	}
	if _, ok := c.Tasks["task-notes"]; ok {
		t.Fatal("clearing the project should remove the assignment")
	}
}

func TestMilestoneCatalogRules(t *testing.T) {
	for _, tt := range []struct {
		key, project, name, target, want string
	}{
		{"milestone-abcdef01", "project-abcdef01", "Review", "2027-04-04", ""},
		{"summer/review", "project-abcdef01", "Review", "", "invalid milestone id"},
		{"milestone-abcdef01", "", "Review", "", "belong to a project"},
		{"milestone-abcdef01", "project-abcdef02", "Review", "", "belong to a project"},
		{"milestone-abcdef01", "project-abcdef01", " ", "", "name"},
		{"milestone-abcdef01", "project-abcdef01", "Review", "2027-04-04T00:00:00Z", "YYYY-MM-DD"},
	} {
		c := NewProjectCatalog()
		c.Projects["project-abcdef01"] = Project{Name: "Summer", Status: "planned"}
		c.Milestones[tt.key] = Milestone{Project: tt.project, Name: tt.name, Target: tt.target}
		if err := c.Check(); (tt.want == "" && err != nil) || (tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want))) {
			t.Errorf("%+v: %v", tt, err)
		}
	}
}
