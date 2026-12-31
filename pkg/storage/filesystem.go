package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"go.klarlabs.de/fortify/retry"
	"gopkg.in/yaml.v3"
)

const RoadyDir = ".roady"
const ProjectsDir = "projects"
const SpecFile = "spec.yaml"
const SpecLockFile = "spec.lock.json"
const PlanFile = "plan.json"

// IntentLockFile is locked (as intent.lock) while a use case rewrites the
// spec, plan and spec lock together. It exists only while held.
const IntentLockFile = "intent"
const PolicyFile = "policy.yaml"
const StateFile = "state.json"
const EventsFile = "events.jsonl"

type FilesystemRepository struct {
	root        string
	adoptionDir string // used to read a separate plan during adoption
	retryConfig retry.Config

	// For the private tasks of a project (private_store.go): where they are,
	// and the repository they belong to.
	privateDir string
	publicRepo *FilesystemRepository

	// Notify takes what a person should be told about a write. Nil prints it
	// to standard error.
	Notify func(message string)
}

// NewFilesystemRepository opens the repository plan at <root>/.roady/.
func NewFilesystemRepository(root string) *FilesystemRepository {
	return &FilesystemRepository{
		root: root,
		retryConfig: retry.Config{
			MaxAttempts:   3,
			InitialDelay:  10 * time.Millisecond,
			BackoffPolicy: retry.BackoffExponential,
		},
	}
}

// Root returns the repository directory.
func (r *FilesystemRepository) Root() string {
	return r.root
}

// ProjectBase is the directory that holds the plan files. The directory
// may be a symlink so the plan can live outside the repository.
func (r *FilesystemRepository) ProjectBase() string {
	if r.IsPrivate() {
		return r.privateDir
	}
	if r.adoptionDir != "" {
		return r.adoptionDir
	}
	return filepath.Join(r.root, RoadyDir)
}

// ResolvePath allows only direct children of the plan directory.
func (r *FilesystemRepository) ResolvePath(filename string) (string, error) {
	if filename == "" {
		return "", fmt.Errorf("filename cannot be empty")
	}

	baseDir := r.ProjectBase()
	fullPath := filepath.Join(baseDir, filename)
	cleanPath := filepath.Clean(fullPath)

	// Ensure the resolved path is a direct child of baseDir.
	if !strings.HasPrefix(cleanPath, baseDir) || filepath.Dir(cleanPath) != baseDir {
		return "", fmt.Errorf("invalid file path: %s", filename)
	}

	return cleanPath, nil
}

func (r *FilesystemRepository) Initialize() error {
	path := r.ProjectBase()
	_, statErr := os.Stat(path)
	fresh := os.IsNotExist(statErr)
	// G301: Use 0700 for directories
	if err := os.MkdirAll(path, 0700); err != nil {
		return fmt.Errorf("failed to create project directory: %w", err)
	}
	// A new project must not inherit the shared state of one that was
	// deleted from this checkout: it would win over the fresh state.
	if fresh {
		if shared := r.sharedStatePath(); shared != "" {
			_ = os.Remove(shared)
		}
	}
	return nil
}

func (r *FilesystemRepository) IsInitialized() bool {
	_, err := os.Stat(r.ProjectBase())
	return err == nil
}

func (r *FilesystemRepository) SaveSpec(s *spec.ProductSpec) error {
	path, err := r.ResolvePath(SpecFile)
	if err != nil {
		return err
	}

	data, err := yaml.Marshal(s)
	if err != nil {
		return fmt.Errorf("failed to marshal spec: %w", err)
	}

	return withFileLock(path, func() error { return r.write(path, data) })
}

func (r *FilesystemRepository) LoadSpec() (*spec.ProductSpec, error) {
	retryer := retry.New[*spec.ProductSpec](r.retryConfig)

	return retryer.Execute(context.Background(), func(ctx context.Context) (*spec.ProductSpec, error) {
		path, err := r.ResolvePath(SpecFile)
		if err != nil {
			return nil, err
		}

		data, err := readOwn(path)
		if err != nil {
			return nil, fmt.Errorf("failed to read spec file: %w", err)
		}

		var s spec.ProductSpec
		if err := yaml.Unmarshal(data, &s); err != nil {
			return nil, fmt.Errorf("failed to unmarshal spec: %w", err)
		}

		return &s, nil
	})
}

func (r *FilesystemRepository) SaveSpecLock(s *spec.ProductSpec) error {
	path, err := r.ResolvePath(SpecLockFile)
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal spec lock: %w", err)
	}

	return withFileLock(path, func() error { return r.write(path, data) })
}

func (r *FilesystemRepository) LoadSpecLock() (*spec.ProductSpec, error) {
	path, err := r.ResolvePath(SpecLockFile)
	if err != nil {
		return nil, err
	}

	data, err := readOwn(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read spec lock file: %w", err)
	}

	var s spec.ProductSpec
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("failed to unmarshal spec lock: %w", err)
	}

	return &s, nil
}
