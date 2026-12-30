package storage

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/google/uuid"
)

const adoptionEvent = "plan.adopted"

// AdoptedLedger ties the original entries to their new task identities. The
// proofs are original hashes or fingerprints of entries without a hash.
type AdoptedLedger struct {
	Source       string            `json:"source"`
	Tasks        map[string]string `json:"tasks"`
	Requirements map[string]string `json:"requirements,omitempty"`
	Entries      map[string]string `json:"entries"`
	Unhashed     map[string]string `json:"unhashed,omitempty"`
}

// AppendAdoptedLog keeps the original event bytes and links them to a new
// adoption entry. The existing verifier accepts multiple roots.
func AppendAdoptedLog(log, old []byte, ledger AdoptedLedger, actor string) ([]byte, error) {
	unhashed := map[string]string{}
	events, err := parseEvents(old, false, true, unhashed)
	if err != nil {
		return nil, err
	}
	ledger.Entries = make(map[string]string, len(events))
	ledger.Unhashed = unhashed
	for _, event := range events {
		if event.ID == "" {
			return nil, fmt.Errorf("source log has an event without an id")
		}
		ledger.Entries[event.ID] = event.Hash
	}
	meta, err := domain.StoredMetadata(map[string]any{"adoption": ledger})
	if err != nil {
		return nil, err
	}
	root, err := parseEvents(log, false, true, nil)
	if err != nil {
		return nil, err
	}
	event := domain.Event{
		ID: uuid.NewString(), Timestamp: time.Now(), Action: adoptionEvent,
		Actor: actor, HashAlgo: domain.HashAlgoCurrent, Metadata: meta,
	}
	if len(root) > 0 {
		event.PrevHash = root[len(root)-1].Hash
	}
	event.Hash = event.CalculateHash()
	line, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	log = appendLog(log, old)
	return appendLog(log, line), nil
}

func unhashedAdoptionProof(line []byte) string {
	return fmt.Sprintf("unhashed-v1:%x", sha256.Sum256(line))
}

func appendLog(log, data []byte) []byte {
	if len(log) > 0 && log[len(log)-1] != '\n' {
		log = append(log, '\n')
	}
	log = append(log, data...)
	if len(log) > 0 && log[len(log)-1] != '\n' {
		log = append(log, '\n')
	}
	return log
}

// adoptionLedgers reads the authenticated mappings independently of the order
// of the lines. A git union merge can interleave them.
func adoptionLedgers(events []domain.Event, unhashed map[string]string) ([]AdoptedLedger, error) {
	present := make(map[string]string, len(events))
	for _, e := range events {
		present[e.ID] = e.Hash
	}
	var ledgers []AdoptedLedger
	claimed := map[string]bool{}
	for _, event := range events {
		if event.Action != adoptionEvent {
			continue
		}
		ledger, err := adoptionLedger(event)
		if err != nil {
			return nil, err
		}
		for id, hash := range ledger.Entries {
			got, exists := present[id]
			if !exists || got != hash || (hash == "" && (unhashed[id] == "" || ledger.Unhashed[id] != unhashed[id])) {
				return nil, fmt.Errorf("event %s from %q is missing or altered", id, ledger.Source)
			}
			if claimed[id] {
				return nil, fmt.Errorf("event %s belongs to more than one adopted log", id)
			}
			claimed[id] = true
		}
		ledgers = append(ledgers, ledger)
	}
	return ledgers, nil
}

func adoptionLedger(event domain.Event) (AdoptedLedger, error) {
	var ledger AdoptedLedger
	if event.HashAlgo != domain.HashAlgoCurrent || event.CalculateHash() != event.Hash {
		return ledger, fmt.Errorf("adoption entry %s was altered", event.ID)
	}
	meta, err := json.Marshal(event.Metadata["adoption"])
	if err != nil {
		return ledger, err
	}
	if err := json.Unmarshal(meta, &ledger); err != nil {
		return ledger, fmt.Errorf("read adoption entry %s: %w", event.ID, err)
	}
	if ledger.Source == "" || ledger.Entries == nil {
		return ledger, fmt.Errorf("adoption entry %s has no source or entries", event.ID)
	}
	return ledger, nil
}

func projectAdoptedEvents(events []domain.Event, ledgers []AdoptedLedger) {
	byEvent := map[string]map[string]string{}
	for _, ledger := range ledgers {
		for id := range ledger.Entries {
			byEvent[id] = ledger.Tasks
		}
	}
	for i := range events {
		event := &events[i]
		ids := byEvent[event.ID]
		if len(ids) == 0 {
			continue
		}
		if next := ids[event.AggregateID]; next != "" {
			event.AggregateID = next
		}
		if id, _ := event.Metadata["task_id"].(string); ids[id] != "" {
			event.Metadata["task_id"] = ids[id]
		}
		changes, _ := event.Metadata["changes"].([]any)
		for _, change := range changes {
			fields, _ := change.(map[string]any)
			item, _ := fields["item"].(string)
			if id, ok := strings.CutPrefix(item, "task:"); ok && ids[id] != "" {
				fields["item"] = "task:" + ids[id]
			}
		}
	}
}

// ReadAdoptedLog reads the unprojected entries and verifies their ledger.
func ReadAdoptedLog(data []byte) ([]domain.Event, []AdoptedLedger, error) {
	return readAdoptedLog(data, false, true)
}

func readAdoptedLog(data []byte, dedupe, strict bool) ([]domain.Event, []AdoptedLedger, error) {
	unhashed := map[string]string{}
	events, err := parseEvents(data, dedupe, strict, unhashed)
	if err != nil {
		return nil, nil, err
	}
	ledgers, err := adoptionLedgers(events, unhashed)
	if err != nil {
		return nil, nil, err
	}
	return events, ledgers, nil
}
