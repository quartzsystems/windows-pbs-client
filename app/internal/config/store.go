package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrNotFound is returned when a job ID does not exist.
var ErrNotFound = errors.New("job not found")

type fileData struct {
	Paused bool   `json:"paused"`
	Jobs   []*Job `json:"jobs"`
}

// Store is the thread-safe, file-backed collection of jobs. Secrets are held
// encrypted in memory and on disk; callers get decrypted values only through
// Job.EngineConfigJSON.
type Store struct {
	mu   sync.RWMutex
	path string
	data fileData
}

// Open loads the store from path, creating an empty one if the file is absent.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(b, &s.data); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return s, nil
}

// save writes the store atomically (temp file + rename). Callers hold s.mu.
func (s *Store) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Jobs returns deep copies of all stored jobs (secrets still encrypted).
func (s *Store) Jobs() []*Job {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Job, len(s.data.Jobs))
	for i, j := range s.data.Jobs {
		out[i] = cloneJob(j)
	}
	return out
}

// Get returns a copy of the job with the given ID.
func (s *Store) Get(id string) (*Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, j := range s.data.Jobs {
		if j.ID == id {
			return cloneJob(j), nil
		}
	}
	return nil, ErrNotFound
}

// Upsert creates or updates a job. A new job (empty ID) is assigned a random
// ID. Secret fields set to SecretKept preserve the previously stored value;
// any other non-empty value is treated as new plaintext and encrypted. Returns
// a copy of the stored (encrypted) job.
func (s *Store) Upsert(in *Job) (*Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var existing *Job
	idx := -1
	if in.ID != "" {
		for i, j := range s.data.Jobs {
			if j.ID == in.ID {
				existing, idx = j, i
				break
			}
		}
		if existing == nil {
			return nil, ErrNotFound
		}
	}

	stored := cloneJob(in)
	if stored.ID == "" {
		stored.ID = newID()
	}

	// Resolve the top-level secret.
	sec, err := resolveSecret(in.Secret, secretOf(existing))
	if err != nil {
		return nil, err
	}
	stored.Secret = sec

	// Resolve the SMTP password.
	if stored.SMTP != nil {
		pw, err := resolveSecret(in.SMTP.Password, smtpPasswordOf(existing))
		if err != nil {
			return nil, err
		}
		stored.SMTP.Password = pw
	}

	if idx >= 0 {
		s.data.Jobs[idx] = stored
	} else {
		s.data.Jobs = append(s.data.Jobs, stored)
	}
	if err := s.save(); err != nil {
		return nil, err
	}
	return cloneJob(stored), nil
}

// Delete removes a job by ID.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, j := range s.data.Jobs {
		if j.ID == id {
			s.data.Jobs = append(s.data.Jobs[:i], s.data.Jobs[i+1:]...)
			return s.save()
		}
	}
	return ErrNotFound
}

// Paused reports whether the scheduler is paused.
func (s *Store) Paused() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.Paused
}

// SetPaused sets the scheduler pause flag and persists it.
func (s *Store) SetPaused(p bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Paused = p
	return s.save()
}

// resolveSecret decides the value to store given the incoming API value and the
// previously stored (encrypted) value. An empty incoming value keeps the
// existing secret (on create there is none, so it stays empty and Validate
// will reject it). A value already in encrypted form is stored as-is; anything
// else is treated as new plaintext and encrypted.
func resolveSecret(incoming, prevEncrypted string) (string, error) {
	switch {
	case incoming == "":
		return prevEncrypted, nil
	case isEncrypted(incoming):
		return incoming, nil
	default:
		return encryptSecret(incoming)
	}
}

func secretOf(j *Job) string {
	if j == nil {
		return ""
	}
	return j.Secret
}

func smtpPasswordOf(j *Job) string {
	if j == nil || j.SMTP == nil {
		return ""
	}
	return j.SMTP.Password
}

func cloneJob(j *Job) *Job {
	cp := *j
	if j.SMTP != nil {
		s := *j.SMTP
		if j.SMTP.Mails != nil {
			s.Mails = append([]SMTPMail(nil), j.SMTP.Mails...)
		}
		if j.SMTP.Template != nil {
			t := *j.SMTP.Template
			s.Template = &t
		}
		cp.SMTP = &s
	}
	return &cp
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
