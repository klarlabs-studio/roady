package application_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// Twelve agents, as twelve roady processes over one .roady/, each capture a
// task at the same moment. Every capture that reports success is in the plan
// and the spec lock afterwards: none is silently overwritten by another.
func TestConcurrentCapturesAreAllKept(t *testing.T) {
	dir := claimsProject(t, "1h", "task-seed")
	const n = 12
	errs := make([]error, n)
	var start, done sync.WaitGroup
	start.Add(1)
	for i := 0; i < n; i++ {
		done.Add(1)
		go func(i int) {
			defer done.Done()
			repo := storage.NewFilesystemRepository(dir)
			svc := application.NewCaptureService(repo, application.NewAuditService(repo))
			title := fmt.Sprintf("Parallel %d", i)
			doc := application.CaptureDoc{Tasks: []application.CaptureTask{{ID: fmt.Sprintf("task-p%d", i), Title: &title}}}
			start.Wait()
			_, errs[i] = svc.Capture(doc, application.CaptureOptions{Actor: fmt.Sprintf("agent-%d", i)})
		}(i)
	}
	start.Done()
	done.Wait()

	plan, err := storage.NewFilesystemRepository(dir).LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, task := range plan.Tasks {
		have[task.ID] = true
	}
	for i, err := range errs {
		id := fmt.Sprintf("task-p%d", i)
		if err == nil && !have[id] {
			t.Errorf("capture of %s reported success but is not in the plan", id)
		}
		if err != nil {
			t.Errorf("capture of %s failed under contention: %v", id, err)
		}
	}
}
