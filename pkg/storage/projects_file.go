package storage

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

const ProjectsFile = "projects.json"
const projectsFormat = 1

type projectsFile struct {
	Format     int                            `json:"format"`
	Projects   map[string]planning.Project    `json:"projects"`
	Milestones map[string]planning.Milestone  `json:"milestones"`
	Tasks      map[string]planning.Assignment `json:"tasks"`
}

func parseProjects(data []byte) (*planning.ProjectCatalog, error) {
	c := planning.NewProjectCatalog()
	if data == nil {
		return c, nil
	}
	var file projectsFile
	if err := decodeArtifact(ProjectsFile, data, &file, func() error {
		if file.Format != projectsFormat {
			return fmt.Errorf("%s has format %d; this roady reads format %d", ProjectsFile, file.Format, projectsFormat)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	maps.Copy(c.Projects, file.Projects)
	maps.Copy(c.Milestones, file.Milestones)
	maps.Copy(c.Tasks, file.Tasks)
	// Decode before checking, so an id in a JSON escape is refused too.
	decoded, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	if err := planning.RefusePrivate(ProjectsFile, decoded); err != nil {
		return nil, err
	}
	if err := c.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", ProjectsFile, err)
	}
	return c, nil
}

func encodeProjects(c *planning.ProjectCatalog) ([]byte, error) {
	if err := c.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", ProjectsFile, err)
	}
	projects, err := entryLines(c.Projects)
	if err != nil {
		return nil, err
	}
	milestones, err := entryLines(c.Milestones)
	if err != nil {
		return nil, err
	}
	tasks, err := entryLines(c.Tasks)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "{\n  \"format\": %d,\n  \"projects\": {%s},\n  \"milestones\": {%s},\n  \"tasks\": {%s}\n}\n",
		projectsFormat, block(projects), block(milestones), block(tasks)), nil
}

func (r *FilesystemRepository) LoadProjects() (*planning.ProjectCatalog, error) {
	if r.IsPrivate() {
		return nil, fmt.Errorf("private tasks cannot belong to projects")
	}
	data, err := r.readProjectFile(ProjectsFile)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", ProjectsFile, err)
	}
	return parseProjects(data)
}

// SaveProjects replaces the catalog under the caller's intent lock.
func (r *FilesystemRepository) SaveProjects(c *planning.ProjectCatalog) error {
	_, err := r.writeProjects(c, false)
	return err
}

// writeProjects also supplies the undo when a plan write needs both files.
func (r *FilesystemRepository) writeProjects(c *planning.ProjectCatalog, merging bool) (func() error, error) {
	if r.IsPrivate() {
		return nil, fmt.Errorf("private tasks cannot belong to projects")
	}
	path, err := r.ResolvePath(ProjectsFile)
	if err != nil {
		return nil, err
	}
	data, err := encodeProjects(c)
	if err != nil {
		return nil, err
	}
	var undo func() error
	err = withFileLock(path, func() error {
		before, err := readOwn(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if !merging {
			if _, err := parseProjects(before); err != nil {
				return err
			}
		}
		if before == nil && len(c.Projects) == 0 {
			undo = func() error { return nil }
			return nil
		}
		undo, err = replaceIfChanged(path, data, before, r.write)
		return err
	})
	return undo, err
}
