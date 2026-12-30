package storage_test

import (
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/events"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// Its fields are not in alphabetical order, as they come back from the log.
type change struct {
	Name  string `json:"name"`
	After string `json:"after"`
}

func TestAStructInTheAuditLogVerifies(t *testing.T) {
	repo := storage.NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	audit := application.NewAuditService(repo)
	if err := audit.Log("test", "ana", map[string]any{"change": change{"a", "b"}, "list": []change{{"c", "d"}}}); err != nil {
		t.Fatal(err)
	}
	if found, err := audit.VerifyIntegrity(); err != nil || len(found) > 0 {
		t.Errorf("audit service: %v %v", found, err)
	}
}

func TestAStructInTheEventStoreVerifies(t *testing.T) {
	store, err := storage.NewFileEventStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Append(&events.BaseEvent{Type: "test", Actor: "ana", Metadata: map[string]any{"change": change{"a", "b"}}}); err != nil {
		t.Fatal(err)
	}
	all, err := store.LoadAll()
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if !all[0].HashMatches() {
		t.Errorf("the entry does not verify: %+v", all[0])
	}
}
