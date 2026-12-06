package agent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

const spoolFileName = "pending_batch.json"

// Spool persists an unacknowledged TrafficBatch on disk for idempotent retry across restarts or network failures.
type Spool struct {
	mu sync.Mutex
	atomicJSONFile[TrafficBatch]
}

// NewSpool creates a Spool storing pending_batch.json inside dir.
func NewSpool(dir string) (*Spool, error) {
	if dir == "" {
		return nil, errors.New("spool dir is required")
	}
	return &Spool{
		atomicJSONFile: newAtomicJSONFile[TrafficBatch](dir, spoolFileName, "spool"),
	}, nil
}

// NewBatchID generates a globally unique, time-ordered batch identifier.
func NewBatchID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%s-%d", time.Now().UTC().Format("20060102T150405Z"), time.Now().UnixNano())
	}
	return fmt.Sprintf("%s-%s", time.Now().UTC().Format("20060102T150405Z"), hex.EncodeToString(buf[:]))
}

// Load reads the pending TrafficBatch from disk.
// Returns (nil, nil) when no pending batch exists.
// If the file is corrupted or invalid, it quarantines the file so future ticks are not blocked and returns an error.
func (s *Spool) Load() (*TrafficBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	batch, found, quarantined, err := s.loadJSON(func(b *TrafficBatch) error {
		if b.BatchID == "" {
			return errors.New("empty batchId")
		}
		return nil
	})
	if err != nil {
		if quarantined {
			return nil, fmt.Errorf("corrupted spool file quarantined: %w", err)
		}
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return &batch, nil
}

// Save atomically persists batch to pending_batch.json.
func (s *Spool) Save(batch *TrafficBatch) error {
	if batch == nil || batch.BatchID == "" {
		return errors.New("cannot spool nil or empty batchId")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveJSON(batch)
}

// Ack removes the pending batch file once Master has acknowledged batchID.
func (s *Spool) Ack(batchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if batchID != "" {
		data, err := os.ReadFile(s.path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("read spool before ack: %w", err)
		}
		var existing TrafficBatch
		if err := json.Unmarshal(data, &existing); err == nil && existing.BatchID != "" && existing.BatchID != batchID {
			return nil
		}
	}

	return s.remove()
}
