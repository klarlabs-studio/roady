package planning

import (
	"fmt"
	"slices"
	"testing"
)

// Tasks that are not proposed keep the order they had, so that generating a
// plan again does not shuffle plan.json.
func TestReconcileKeepsTheOrderOfOtherTasks(t *testing.T) {
	existing := &Plan{ID: "p"}
	var want []string
	for i := range 20 {
		id := fmt.Sprintf("task-%02d", 19-i)
		existing.Tasks = append(existing.Tasks, Task{ID: id, Title: id})
		want = append(want, id)
	}
	for range 5 {
		got, err := NewPlanReconciler().Reconcile(existing, []Task{{ID: "task-spec", Title: "S", FeatureID: "f"}}, ReconcileOptions{SpecID: "s"})
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(got.Tasks))
		for i, task := range got.Tasks {
			ids[i] = task.ID
		}
		if !slices.Equal(ids, append([]string{"task-spec"}, want...)) {
			t.Fatalf("order %v", ids)
		}
	}
}
