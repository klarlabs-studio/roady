package storage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// WithLogLock runs fn while no other roady process appends to the audit log.
// An entry is stamped and written under it, so that whoever reads the log under
// it has every entry stamped before.
func (r *FilesystemRepository) WithLogLock(fn func() error) error {
	path, err := r.ResolvePath(EventsFile)
	if err != nil {
		return err
	}
	return withFileLock(path, fn)
}

func (r *FilesystemRepository) RecordEvent(event domain.Event) (err error) {
	path, err := r.ResolvePath(EventsFile)
	if err != nil {
		return err
	}

	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to marshal event: %w", err)
	}

	if !r.IsPrivate() {
		if err := planning.RefusePrivate(filepath.Base(path), data); err != nil {
			return err
		}
	}
	data = append(data, '\n')

	f, err := openOwn(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return fmt.Errorf("failed to open events file: %w", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("failed to close events file: %w", cerr)
		}
	}()

	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("failed to write event: %w", err)
	}

	return nil
}

// LoadEventsRaw returns every line in the log, including duplicates that a
// union merge may have produced. Only integrity verification wants this;
// everything else reads through LoadEvents, which deduplicates so projections
// cannot double-count.
func (r *FilesystemRepository) LoadEventsRaw() ([]domain.Event, error) {
	return r.loadEvents(false, true)
}

func (r *FilesystemRepository) LoadEvents() ([]domain.Event, error) {
	return r.loadEvents(true, false)
}

// LoadEventsStrict reports malformed lines so a read-only report does not
// silently undercount work after a damaged or incomplete write.
func (r *FilesystemRepository) LoadEventsStrict() ([]domain.Event, error) {
	return r.loadEvents(true, true)
}

func (r *FilesystemRepository) loadEvents(dedupe, strict bool) ([]domain.Event, error) {
	path, err := r.ResolvePath(EventsFile)
	if err != nil {
		return nil, err
	}

	data, err := readOwn(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []domain.Event{}, nil
		}
		return nil, fmt.Errorf("failed to read events file: %w", err)
	}

	events, ledgers, err := readAdoptedLog(data, dedupe, strict)
	if err != nil {
		return nil, err
	}
	if dedupe && len(ledgers) > 0 {
		projectAdoptedEvents(events, ledgers)
	}
	return events, nil
}

// ParseEvents decodes an events.jsonl body. It is shared by the working-copy
// loader and by verification against a committed copy of the log, so both
// read the file the same way.
func ParseEvents(data []byte, dedupe bool) []domain.Event {
	events, _ := parseEvents(data, dedupe, false, nil)
	return events
}

func parseEvents(data []byte, dedupe, strict bool, unhashed map[string]string) ([]domain.Event, error) {
	// events.jsonl is append-only and merged with `merge=union` (see
	// .gitattributes), so a merge can reproduce a line that both branches
	// already had. Deduplicating by event ID here keeps projections —
	// velocity, task state, cost — from counting the same event twice.
	// Verification reads through LoadEventsRaw instead, so a duplicate is
	// still reported to a reviewer even though it is harmless to the
	// derived state.
	var events []domain.Event
	seen := map[string]bool{}
	lines := bytes.Split(data, []byte("\n"))
	for i, line := range lines {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e domain.Event
		if err := json.Unmarshal(line, &e); err != nil {
			if strict {
				return nil, fmt.Errorf("unmarshal event on line %d: %w", i+1, err)
			}
			continue
		}
		if dedupe && e.ID != "" {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
		}
		if unhashed != nil && e.ID != "" && e.Hash == "" {
			unhashed[e.ID] = unhashedAdoptionProof(line)
		}
		events = append(events, e)
	}

	return events, nil
}
