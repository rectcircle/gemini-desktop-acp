package pool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/rectcircle/gemini-desktop-acp/internal/lock"
)

// Slot represents one reusable Gemini.app conversation slot in conv_pool.json.
type Slot struct {
	ConvID      string    `json:"conv_id"`
	MountDir    string    `json:"mount_dir,omitempty"`
	Busy        bool      `json:"busy"`
	OwnerPID    int       `json:"owner_pid,omitempty"`
	SessionID   string    `json:"session_id,omitempty"`
	LastUsedAt  time.Time `json:"last_used_at"`
	CreatedAt   time.Time `json:"created_at"`
}

// SessionRecord persists ACP session <-> Gemini.app conversation bindings in acp_sessions.json.
type SessionRecord struct {
	SessionID  string    `json:"session_id"`
	ConvID     string    `json:"conv_id,omitempty"`
	Cwd        string    `json:"cwd"`
	Model      string    `json:"model,omitempty"`
	Mode       string    `json:"mode"` // "task" or "ask"
	TurnCount  int       `json:"turn_count"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type poolFile struct {
	Slots []*Slot `json:"slots"`
}

type sessionFile struct {
	Sessions map[string]*SessionRecord `json:"sessions"`
}

// Store manages both conv_pool.json and acp_sessions.json on disk.
type Store struct {
	mu           sync.Mutex
	stateDir     string
	poolPath     string
	sessionsPath string
}

// NewStore creates a Store backed by stateDir (defaults to ~/.local/share/gemini-desktop-acp/state).
func NewStore(stateDir string) (*Store, error) {
	if stateDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home dir: %w", err)
		}
		stateDir = filepath.Join(home, ".local", "share", "gemini-desktop-acp", "state")
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	return &Store{
		stateDir:     stateDir,
		poolPath:     filepath.Join(stateDir, "conv_pool.json"),
		sessionsPath: filepath.Join(stateDir, "acp_sessions.json"),
	}, nil
}

// StateDir returns the directory used for lock and state files.
func (s *Store) StateDir() string {
	return s.stateDir
}

// DispatchLockPath returns the path to the cross-process instant dispatch lock.
func (s *Store) DispatchLockPath() string {
	return filepath.Join(s.stateDir, "dispatch.lock")
}

func (s *Store) withFileLock(lockName string, fn func() error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fl, err := lock.Acquire(ctx, filepath.Join(s.stateDir, lockName))
	if err != nil {
		return err
	}
	defer func() { _ = fl.Release() }()
	return fn()
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (s *Store) loadPoolLocked() (*poolFile, error) {
	data, err := os.ReadFile(s.poolPath)
	if errors.Is(err, os.ErrNotExist) {
		return &poolFile{Slots: []*Slot{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var pf poolFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("decode %s: %w", s.poolPath, err)
	}
	return &pf, nil
}

func (s *Store) savePoolLocked(pf *poolFile) error {
	return writeJSONAtomic(s.poolPath, pf)
}

func (s *Store) loadSessionsLocked() (*sessionFile, error) {
	data, err := os.ReadFile(s.sessionsPath)
	if errors.Is(err, os.ErrNotExist) {
		return &sessionFile{Sessions: map[string]*SessionRecord{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var sf sessionFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("decode %s: %w", s.sessionsPath, err)
	}
	if sf.Sessions == nil {
		sf.Sessions = map[string]*SessionRecord{}
	}
	return &sf, nil
}

func (s *Store) saveSessionsLocked(sf *sessionFile) error {
	return writeJSONAtomic(s.sessionsPath, sf)
}

func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// RegisterSlot adds or updates a conversation slot in the pool.
func (s *Store) RegisterSlot(convID, mountDir string) error {
	if convID == "" {
		return errors.New("convID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.withFileLock("conv_pool.lock", func() error {
		pf, err := s.loadPoolLocked()
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, slot := range pf.Slots {
			if slot.ConvID == convID {
				if mountDir != "" {
					slot.MountDir = mountDir
				}
				slot.LastUsedAt = now
				return s.savePoolLocked(pf)
			}
		}
		pf.Slots = append(pf.Slots, &Slot{
			ConvID:     convID,
			MountDir:   mountDir,
			Busy:       false,
			CreatedAt:  now,
			LastUsedAt: now,
		})
		return s.savePoolLocked(pf)
	})
}

// LeaseSlot finds an idle (or stale-PID reclaimed) slot matching mountDir,
// marks it busy for sessionID and current PID, and returns it.
// Returns (nil, nil) if no idle slot is available.
func (s *Store) LeaseSlot(mountDir, sessionID string) (*Slot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var leased *Slot
	err := s.withFileLock("conv_pool.lock", func() error {
		pf, err := s.loadPoolLocked()
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		pid := os.Getpid()

		// Reclaim any slot whose owner PID died unexpectedly.
		for _, slot := range pf.Slots {
			if slot.Busy && slot.OwnerPID != 0 && !pidAlive(slot.OwnerPID) {
				slot.Busy = false
				slot.OwnerPID = 0
				slot.SessionID = ""
			}
		}

		// Prefer a slot already bound to the same mountDir; fallback to any idle slot.
		var chosen *Slot
		for _, slot := range pf.Slots {
			if !slot.Busy && mountDir != "" && slot.MountDir == mountDir {
				chosen = slot
				break
			}
		}
		if chosen == nil {
			for _, slot := range pf.Slots {
				if !slot.Busy {
					chosen = slot
					break
				}
			}
		}
		if chosen == nil {
			_ = s.savePoolLocked(pf)
			return nil
		}

		chosen.Busy = true
		chosen.OwnerPID = pid
		chosen.SessionID = sessionID
		chosen.LastUsedAt = now
		if err := s.savePoolLocked(pf); err != nil {
			return err
		}
		cp := *chosen
		leased = &cp
		return nil
	})
	if err != nil {
		return nil, err
	}
	return leased, nil
}

// ReleaseSlot marks convID idle again in the pool.
func (s *Store) ReleaseSlot(convID string) error {
	if convID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.withFileLock("conv_pool.lock", func() error {
		pf, err := s.loadPoolLocked()
		if err != nil {
			return err
		}
		for _, slot := range pf.Slots {
			if slot.ConvID == convID {
				slot.Busy = false
				slot.OwnerPID = 0
				slot.SessionID = ""
				slot.LastUsedAt = time.Now().UTC()
				return s.savePoolLocked(pf)
			}
		}
		return nil
	})
}

// ListSlots returns a snapshot of all slots after reclaiming dead owners.
func (s *Store) ListSlots() ([]Slot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []Slot
	err := s.withFileLock("conv_pool.lock", func() error {
		pf, err := s.loadPoolLocked()
		if err != nil {
			return err
		}
		changed := false
		out = make([]Slot, 0, len(pf.Slots))
		for _, slot := range pf.Slots {
			if slot.Busy && slot.OwnerPID != 0 && !pidAlive(slot.OwnerPID) {
				slot.Busy = false
				slot.OwnerPID = 0
				slot.SessionID = ""
				changed = true
			}
			out = append(out, *slot)
		}
		if changed {
			_ = s.savePoolLocked(pf)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SaveSession upserts an ACP session binding.
func (s *Store) SaveSession(rec SessionRecord) error {
	if rec.SessionID == "" {
		return errors.New("sessionID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.withFileLock("acp_sessions.lock", func() error {
		sf, err := s.loadSessionsLocked()
		if err != nil {
			return err
		}
		rec.UpdatedAt = time.Now().UTC()
		cp := rec
		sf.Sessions[rec.SessionID] = &cp
		return s.saveSessionsLocked(sf)
	})
}

// GetSession retrieves a saved ACP session record, or (nil, nil) if absent.
func (s *Store) GetSession(sessionID string) (*SessionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var got *SessionRecord
	err := s.withFileLock("acp_sessions.lock", func() error {
		sf, err := s.loadSessionsLocked()
		if err != nil {
			return err
		}
		rec, ok := sf.Sessions[sessionID]
		if !ok {
			return nil
		}
		cp := *rec
		got = &cp
		return nil
	})
	if err != nil {
		return nil, err
	}
	return got, nil
}

// DeleteSession removes an ACP session binding.
func (s *Store) DeleteSession(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.withFileLock("acp_sessions.lock", func() error {
		sf, err := s.loadSessionsLocked()
		if err != nil {
			return err
		}
		delete(sf.Sessions, sessionID)
		return s.saveSessionsLocked(sf)
	})
}

// CachedModel stores one discovered model entry in models_cache.json.
type CachedModel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type modelsCacheFile struct {
	UpdatedAt time.Time     `json:"updated_at"`
	Models    []CachedModel `json:"models"`
}

func (s *Store) modelsCachePath() string {
	return filepath.Join(s.stateDir, "models_cache.json")
}

// LoadModelsCache returns cached models if present and younger than maxAge.
// Returns (nil, false, nil) when missing, empty, or expired.
func (s *Store) LoadModelsCache(maxAge time.Duration) ([]CachedModel, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.modelsCachePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var cf modelsCacheFile
	if err := json.Unmarshal(data, &cf); err != nil {
		return nil, false, nil
	}
	if len(cf.Models) == 0 {
		return nil, false, nil
	}
	if maxAge > 0 && time.Since(cf.UpdatedAt) > maxAge {
		return cf.Models, false, nil
	}
	return cf.Models, true, nil
}

// SaveModelsCache atomically persists discovered models with current timestamp.
func (s *Store) SaveModelsCache(models []CachedModel) error {
	if len(models) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(s.modelsCachePath(), &modelsCacheFile{
		UpdatedAt: time.Now().UTC(),
		Models:    models,
	})
}
