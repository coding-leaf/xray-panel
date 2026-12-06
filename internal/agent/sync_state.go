package agent

import (
	"log/slog"
	"sync"
	"time"
)

const syncStateFileName = "sync_state.json"

// SyncState mirrors the last converged Master/Xray sync snapshot on disk so an agent restart
// avoids unnecessary Xray reloads when disk config.json and runtime already match Master.
type SyncState struct {
	ConfigHash      string       `json:"configHash"`
	UsersHash       string       `json:"usersHash"`
	FullConfigHash  string       `json:"fullConfigHash"`
	DesiredUsers    []RemoteUser `json:"desiredUsers,omitempty"`
	HasDesiredUsers bool         `json:"hasDesiredUsers,omitempty"`
	CircuitBroken   bool         `json:"circuitBroken"`
	UpdatedAt       int64        `json:"updatedAt"`
}

// SyncStateStore atomically persists SyncState to spoolDir/sync_state.json (or stays in-memory if dir == "").
type SyncStateStore struct {
	mu sync.Mutex
	atomicJSONFile[SyncState]
	now     func() time.Time
	mem     *SyncState
	hasLast bool
	last    SyncState
}

// NewSyncStateStore creates a SyncStateStore inside dir, or an in-memory store when dir is empty.
func NewSyncStateStore(dir string) (*SyncStateStore, error) {
	return &SyncStateStore{
		atomicJSONFile: newAtomicJSONFile[SyncState](dir, syncStateFileName, "sync state"),
		now:            time.Now,
	}, nil
}

// Load reads SyncState from disk (or memory). Missing or corrupted files return (zero, false, nil)
// so the caller safely falls back to pulling authoritative state from Master.
func (s *SyncStateStore) Load() (SyncState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.path == "" {
		if s.mem == nil {
			return SyncState{}, false, nil
		}
		return cloneSyncState(*s.mem), true, nil
	}

	st, found, quarantined, err := s.loadJSON(nil)
	if err != nil {
		if quarantined {
			slog.Warn("Quarantined corrupted sync state file", slog.String("path", s.path), slog.String("error", err.Error()))
			s.hasLast = false
			s.last = SyncState{}
			return SyncState{}, false, nil
		}
		return SyncState{}, false, err
	}
	if !found {
		return SyncState{}, false, nil
	}
	s.last = cloneSyncState(st)
	s.hasLast = true
	return cloneSyncState(st), true, nil
}

// Save atomically persists st to disk (or memory when dir == ""), skipping disk writes
// when the effective sync state has not changed since the last load or save.
func (s *SyncStateStore) Save(st SyncState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.hasLast && syncStateEqual(s.last, st) {
		if s.path == "" {
			if s.mem != nil {
				return nil
			}
		} else if s.exists() {
			return nil
		}
	}

	st = cloneSyncState(st)
	if st.UpdatedAt == 0 {
		st.UpdatedAt = s.now().Unix()
	}

	if s.path == "" {
		copied := cloneSyncState(st)
		s.mem = &copied
		s.last = cloneSyncState(st)
		s.hasLast = true
		return nil
	}

	if err := s.saveJSON(st); err != nil {
		return err
	}
	s.last = cloneSyncState(st)
	s.hasLast = true
	return nil
}

func syncStateEqual(a, b SyncState) bool {
	if a.ConfigHash != b.ConfigHash ||
		a.UsersHash != b.UsersHash ||
		a.FullConfigHash != b.FullConfigHash ||
		a.HasDesiredUsers != b.HasDesiredUsers ||
		a.CircuitBroken != b.CircuitBroken ||
		len(a.DesiredUsers) != len(b.DesiredUsers) {
		return false
	}
	for i := range a.DesiredUsers {
		if a.DesiredUsers[i] != b.DesiredUsers[i] {
			return false
		}
	}
	return true
}

func cloneSyncState(st SyncState) SyncState {
	if st.DesiredUsers != nil {
		usersCopy := make([]RemoteUser, len(st.DesiredUsers))
		copy(usersCopy, st.DesiredUsers)
		st.DesiredUsers = usersCopy
	}
	return st
}
