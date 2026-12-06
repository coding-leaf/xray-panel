package agent

import (
	"errors"
	"log/slog"
	"sync"
	"time"

	"panel/internal/domain"
)

const quotaStateFileName = "quota_state.json"

// Traffic counting modes matching Master's domain.TrafficCountMode* constants.
const (
	TrafficCountModeBoth     = domain.TrafficCountModeBoth
	TrafficCountModeOutbound = domain.TrafficCountModeOutbound
	TrafficCountModeMax      = domain.TrafficCountModeMax
)

// LocalQuotaState persists the latest Master quota policy and offline usage accumulator on disk.
type LocalQuotaState struct {
	Policy                QuotaPolicy `json:"policy"`
	LocalPendingUsedBytes int64       `json:"localPendingUsedBytes"`
	LocalCircuitBroken    bool        `json:"localCircuitBroken"`
	UpdatedAt             time.Time   `json:"updatedAt"`
}

// QuotaStore atomically persists LocalQuotaState to spoolDir/quota_state.json
// so the agent can enforce autonomous circuit breaking when Master is unreachable.
type QuotaStore struct {
	mu sync.Mutex
	atomicJSONFile[LocalQuotaState]
	state     LocalQuotaState
	persisted bool
	now       func() time.Time
}

// NewQuotaStore creates a QuotaStore backed by quota_state.json inside dir and loads any existing state.
func NewQuotaStore(dir string) (*QuotaStore, error) {
	if dir == "" {
		return nil, errors.New("spool dir is required")
	}
	s := &QuotaStore{
		atomicJSONFile: newAtomicJSONFile[LocalQuotaState](dir, quotaStateFileName, "quota state"),
		now:            time.Now,
	}
	if err := s.loadLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

// State returns a thread-safe snapshot of the current LocalQuotaState.
func (s *QuotaStore) State() LocalQuotaState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// UpdatePolicy refreshes the Master quota baseline, resets offline pending usage, and persists to disk.
// When the policy, circuit-breaker flag, and zero offline pending usage are unchanged from the persisted
// state, it skips rewriting quota_state.json and avoids unnecessary fsyncs.
func (s *QuotaStore) UpdatePolicy(p QuotaPolicy, masterBroken bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.persisted &&
		quotaPolicyEqual(s.state.Policy, p) &&
		s.state.LocalCircuitBroken == masterBroken &&
		s.state.LocalPendingUsedBytes == 0 {
		return nil
	}

	s.state.Policy = p
	s.state.LocalPendingUsedBytes = 0
	s.state.LocalCircuitBroken = masterBroken
	s.state.UpdatedAt = s.now().UTC()
	return s.saveLocked()
}

func quotaPolicyEqual(a, b QuotaPolicy) bool {
	return a.TrafficLimitBytes == b.TrafficLimitBytes &&
		a.BreakThresholdPct == b.BreakThresholdPct &&
		a.CountMode == b.CountMode &&
		a.Multiplier == b.Multiplier &&
		a.CycleUsedBytes == b.CycleUsedBytes &&
		a.CycleMonth == b.CycleMonth
}

// RecordOfflineUsage accumulates offline traffic delta using the stored policy, persists it,
// and returns the new total cycle+pending bytes and whether the autonomous break threshold is reached.
func (s *QuotaStore) RecordOfflineUsage(up, down int64) (totalUsed int64, shouldBreak bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delta := domain.CalcTrafficByMode(up, down, s.state.Policy.CountMode, s.state.Policy.Multiplier)
	if delta > 0 {
		s.state.LocalPendingUsedBytes += delta
		s.state.UpdatedAt = s.now().UTC()
		if saveErr := s.saveLocked(); saveErr != nil {
			total := s.state.Policy.CycleUsedBytes + s.state.LocalPendingUsedBytes
			return total, s.shouldBreakLocked(), saveErr
		}
	}

	total := s.state.Policy.CycleUsedBytes + s.state.LocalPendingUsedBytes
	return total, s.shouldBreakLocked(), nil
}

// ShouldBreak reports whether the persisted policy + offline usage has reached the hard circuit-breaker threshold.
func (s *QuotaStore) ShouldBreak() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shouldBreakLocked()
}

// MarkBroken records that the agent has autonomously applied the circuit-breaker config.
func (s *QuotaStore) MarkBroken() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state.LocalCircuitBroken {
		return nil
	}
	s.state.LocalCircuitBroken = true
	s.state.UpdatedAt = s.now().UTC()
	return s.saveLocked()
}

// ClearBroken clears the local circuit-broken flag when Master confirms a non-broken state.
func (s *QuotaStore) ClearBroken() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.state.LocalCircuitBroken {
		return nil
	}
	s.state.LocalCircuitBroken = false
	s.state.UpdatedAt = s.now().UTC()
	return s.saveLocked()
}

func (s *QuotaStore) shouldBreakLocked() bool {
	p := s.state.Policy
	pct := p.BreakThresholdPct
	if pct <= 0 {
		pct = domain.DefaultBreakThresholdPct
	}
	totalUsed := p.CycleUsedBytes + s.state.LocalPendingUsedBytes
	return domain.ReachedQuotaThreshold(totalUsed, p.TrafficLimitBytes, pct)
}

func (s *QuotaStore) loadLocked() error {
	st, found, quarantined, err := s.loadJSON(nil)
	if err != nil {
		if quarantined {
			slog.Warn("Quarantined corrupted quota state file", slog.String("path", s.path), slog.String("error", err.Error()))
			return nil
		}
		return err
	}
	if !found {
		return nil
	}
	s.state = st
	s.persisted = true
	return nil
}

func (s *QuotaStore) saveLocked() error {
	if err := s.saveJSON(s.state); err != nil {
		return err
	}
	s.persisted = true
	return nil
}
